"""Run a command in a real terminal (Unix pty or Windows ConPTY) and type into it.

Usage: terminal.py SPEC.json, with SPEC = {argv, env, cwd, result, size, steps: [{text|file, after, times,
wait, send|hex|size|close}], redirect, stty}.
Each step waits for text on the screen (below the text `after`, if given, and until it is there `times` times, if given)
or for a file to exist (and to contain the text, if given), waits another `wait` seconds (0.3 if not given), then types `send`, or the bytes `hex`, or changes
the size of the window, or closes the terminal (the last three on Unix only). A size is [columns, rows], and
[250, 50] if not given. `redirect` maps stdout or stderr to a file, like > and 2> in a shell. `stty` are settings that
the user has made before (Unix only).
The result file receives {exit_code, echo_before, echo_after, settings_restored, left_over, sent_at, screen}. sent_at is
when each step was typed, in milliseconds since 1970, after one for the start of the command. left_over is
the input that the command did not take, which a shell would run. On Windows, rows is what the screen shows at
the end. On Unix, raw is all output, and views is what different kinds of terminals show, see views().
Nothing is printed, because the screen may contain a leaked token; the caller checks it.
"""
import codecs
import json
import os
import re
import select
import signal
import subprocess
import sys
import threading
import time
import unicodedata

WINDOWS = sys.platform == 'win32'
CONTROL = 'echo-control'
# The first output after the typed text.
RESULTS = ('Share URL:', 'error: ')


class Line:
    def __init__(self):
        self.cells = []  # None is empty, and '' is the second half of a wide character
        self.wrapped = False  # the text goes on in the next line without a line break


