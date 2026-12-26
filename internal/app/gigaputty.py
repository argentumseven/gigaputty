# Runs a script with the same objects as in JavaScript. Times are in seconds.
# Python runs isolated: the folder of the script comes last, so that no file in
# it takes the place of a module of Python itself.
import json, os, re, runpy, sys, types

_in, _out = sys.stdin, sys.stdout


def _call(name, *args):
    _out.write(json.dumps({"fn": name, "args": args}) + "\n")
    _out.flush()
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

if __name__ == "__main__":
    path = sys.argv[1]
    sys.argv = sys.argv[1:]
    sys.stdout = output = _Print()
    sys.path.append(os.path.dirname(os.path.abspath(path)))
    try:
        runpy.run_path(
            path,
            init_globals={"term": term, "session": session, "ui": ui, "args": sys.argv[1:], "sleep": lambda s: _call("sleep", s)},
            run_name="__main__",
        )
    finally:
        output.flush()
