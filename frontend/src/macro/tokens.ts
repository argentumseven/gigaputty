// Splits a macro into text and tags the way internal/macro does, without
// losing a character, so that tags can be shown as bubbles.

export type TokenKind = 'text' | 'key' | 'pause' | 'value' | 'captured' | 'ask' | 'wait' | 'if' | 'else' | 'end' | 'for' | 'snippet' | 'break';
export interface Token { kind: TokenKind; src: string }

const keys: Record<string, string> = { '\\r': 'Enter', '\\n': 'New line', '\\t': 'Tab', '\\b': 'Backspace', '\\e': 'Escape', '\\\\': '\\' };
const values = ['username', 'password', 'enable', 'host', 'port', 'name', 'date', 'time', 'clipboard', 'selection'];
const reWait = /^wait(?:\s+(\d+))?(?:\s+or\s+(continue|stop))?$/;
const reIf = /^if(?:\s+\$(\w+)|\s+\?(.+))?$/i;
const reFor = /^for\s+([A-Za-z_]\w*)$/i;

function tagKind(tag: string): TokenKind {
  if (tag.startsWith('?')) return 'ask';
  if (/^\$\w+$/.test(tag.trim())) return 'captured';
  const colon = tag.indexOf(':');
  const head = (colon < 0 ? tag : tag.slice(0, colon)).trim();
  const name = head.toLowerCase();
  if (colon >= 0) {
    if (reWait.test(name)) return 'wait';
    if (reIf.test(head)) return 'if';
    if (reFor.test(head)) return 'for';
    if (name === 'sleep') return 'pause';
    if (name === 'snippet') return 'snippet';
    return 'text';
  }
  if (name === 'else' || name === 'end' || name === 'break') return name;
  return values.includes(name) ? 'value' : 'text';
}