class Screen:
    """Shows Unix terminal output like a terminal window. Lines that scroll out at the top are kept.

    late_wrap: after a full row, the cursor stays in the last column until the next character arrives.
    one_emoji: an emoji made of several characters takes two cells, not as many as all its parts together.
    """

    def __init__(self, columns, rows, late_wrap, one_emoji):
        self.columns, self.rows = columns or 80, rows or 24  # what a window without a known size really has
        self.late_wrap, self.one_emoji = late_wrap, one_emoji
        self.lines = [Line() for _ in range(self.rows)]
        self.top = 0  # the first line in the window
        self.x = self.y = 0  # x is equal to columns while a late wrap is waiting
        self.last = None  # the line and the column of the character before the cursor, for characters that join it
        self.unknown = []

    def feed(self, text):
        at = 0
        while at < len(text):
            sequence = re.compile(r'\x1b\[([0-9]*)([AGK])').match(text, at)
            if sequence:
                self.control(sequence[2], sequence[1])
                at = sequence.end()
                continue
            char = text[at]
            at += 1
            if char == '\r':
                self.x = 0
            elif char == '\n':
                self.line_feed()
            elif char == '\b':
                self.x = max(min(self.x, self.columns - 1) - 1, 0)
            elif char == '\a':
                continue
            elif unicodedata.category(char) == 'Cc':
                self.unknown.append(repr(text[at - 1:at + 9]))
                continue
            else:
                self.put(char)
                continue
            self.last = None

    def control(self, name, number):
        self.last = None
        if name == 'A':
            self.y = max(self.y - int(number or 1), self.top)
            self.x = min(self.x, self.columns - 1)
        elif name == 'G':
            self.x = min(max(int(number or 1), 1), self.columns) - 1
        elif number in ('', '0'):
            line = self.lines[self.y]
            self.x = min(self.x, self.columns - 1)
            self.clear(line, self.x, len(line.cells))
            del line.cells[self.x:]
            line.wrapped = False
        else:
            self.unknown.append('CSI ' + number + name)

    def line_feed(self):
        self.y += 1
        if self.y == self.top + self.rows:
            self.top += 1
            self.lines.append(Line())

    def wrap(self):
        self.lines[self.y].wrapped = True
        self.line_feed()
        self.x = 0

    @staticmethod
    def clear(line, start, end):
        """Empties cells. A wide character that loses one half disappears."""
        if 0 < start < len(line.cells) and line.cells[start] == '':
            line.cells[start - 1] = None
        if end < len(line.cells) and line.cells[end] == '':
            line.cells[end] = None
        line.cells += [None] * (end - len(line.cells))
        line.cells[start:end] = [None] * (end - start)

    def joins(self, char, before):
        """Reports whether char is shown in the cells of the character before it."""
        if not before or not self.one_emoji:
            return False
        if 0x1f1e6 <= ord(char) <= 0x1f1ff:
            return len(before) == 1 and 0x1f1e6 <= ord(before) <= 0x1f1ff
        return before[-1] == '\u200d' or 0x1f3fb <= ord(char) <= 0x1f3ff and ord(before[0]) >= 0x2190

    def put(self, char):
        before = self.last and self.last[0].cells[self.last[1]]
        if unicodedata.category(char) in ('Mn', 'Me', 'Cf'):
            width = 0
        elif 0x1f1e6 <= ord(char) <= 0x1f1ff:
            width = 1  # two of them are a flag
        else:
            width = 2 if unicodedata.east_asian_width(char) in 'WF' else 1
        if width == 0 or self.joins(char, before):
            if not before:
                return
            line, x = self.last
            line.cells[x] += char
            # A flag, or a symbol that becomes an emoji, now takes two cells.
            grows = char == '\ufe0f' or 0x1f1e6 <= ord(char) <= 0x1f1ff
            if self.one_emoji and grows and self.x == x + 1 < self.columns:
                self.clear(line, self.x, self.x + 1)
                line.cells[self.x] = ''
                self.x += 1
        else:
            if self.x + width > self.columns:
                self.wrap()
            line = self.lines[self.y]
            self.clear(line, self.x, self.x + width)
            line.cells[self.x:self.x + width] = [char, ''][:width]
            self.last = line, self.x
            self.x += width
        if self.x == self.columns and not self.late_wrap:
            self.wrap()

    def resize(self, columns, rows):
        """Breaks the lines again for the new width, as most terminals do."""
        texts = [[]]
        for y, line in enumerate(self.lines):
            if y == self.y:
                cursor = len(texts) - 1, len(texts[-1]) + self.x
            cells = list(line.cells)
            while cells and cells[-1] is None:
                cells.pop()
            texts[-1] += cells
            if not line.wrapped:
                texts.append([])
        while len(texts) > cursor[0] + 1 and not texts[-1]:
            texts.pop()
        self.columns, self.rows, self.lines, self.last = columns, rows, [], None
        for number, cells in enumerate(texts):
            line = Line()
            self.lines.append(line)
            for at in range(max(len(cells), cursor[1] if number == cursor[0] else 0) + 1):
                cell = cells[at] if at < len(cells) else None
                wide = at + 1 < len(cells) and cells[at + 1] == ''
                more = at < len(cells) or not self.late_wrap
                if len(line.cells) + wide >= columns and more:
                    line.wrapped = True
                    line = Line()
                    self.lines.append(line)
                if (number, at) == cursor:
                    self.x, self.y = len(line.cells), len(self.lines) - 1
                if at < len(cells):
                    line.cells.append(cell)
                elif len(line.cells) < columns:
                    line.cells.append(None)
        self.top = max(len(self.lines) - rows, 0)
        self.lines += [Line() for _ in range(self.top + rows - len(self.lines))]

    def view(self):
        """Returns all lines, the number of the first one in the window, and the number of the one with the cursor."""
        rows = []
        for line in self.lines:
            cells = list(line.cells)
            while cells and cells[-1] is None:
                cells.pop()
            text = ''.join(' ' if cell is None else cell for cell in cells)
            rows.append({'text': text if line.wrapped else text.rstrip(' '), 'wrapped': line.wrapped})
        return {'rows': rows, 'top': self.top, 'cursor': self.y, 'unknown': list(self.unknown)}


def views(raw, size, events):
    """Returns what each kind of terminal shows before each step, and at the end of typing, before the result.

    events are the steps as (length of the output so far, new size or None).
    """
    ends = [at for at in map(raw.find, RESULTS) if at >= 0]
    end = min(ends, default=len(raw))
    shown = {}
    for late_wrap in (True, False):
        for one_emoji in (True, False):
            screen = Screen(*size, late_wrap, one_emoji)
            steps = []
            at = 0
            for length, new_size in events:
                length = min(length, end)
                screen.feed(raw[at:length])
                at = length
                steps.append(screen.view())
                if new_size:
                    screen.resize(*new_size)
            screen.feed(raw[at:end])
            name = ('late' if late_wrap else 'early') + ' wrap, ' + ('one emoji' if one_emoji else 'emoji parts')
            shown[name] = {'steps': steps, 'end': screen.view()}
    return shown


