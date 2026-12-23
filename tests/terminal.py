"""Run a command in a real terminal (Unix pty or Windows ConPTY) and type into it.

Usage: terminal.py SPEC.json, with SPEC = {argv, env, cwd, result, steps: [{text|file, after, wait, send|close}], redirect, stty}.
Each step waits for text on the screen (below the text `after`, if given) or for a file to exist (and to contain
the text, if given), waits another `wait` seconds (0.3 if not given), then types `send`, or closes the terminal (Unix
only). `redirect` maps stdout or stderr to a file, like > and 2> in a shell. `stty` are settings that the user has made
before (Unix only).
The result file receives {exit_code, echo_before, echo_after, settings_restored, left_over, sent_at, screen}. sent_at is
when each step was typed, in milliseconds since 1970, after one for the start of the command. left_over is
the input that the command did not take, which a shell would run. On Windows, rows is what the screen shows at
the end. Nothing is printed, because the screen may contain a leaked token; the caller checks it.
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

WINDOWS = sys.platform == 'win32'
CONTROL = 'echo-control'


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


def open_terminal(argv):
    """Returns (read, write, close, kill)."""
    if WINDOWS:
        from winpty import PtyProcess
        proc = PtyProcess.spawn(argv, dimensions=(50, 250))
        return lambda: proc.read(4096), proc.write, None, lambda: proc.terminate(force=True)
    import pty
    pid, fd = pty.fork()
    if pid == 0:
        os.execv(argv[0], argv)

    def kill():
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        os.waitpid(pid, 0)

    def write(text):
        data = text.encode()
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
    return read, write, closing.set, kill


def outer(spec, spec_path):
    read, write, close, kill = open_terminal([sys.executable, os.path.abspath(__file__), '--inner', spec_path])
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
        return step['text'] in text

    threading.Thread(target=pump, daemon=True).start()
    deadline = time.monotonic() + 60
    done = spec['result'] + '.inner'
    problem = None
    sent_at = []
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
        if 'close' in step:
            close()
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
