"""Run a command in a real terminal (Unix pty or Windows ConPTY) and type into it.

Usage: terminal.py SPEC.json, with SPEC = {argv, env, cwd, result, steps: [{text|file, after, send}], redirect}.
Each step waits for text on the screen (below the text `after`, if given) or for a file to exist, then types
`send`. `redirect` maps stdout or stderr to a file, like > and 2> in a shell.
The result file receives {exit_code, echo_before, echo_after, screen}. Nothing is printed,
because the screen may contain a leaked token; the caller checks it.
"""
import codecs
import json
import os
import re
import signal
import subprocess
import sys
import threading
import time

WINDOWS = sys.platform == 'win32'
CONTROL = 'echo-control'


def echo_on():
    if WINDOWS:
        import ctypes
        from ctypes import wintypes
        kernel32 = ctypes.WinDLL('kernel32', use_last_error=True)
        kernel32.GetStdHandle.restype = wintypes.HANDLE
        kernel32.GetConsoleMode.argtypes = [wintypes.HANDLE, ctypes.POINTER(wintypes.DWORD)]
        mode = wintypes.DWORD()
        if not kernel32.GetConsoleMode(kernel32.GetStdHandle(-10), ctypes.byref(mode)):
            raise ctypes.WinError(ctypes.get_last_error())
        return bool(mode.value & 4)
    import termios
    return bool(termios.tcgetattr(0)[3] & termios.ECHO)


def save(path, value):
    with open(path + '.part', 'w', encoding='utf-8') as f:
        json.dump(value, f)
    os.replace(path + '.part', path)


def inner(spec):
    """Runs inside the terminal, like the user's shell."""
    # A handler, unlike SIG_IGN, is not inherited by the command.
    signal.signal(signal.SIGINT, lambda *_: None)
    if WINDOWS:
        import ctypes
        ctypes.windll.kernel32.SetConsoleCtrlHandler(None, False)
    before = echo_on()
    print('control>', end=' ', flush=True)
    sys.stdin.readline()
    redirect = {name: open(path, 'wb') for name, path in spec.get('redirect', {}).items()}
    code = subprocess.run(spec['argv'], env=spec['env'], cwd=spec['cwd'], **redirect).returncode
    after = echo_on()
    time.sleep(1)  # let the terminal deliver the last output
    save(spec['result'] + '.inner', {'exit_code': code, 'echo_before': before, 'echo_after': after})


def open_terminal(argv):
    """Returns (read, write, kill)."""
    if WINDOWS:
        from winpty import PtyProcess
        proc = PtyProcess.spawn(argv, dimensions=(50, 250))
        return lambda: proc.read(4096), proc.write, lambda: proc.terminate(force=True)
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
    return lambda: decoder.decode(os.read(fd, 4096)), write, kill


def outer(spec, spec_path):
    read, write, kill = open_terminal([sys.executable, os.path.abspath(__file__), '--inner', spec_path])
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
            return os.path.exists(step['file'])
        text = screen()
        if 'after' in step:
            text = text.partition(step['after'])[2]
        return step['text'] in text

    threading.Thread(target=pump, daemon=True).start()
    deadline = time.monotonic() + 60
    done = spec['result'] + '.inner'
    problem = None
    for step in [{'text': 'control>', 'send': CONTROL + '\r'}, *spec['steps']]:
        while not reached(step):
            if time.monotonic() > deadline or os.path.exists(done):
                problem = 'never saw ' + step.get('text', 'the awaited file')
                break
            time.sleep(0.05)
        if problem:
            break
        time.sleep(0.3)
        write(step['send'])
    while not os.path.exists(done) and time.monotonic() < deadline:
        time.sleep(0.05)
    result = {'exit_code': None, 'echo_before': None, 'echo_after': None}
    if os.path.exists(done):
        with open(done, encoding='utf-8') as f:
            result = json.load(f)
    else:
        problem = problem or 'timed out'
    save(spec['result'], {**result, 'problem': problem, 'screen': screen()})
    kill()


is_inner = sys.argv[1] == '--inner'
with open(sys.argv[-1], encoding='utf-8') as spec_file:
    loaded = json.load(spec_file)
if is_inner:
    inner(loaded)
else:
    outer(loaded, sys.argv[-1])
    os._exit(0)  # do not wait for the reader thread