def console():
    """Returns ctypes, wintypes, kernel32, and the handles for input and for the screen."""
    import ctypes
    from ctypes import wintypes
    kernel32 = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel32.GetStdHandle.restype = wintypes.HANDLE
    kernel32.GetConsoleMode.argtypes = [wintypes.HANDLE, ctypes.POINTER(wintypes.DWORD)]
    kernel32.SetConsoleMode.argtypes = [wintypes.HANDLE, wintypes.DWORD]
    kernel32.ReadConsoleOutputCharacterW.argtypes = [
        wintypes.HANDLE, wintypes.LPWSTR, wintypes.DWORD, wintypes._COORD, ctypes.POINTER(wintypes.DWORD)]
    return ctypes, wintypes, kernel32, kernel32.GetStdHandle(-10), kernel32.GetStdHandle(-11)


def settings():
    """Returns all settings of the terminal in a form that can be compared, and whether echo is on."""
    if WINDOWS:
        ctypes, wintypes, kernel32, *handles = console()
        modes = []
        for handle in handles:
            mode = wintypes.DWORD()
            if not kernel32.GetConsoleMode(handle, ctypes.byref(mode)):
                raise ctypes.WinError(ctypes.get_last_error())
            modes.append(mode.value)
        return modes, bool(modes[0] & 4)
    import termios
    state = termios.tcgetattr(0)
    state[3] &= ~getattr(termios, 'PENDIN', 0)  # set by the system itself while it reads waiting input again
    return state, bool(state[3] & termios.ECHO)


def screen_rows():
    ctypes, wintypes, kernel32, _, screen = console()
    size = os.get_terminal_size(1)
    rows = []
    for y in range(size.lines):
        row = ctypes.create_unicode_buffer(size.columns + 1)
        count = wintypes.DWORD()
        if not kernel32.ReadConsoleOutputCharacterW(screen, row, size.columns, wintypes._COORD(0, y), ctypes.byref(count)):
            raise ctypes.WinError(ctypes.get_last_error())
        rows.append(row[:count.value].rstrip(' \0'))
    return rows


def left_over():
    """Takes the input that is still waiting, also without a line break."""
    if WINDOWS:
        import msvcrt
        text = ''
        while msvcrt.kbhit():
            text += msvcrt.getwch()
        return text
    import termios
    # A shell that ran the command may have left the terminal to its own process group.
    signal.signal(signal.SIGTTOU, signal.SIG_IGN)
    os.tcsetpgrp(0, os.getpgrp())
    saved = termios.tcgetattr(0)
    raw = termios.tcgetattr(0)
    raw[3] &= ~(termios.ICANON | termios.ECHO)
    raw[6][termios.VMIN] = raw[6][termios.VTIME] = 0
    termios.tcsetattr(0, termios.TCSANOW, raw)
    data = os.read(0, 4096)
    termios.tcsetattr(0, termios.TCSANOW, saved)
    return data.decode(errors='replace')


def save(path, value):
    with open(path + '.part', 'w', encoding='utf-8') as f:
        json.dump(value, f)
    os.replace(path + '.part', path)


def inner(spec):
    """Runs inside the terminal, like the user's shell."""
    # A handler, unlike SIG_IGN, is not inherited by the command.
    signal.signal(signal.SIGINT, lambda *_: None)
    if WINDOWS:
        ctypes, _, kernel32, _, screen = console()
        kernel32.SetConsoleCtrlHandler(None, False)
        signal.signal(signal.SIGBREAK, lambda *_: None)  # Ctrl+Break reaches every process in the console
        # Escape sequences are on, as in PowerShell. A command that turns them off has to turn them on again.
        if not kernel32.SetConsoleMode(screen, 7):
            raise ctypes.WinError(ctypes.get_last_error())
    else:
        signal.signal(signal.SIGHUP, lambda *_: None)  # to report what the command did when the terminal closed
        # As terminal windows do, so that Backspace deletes a whole character.
        subprocess.run(['stty', 'iutf8', *spec.get('stty', [])], check=True)
    before, echo_before = settings()
    print('control>', end=' ', flush=True)
    sys.stdin.readline()
    redirect = {name: open(path, 'wb') for name, path in spec.get('redirect', {}).items()}
    code = subprocess.run(spec['argv'], env=spec['env'], cwd=spec['cwd'], **redirect).returncode
    result = {'exit_code': code, 'echo_before': echo_before}
    if not any('close' in step for step in spec['steps']):
        after, result['echo_after'] = settings()
        result['settings_restored'] = after == before
        time.sleep(1)  # let the terminal deliver the last output and input
        result['left_over'] = left_over()
        if WINDOWS:
            result['rows'] = screen_rows()
    save(spec['result'] + '.inner', result)