export function tokenise(text: string): Token[] {
  const out: Token[] = [];
  const add = (kind: TokenKind, src: string) => {
    const last = out[out.length - 1];
    if (kind === 'text' && last?.kind === 'text') last.src += src;
    else out.push({ kind, src });
  };
  let i = 0;
  while (i < text.length) {
    const rest = text.slice(i);
    if (rest[0] === '\\' && rest.length > 1) {
      const m = /^\\(?:[rntbe\\]|x[0-9A-Fa-f]{2}|[0-3][0-7]{2})/.exec(rest);
      if (m) add('key', m[0]);
      else if (rest[1] === 'p') add('pause', '\\p');
      else if (rest[1] === 'v') add('value', '\\v');
      else add('text', rest.slice(0, 2));
      i += m ? m[0].length : 2;
      continue;
    }
    if (rest.startsWith('{{')) {
      let end = rest.indexOf('}}');
      if (end < 0) {
        add('text', rest);
        break;
      }
      while (rest[end + 2] === '}') end++;
      add(tagKind(rest.slice(2, end)), rest.slice(0, end + 2));
      i += end + 2;
      continue;
    }
    const j = rest.slice(1).search(/[\\{]/);
    add('text', j < 0 ? rest : rest.slice(0, j + 1));
    i += j < 0 ? rest.length : j + 1;
  }
  return out;
}

export interface WaitTag { seconds: number; soft: boolean; pattern: string }
export interface AskTag { label: string; pattern: string; secret: boolean; default: string; choices: string[] }
export interface IfTag { of: 'output' | 'captured' | 'answer'; name: string; pattern: string }
export interface ForTag { name: string; list: string }

const body = (src: string) => src.slice(2, -2);
const cut = (s: string): [string, string] => [s.slice(0, s.indexOf(':')).trim(), s.slice(s.indexOf(':') + 1)];

export function readWait(src: string): WaitTag {
  const [head, pattern] = cut(body(src));
  const m = reWait.exec(head.toLowerCase())!;
  return { seconds: m[1] ? +m[1] : 30, soft: m[2] === 'continue', pattern };
}
export const writeWait = (w: WaitTag) => `{{wait${w.seconds !== 30 ? ' ' + w.seconds : ''}${w.soft ? ' or continue' : ''}:${w.pattern}}}`;

export function readAsk(src: string): AskTag {
  let q = body(src).slice(1);
  const secret = q.startsWith('!');
  if (secret) q = q.slice(1);
  let pattern = '';
  const bar = q.indexOf('|');
  const start = q.indexOf(' /');
  if (start >= 0 && (bar < 0 || start < bar)) {
    for (let i = start + 2; i < q.length; i++) {
      if (q[i] === '\\') i++;
      else if (q[i] === '/' && (i + 1 === q.length || q[i + 1] === '|')) {
        pattern = q.slice(start + 2, i).replaceAll('\\/', '/');
        q = q.slice(0, start) + q.slice(i + 1);
        break;
      }
    }
  }
  const parts = q.split('|');
  return { label: parts[0].trim(), pattern, secret, default: parts.length === 2 ? parts[1] : '', choices: parts.length > 2 ? parts.slice(1) : [] };
}
export function writeAsk(a: AskTag): string {
  const pattern = a.pattern ? ` /${a.pattern.replace(/\\?\//g, '\\/')}/` : '';
  const rest = a.choices.length > 1 ? '|' + a.choices.join('|') : a.choices[0] ?? a.default;
  return `{{?${a.secret ? '!' : ''}${a.label}${pattern}${rest ? (a.choices.length > 1 ? rest : '|' + rest) : ''}}}`;
}

export function readIf(src: string): IfTag {
  const [head, pattern] = cut(body(src));
  const m = reIf.exec(head)!;
  return m[1] ? { of: 'captured', name: m[1], pattern } : m[2] ? { of: 'answer', name: m[2].trim(), pattern } : { of: 'output', name: '', pattern };
}
export const writeIf = (i: IfTag) => `{{if${i.of === 'captured' ? ` $${i.name}` : i.of === 'answer' ? ` ?${i.name}` : ''}:${i.pattern}}}`;

export function readFor(src: string): ForTag {
  const [head, list] = cut(body(src));
  return { name: reFor.exec(head)![1], list };
}
export const writeFor = (f: ForTag) => `{{for ${f.name}:${f.list}}}`;

export const readPause = (src: string) => (src === '\\p' ? 1000 : parseInt(cut(body(src))[1]) || 0);
export const writePause = (ms: number) => (ms === 1000 ? '\\p' : `{{sleep:${ms}}}`);
export const readSnippet = (src: string) => cut(body(src))[1].trim();
export const readCaptured = (src: string) => body(src).trim().slice(1);

const valueNames: Record<string, string> = { '\\v': 'Clipboard', username: 'Username', password: 'Password', enable: 'Enable password', host: 'Host', port: 'Port', name: 'Session name', date: 'Date', time: 'Time', clipboard: 'Clipboard', selection: 'Selection' };

/** The colour of a kind of bubble, a name of the palette. */
export const tokenColour: Record<TokenKind, string> = {
  text: 'tink', key: 'muted', pause: 'muted', break: 'muted', value: 'address', captured: 'good', ask: 'info', wait: 'warn', if: 'keyword', else: 'keyword', end: 'keyword', for: 'route', snippet: 'user',
};

/** What a bubble says. pattern turns a pattern into words. */
export function tokenLabel(t: Token, pattern: (p: string) => string): string {
  switch (t.kind) {
    case 'text':
      return t.src;
    case 'key':
      if (keys[t.src]) return keys[t.src];
      const code = t.src[1] === 'x' ? parseInt(t.src.slice(2), 16) : parseInt(t.src.slice(1), 8);
      return code < 27 && code > 0 ? 'Ctrl+' + String.fromCharCode(64 + code) : code === 27 ? 'Escape' : 'Byte ' + t.src.slice(1);
    case 'pause': {
      const ms = readPause(t.src);
      return `Pause ${ms >= 1000 ? ms / 1000 + ' s' : ms + ' ms'}`;
    }
    case 'break':
      return 'Break';
    case 'value':
      return valueNames[t.src === '\\v' ? t.src : body(t.src).trim().toLowerCase()];
    case 'captured':
      return readCaptured(t.src);
    case 'ask': {
      const a = readAsk(t.src);
      return `Ask: ${a.label}`;
    }
    case 'wait': {
      const w = readWait(t.src);
      return `Wait ${w.seconds} s for ${pattern(w.pattern)}`;
    }
    case 'if': {
      const i = readIf(t.src);
      if (i.of === 'output') return `If output has ${pattern(i.pattern)}`;
      return i.pattern === '.' ? `If ${i.name} was found` : `If ${i.name} is ${pattern(i.pattern)}`;
    }
    case 'else':
      return 'Else';
    case 'end':
      return 'End';
    case 'for': {
      const f = readFor(t.src);
      return `For each ${f.name} in ${f.list.startsWith('{{?') ? readAsk(f.list).label : f.list}`;
    }
    case 'snippet':
      return `Snippet: ${readSnippet(t.src)}`;
  }
}
