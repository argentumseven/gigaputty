# Runs a script with the same objects as in JavaScript. Times are in seconds.
# Python runs isolated: the folder of the script comes last, so that no file in
# it takes the place of a module of Python itself.
import base64, importlib.machinery, json, os, re, sys, threading, types

_writing = threading.Lock()


def _own_streams():
    # Programs that a script starts inherit the standard streams. What they
    # print can come from anywhere, and must never count as a call. So the calls
    # move to streams that are not inherited, and the others get a pipe.
    calls = open(os.dup(0), "r", encoding="utf-8")
    out = open(os.dup(1), "w", encoding="utf-8", newline="\n")
    null = os.open(os.devnull, os.O_RDONLY)
    os.dup2(null, 0)
    os.close(null)
    r, w = os.pipe()
    os.dup2(w, 1)
    os.close(w)
    return calls, out, r


def _send(name, args):
    with _writing:
        _out.write(json.dumps({"fn": name, "args": args}) + "\n")
        _out.flush()


def _others():
    # Passes on what other programs print. There is no answer to it.
    pending = b""
    while True:
        data = os.read(_printed, 65536)
        pending += data
        while pending:
            end = pending.find(b"\n", 0, 65536)
            if end < 0 and len(pending) < 65536 and data:
                break
            n = end + 1 if end >= 0 else 65536
            line, pending = pending[:n], pending[n:]
            _send("printed", [line.decode("utf-8", "replace").rstrip("\r\n")])
        if not data:
            return


def _call(name, *args):
    _send(name, args)
    line = _in.readline()
    if not line:
        raise SystemExit("the terminal is gone")
    reply = json.loads(line)
    if "error" in reply:
        raise RuntimeError(reply["error"])
    return reply["value"]


def _pats(p):
    if p is None:
        return []
    out = []
    for x in p if isinstance(p, (list, tuple)) else [p]:
        if isinstance(x, re.Pattern):
            text = x.pattern.replace("(?P<", "(?<")
            out.append({"text": ("(?i)" if x.flags & re.I else "") + text, "case": True})
        else:
            out.append({"text": str(x), "literal": True, "case": True})
    return out


class _Print:
    encoding = "utf-8"

    def __init__(self):
        self.rest = ""

    def write(self, s):
        self.rest += s
        *lines, self.rest = self.rest.split("\n")
        if lines:
            _call("print", "\n".join(lines))
        return len(s)

    def flush(self):
        if self.rest:
            line, self.rest = self.rest, ""
            _call("print", line)

    def isatty(self):
        return False


term = types.SimpleNamespace(
    send=lambda s: _call("term.send", str(s)),
    send_line=lambda s="": _call("term.send", str(s) + "\r"),
    macro=lambda s: _call("term.macro", str(s)),
    wait_for=lambda p, seconds=30: _call("term.wait", _pats(p), seconds),
    run=lambda cmd, prompt=None, seconds=30: _call("term.run", str(cmd), _pats(prompt), seconds),
    wait_idle=lambda quiet=0.5, seconds=30: _call("term.idle", quiet, seconds),
    tail=lambda lines=24: _call("term.tail", lines),
    line=lambda: _call("term.line"),
    send_break=lambda: _call("term.break"),
)
session = types.SimpleNamespace(
    info=lambda: _call("session.info"),
    list=lambda: _call("session.list"),
    open=lambda name: _call("session.open", name),
    close=lambda: _call("session.close"),
)
ui = types.SimpleNamespace(
    ask=lambda label, value="": _call("ui.ask", label, value),
    password=lambda label: _call("ui.ask", label, "", "secret"),
    choose=lambda label, choices: _call("ui.ask", label, choices[0], "", list(choices)),
    confirm=lambda s: _call("ui.confirm", s),
    notify=lambda s: _call("ui.notify", s),
    open_file=lambda title="Open": _call("ui.openFile", title),
    save_file=lambda title="Save", name="": _call("ui.saveFile", title, name),
)

class _ProfileLoader(importlib.machinery.SourceFileLoader):
    # Ignore cached bytecode. Authenticate each local module just like the
    # main script. Leave Python's standard library and installed packages alone.
    def get_code(self, fullname):
        source = base64.b64decode(_call("python.source", self.path))
        return compile(source, self.path, "exec")


def _profile_finder(directory):
    try:
        if os.path.commonpath([os.path.abspath(directory), _modules]) == _modules:
            m = importlib.machinery
            return m.FileFinder(directory, (_ProfileLoader, m.SOURCE_SUFFIXES),
                                (m.ExtensionFileLoader, m.EXTENSION_SUFFIXES))
    except ValueError:
        pass
    raise ImportError


if __name__ == "__main__":
    _in, _out, _printed = _own_streams()
    _reader = threading.Thread(target=_others, daemon=True)
    _reader.start()
    path = sys.argv[1]
    sys.argv = sys.argv[1:]
    sys.stdout = output = _Print()
    sys.path.append(os.path.dirname(os.path.abspath(path)))
    try:
        data, _modules = json.loads(_in.readline())
        if _modules:
            sys.path_hooks.insert(0, _profile_finder)
        source = base64.b64decode(data or "")
        env = {"term": term, "session": session, "ui": ui, "args": sys.argv[1:],
               "sleep": lambda s: _call("sleep", s), "__name__": "__main__",
               "__file__": path, "__package__": None}
        exec(compile(source, path, "exec"), env)
    finally:
        output.flush()
        os.dup2(2, 1)  # the pipe ends with the last program that has it
        _reader.join(timeout=1)
        if _reader.is_alive():
            _send("incomplete", [])