def open_terminal(argv, size):
    """Returns (read, write, resize, close, kill)."""
    if WINDOWS:
        from winpty import PtyProcess
        proc = PtyProcess.spawn(argv, dimensions=(size[1], size[0]))
        return lambda: proc.read(4096), proc.write, None, None, lambda: proc.terminate(force=True)
    import fcntl
    import pty
    import struct
    import termios
    pid, fd = pty.fork()
    if pid == 0:
        os.execv(argv[0], argv)

    def resize(columns, rows):
        fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', rows, columns, 0, 0))
    resize(*size)  # the command starts only after the first step

    def kill():
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        os.waitpid(pid, 0)

    def write(data):
        if isinstance(data, str):
            data = data.encode()
        while data:  # a long paste is accepted only in parts
            data = data[os.write(fd, data):]
    decoder = codecs.getincrementaldecoder('utf-8')('replace')  # a read can end inside a character
    closing = threading.Event()

    def read():
        # A read that is waiting would keep the terminal open.
        while not select.select([fd], [], [], 0.1)[0]:
            if closing.is_set():
                os.close(fd)
                raise EOFError
        return decoder.decode(os.read(fd, 4096))
    return read, write, resize, closing.set, kill


def outer(spec, spec_path):
    size = spec.get('size', [250, 50])
    read, write, resize, close, kill = open_terminal(
        [sys.executable, os.path.abspath(__file__), '--inner', spec_path], size)
    chunks = []

    def pump():
        try:
            while True:
                chunk = read()
                if not chunk:
                    time.sleep(0.05)
                    continue
                chunks.append(chunk)
                if '\x1b[6n' in chunk:  # ConPTY may ask for the cursor position
                    write('\x1b[1;1R')
        except (EOFError, OSError):
            pass

    def screen():
        # ConPTY may move the cursor instead of printing line breaks and spaces.
        text = re.sub(r'\x1b\[[0-9;]*H', '\n', ''.join(chunks))
        text = re.sub(r'\x1b\[([0-9]*)C', lambda match: ' ' * int(match[1] or 1), text)
        return re.sub(r'\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b\[[0-9;?]*[ -/]*[@-~]', '', text)

    def reached(step):
        if 'file' in step:
            if not os.path.exists(step['file']):
                return False
            with open(step['file'], 'rb') as f:
                return step.get('text', '').encode() in f.read()
        text = screen()
        if 'after' in step:
            text = text.partition(step['after'])[2]
        return text.count(step['text']) >= step.get('times', 1)

    threading.Thread(target=pump, daemon=True).start()
    deadline = time.monotonic() + 60
    done = spec['result'] + '.inner'
    problem = None
    sent_at = []
    events = []
    for step in [{'text': 'control>', 'send': CONTROL + '\r'}, *spec['steps']]:
        while not reached(step):
            if time.monotonic() > deadline or os.path.exists(done):
                problem = 'never saw ' + step.get('text', 'the awaited file')
                break
            time.sleep(0.05)
        if problem:
            break
        time.sleep(step.get('wait', 0.3))
        sent_at.append(time.time() * 1000)
        events.append((len(''.join(chunks)), step.get('size')))
        if 'close' in step:
            close()
        elif 'size' in step:
            resize(*step['size'])
        elif 'hex' in step:
            write(bytes.fromhex(step['hex']))
        else:
            write(step['send'])
    while not os.path.exists(done) and time.monotonic() < deadline:
        time.sleep(0.05)
    result = {'exit_code': None, 'echo_before': None, 'echo_after': None}
    if os.path.exists(done):
        with open(done, encoding='utf-8') as f:
            result = json.load(f)
    else:
        problem = problem or 'timed out'
    if not WINDOWS:
        result['raw'] = ''.join(chunks)
        result['views'] = views(result['raw'], size, events)
        for view in result['views'].values():
            del view['steps'][:1]  # before the command
    save(spec['result'], {**result, 'problem': problem, 'sent_at': sent_at, 'screen': screen()})
    kill()


is_inner = sys.argv[1] == '--inner'
with open(sys.argv[-1], encoding='utf-8') as spec_file:
    loaded = json.load(spec_file)
if is_inner:
    inner(loaded)
else:
    outer(loaded, sys.argv[-1])
    os._exit(0)  # do not wait for the reader thread
