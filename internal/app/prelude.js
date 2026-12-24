// The objects available to scripts. Times are in seconds.
(function (global) {
  const call = (name, ...args) => JSON.parse(__call(name, JSON.stringify(args)));
  const pat = (p) => p instanceof RegExp
    ? { text: (p.ignoreCase ? '(?i)' : '') + p.source, case: true }
    : { text: String(p), literal: true, case: true };
  const pats = (p) => (p === undefined || p === null ? [] : Array.isArray(p) ? p.map(pat) : [pat(p)]);
  const text = (v) => (typeof v === 'string' ? v : JSON.stringify(v, null, 2) ?? String(v));
  global.print = (...v) => call('print', v.map(text).join(' '));
  global.console = { log: global.print, warn: global.print, error: global.print };
  global.sleep = (s) => call('sleep', s);
  global.term = {
    send: (s) => call('term.send', String(s)),
    sendLine: (s = '') => call('term.send', String(s) + '\r'),
    macro: (s) => call('term.macro', String(s)),
    // Returns {text, groups, before, index}, or null when the time runs out.
    waitFor: (p, seconds) => call('term.wait', pats(p), seconds),
    // Sends a command and returns its output up to the next prompt.
    run: (cmd, prompt, seconds) => call('term.run', String(cmd), pats(prompt), seconds),
    waitIdle: (quiet, seconds) => call('term.idle', quiet, seconds),
    tail: (lines = 24) => call('term.tail', lines),
    line: () => call('term.line'),
    sendBreak: () => call('term.break'),
  };
  global.session = {
    info: () => call('session.info'), list: () => call('session.list'),
    open: (name) => call('session.open', name), close: () => call('session.close'),
  };
  global.ui = {
    ask: (label, value = '') => call('ui.ask', label, value),
    password: (label) => call('ui.ask', label, '', 'secret'),
    choose: (label, choices) => call('ui.ask', label, choices[0], '', choices),
    confirm: (s) => call('ui.confirm', s), notify: (s) => call('ui.notify', s),
    openFile: (title) => call('ui.openFile', title), saveFile: (title, name) => call('ui.saveFile', title, name),
  };
  global.fs = {
    read: (p) => call('fs.read', p), write: (p, s) => call('fs.write', p, String(s)), append: (p, s) => call('fs.append', p, String(s)),
    list: (p = '.') => call('fs.list', p), exists: (p) => call('fs.exists', p),
  };
})(this);
