// A regular expression as a row of pieces ("bubbles") that can be changed one
// at a time. print(parse(x)) is always exactly x, so nothing a user wrote by
// hand is ever rearranged.
import known from '../../../internal/rx/known.json' with { type: 'json' };

export interface Known { id: string; label: string; group: string; src: string }
export const knownPieces: Known[] = known;

export type Kind = 'text' | 'class' | 'set' | 'any' | 'edge' | 'group' | 'known' | 'raw';

export interface Piece {
  kind: Kind;
  /** Source without the repetition. Empty for groups, whose parts are below. */
  src: string;
  /** Repetition as written: "", "+", "*?", "{2,3}". */
  q: string;
  open?: string;
  alts?: Piece[][];
}

/** The whole expression; more than one entry means a|b at the top level. */
export type Pattern = Piece[][];

export class PatternError extends Error {
  at: number;
  constructor(message: string, at: number) {
    super(message);
    this.at = at;
  }
}

const quantifier = /^(?:[*+?]|\{\d+(?:,\d*)?\})\??/;
const special = '\\^$.*+?()[]{}|';

export function parse(source: string): Pattern {
  let i = 0;
  const alts = (depth: number): Pattern => {
    const out: Pattern = [[]];
    for (;;) {
      if (i >= source.length) {
        if (depth) throw new PatternError('A ( is never closed', source.length);
        return out;
      }
      const c = source[i];
      if (c === ')') {
        if (!depth) throw new PatternError('This ) has no (', i);
        return out;
      }
      if (c === '|') {
        i++;
        out.push([]);
        continue;
      }
      out[out.length - 1].push(...atom(depth));
    }
  };
  const repeat = () => {
    const m = quantifier.exec(source.slice(i));
    if (m) i += m[0].length;
    return m?.[0] ?? '';
  };
  const atom = (depth: number): Piece[] => {
    const from = i;
    const c = source[i];
    const one = (kind: Kind, length: number): Piece[] => {
      i += length;
      const src = source.slice(from, i);
      return [{ kind, src, q: repeat() }];
    };
    if (c === '(') {
      const m = /^\((?:\?(?:#[^)]*\)|[a-zA-Z-]+\)|[a-zA-Z-]+:|[:>=!]|<[=!]|<[A-Za-z_]\w*>|'[A-Za-z_]\w*'))?/.exec(source.slice(i))!;
      if (m[0].endsWith(')')) return one('raw', m[0].length);
      if (m[0] === '(' && source[i + 1] === '?') throw new PatternError('Unknown kind of group', i);
      i += m[0].length;
      const inner = alts(depth + 1);
      i++;
      const src = source.slice(from, i);
      const q = repeat();
      if (knownPieces.some((k) => k.src === src)) return [{ kind: 'known', src, q }];
      return [{ kind: 'group', src: '', q, open: m[0], alts: inner }];
    }
    if (c === '[') {
      let j = i + 1;
      while (j < source.length && source[j] !== ']') j += source[j] === '\\' ? 2 : 1;
      if (j >= source.length) throw new PatternError('A [ is never closed', i);
      return one('set', j + 1 - i);
    }
    if (c === '.') return one('any', 1);
    if (c === '^' || c === '$') return one('edge', 1);
    if (c === '*' || c === '+' || c === '?') throw new PatternError(`There is nothing before this ${c}`, i);
    if (c === '\\') {
      const rest = source.slice(i);
      if (rest.length === 1) throw new PatternError('A \\ at the end means nothing', i);
      if (/^\\[dDwWsS]/.test(rest)) return one('class', 2);
      if (/^\\[bB]/.test(rest)) return one('edge', 2);
      const m = /^\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|c[A-Za-z]|[pP]\{\w+\}|k<\w+>|\d+|[A-Za-z])/.exec(rest);
      if (m) return one('raw', m[0].length);
    }
    // Text: as long as possible, but a repetition only belongs to its last character.
    const parts: string[] = [];
    let q = '';
    while (i < source.length) {
      const rest = source.slice(i);
      const m = /^\\[^A-Za-z0-9]/.exec(rest) ?? /^[^\\^$.*+?()[|]/u.exec(rest);
      if (!m || (parts.length && quantifier.test(rest))) break;
      parts.push(m[0]);
      i += m[0].length;
      q = repeat();
      if (q) break;
    }
    if (q && parts.length > 1) return [{ kind: 'text', src: parts.slice(0, -1).join(''), q: '' }, { kind: 'text', src: parts[parts.length - 1], q }];
    return [{ kind: 'text', src: parts.join(''), q }];
  };
  return alts(0);
}

const source = (p: Piece) => (p.kind === 'group' ? p.open + print(p.alts!) + ')' : p.src);
export const printPiece = (p: Piece): string => source(p) + p.q;
export const print = (p: Pattern): string => p.map((a) => a.map(printPiece).join('')).join('|');

export const escapeText = (s: string) => [...s].map((c) => (special.includes(c) ? '\\' + c : c)).join('');
export const plainText = (src: string) => src.replace(/\\(.)/gs, '$1');

// ---- repetition

export interface Repeat { min: number; max: number; lazy: boolean } // max -1: no limit

export function repeatOf(q: string): Repeat {
  const lazy = q.length > 1 && q.endsWith('?');
  const s = lazy ? q.slice(0, -1) : q;
  if (s === '') return { min: 1, max: 1, lazy };
  if (s === '?') return { min: 0, max: 1, lazy };
  if (s === '*') return { min: 0, max: -1, lazy };
  if (s === '+') return { min: 1, max: -1, lazy };
  const m = /^\{(\d+)(,?)(\d*)\}$/.exec(s)!;
  return { min: +m[1], max: m[2] ? (m[3] ? +m[3] : -1) : +m[1], lazy };
}

export function repeatSource(r: Repeat): string {
  const { min, max } = r;
  const s = min === 1 && max === 1 ? '' : min === 0 && max === 1 ? '?' : min === 0 && max === -1 ? '*' : min === 1 && max === -1 ? '+' : max === -1 ? `{${min},}` : min === max ? `{${min}}` : `{${min},${max}}`;
  return s && r.lazy && min !== max ? s + '?' : s;
}

/** The same piece with another repetition. Longer text is grouped first. */
export function withRepeat(p: Piece, r: Repeat): Piece {
  const q = repeatSource(r);
  if (q && p.kind === 'text' && plainText(p.src).length > 1) return { kind: 'group', src: '', q, open: '(?:', alts: [[{ ...p, q: '' }]] };
  return { ...p, q };
}

// ---- names

export const nameOf = (p: Piece) => (p.kind === 'group' ? (/^\(\?[<']([A-Za-z_]\w*)[>']$/.exec(p.open!)?.[1] ?? '') : '');

/** Captures the piece under a name; an empty name stops capturing. */
export function withName(p: Piece, name: string): Piece[] {
  if (p.kind === 'group' && (nameOf(p) || p.open === '(' || p.open === '(?:')) {
    if (name) return [{ ...p, open: `(?<${name}>` }];
    return p.alts!.length === 1 && !p.q ? p.alts![0] : [{ ...p, open: '(?:' }];
  }
  return name ? [{ kind: 'group', src: '', q: '', open: `(?<${name}>`, alts: [[p]] }] : [p];
}

/** A named piece without its name: what the editor works on. */
export function unwrap(p: Piece): { name: string; inner: Piece } {
  const name = nameOf(p);
  if (name && !p.q && p.alts!.length === 1 && p.alts![0].length === 1) return { name, inner: p.alts![0][0] };
  return { name, inner: p };
}

/** Puts a changed inner piece back in the place of the old one. */
export function rewrap(old: Piece, inner: Piece): Piece {
  return unwrap(old).inner === old ? inner : { ...old, alts: [[inner]] };
}

// ---- words for people

const classes: Record<string, [one: string, many: string]> = {
  '\\d': ['Digit', 'Number'], '\\D': ['Not a digit', 'No digits'], '\\w': ['Letter or digit', 'Word'], '\\W': ['Not a letter', 'No letters'],
  '\\s': ['Blank', 'Blanks'], '\\S': ['Not blank', 'Non-blank text'], '.': ['Any character', 'Anything'],
};
const edges: Record<string, string> = { '^': 'Line start', $: 'Line end', '\\b': 'Word edge', '\\B': 'Inside a word' };
const groups: Record<string, string> = { '(?=': 'Followed by', '(?!': 'Not followed by', '(?<=': 'Comes after', '(?<!': 'Not after', '(?>': 'All of' };

export interface Words { label: string; note: string }

export function describeRepeat(q: string): string {
  const { min, max, lazy } = repeatOf(q);
  const s = min === 1 && max === 1 ? '' : min === 0 && max === 1 ? 'optional' : max === -1 ? (min === 0 ? 'any number' : min === 1 ? 'one or more' : `${min} or more`) : min === max ? `${min} times` : `${min} to ${max} times`;
  return s && lazy ? s + ', as few as possible' : s;
}

export function describe(p: Piece): Words {
  const note = describeRepeat(p.q);
  switch (p.kind) {
    case 'text':
      return { label: plainText(p.src).replace(/ /g, '␣'), note };
    case 'class':
    case 'any': {
      const [one, many] = classes[p.src];
      const { min, max, lazy } = repeatOf(p.q);
      if (p.q === '') return { label: one, note: '' };
      if (max === -1 && min <= 1) return { label: many, note: [min === 0 && p.kind !== 'any' ? 'or nothing' : '', lazy ? 'as little as possible' : ''].filter(Boolean).join(', ') };
      return { label: one, note };
    }
    case 'set': {
      const not = p.src.startsWith('[^');
      return { label: `${not ? 'Anything except' : 'Any of'} ${p.src.slice(not ? 2 : 1, -1).replace(/ /g, '␣')}`, note };
    }
    case 'edge':
      return { label: edges[p.src], note };
    case 'known':
      return { label: knownPieces.find((k) => k.src === p.src)!.label, note };
    case 'raw': {
      const back = /^\\(?:k<(\w+)>|(\d+))$/.exec(p.src);
      if (back) return { label: `Same as ${back[1] ?? 'capture ' + back[2]}`, note };
      if (/^\(\?#/.test(p.src)) return { label: 'Comment', note: p.src.slice(3, -1) };
      return { label: ({ '(?i)': 'Ignore case', '\\t': 'Tab', '\\n': 'New line', '\\r': 'Carriage return' } as Record<string, string>)[p.src] ?? p.src, note };
    }
    case 'group': {
      const inner = p.alts!.map((a) => a.map((x) => describe(x).label).join(' ')).join(' or ');
      const name = nameOf(p);
      if (name) return { label: name, note: [inner, note].filter(Boolean).join(', ') };
      const lead = groups[p.open!];
      return { label: lead ? `${lead} ${inner}` : inner, note };
    }
  }
}

// ---- where pieces match

export interface Hit { piece: number; start: number; end: number }

/**
 * The text each piece of the top level matched, for every match in one line.
 * Pieces are counted across alternatives. null: the pattern does not compile.
 */
export function locate(p: Pattern, line: string, matchCase = false): { hits: Hit[]; matches: [number, number][] } | null {
  let n = 0;
  // Numbered references would point at the extra groups.
  const plain = /\\\d/.test(print(p));
  const src = plain ? print(p) : p.map((a) => a.map((x) => `(?<__${n++}>${printPiece(x)})`).join('')).join('|');
  let re: RegExp;
  try {
    const ignore = /^\(\?i\)/.test(print(p));
    re = new RegExp(ignore ? src.replace('(?i)', '') : src, matchCase && !ignore ? 'gd' : 'gdi');
  } catch {
    return null;
  }
  const hits: Hit[] = [];
  const matches: [number, number][] = [];
  for (const m of line.matchAll(re)) {
    if (m[0] === '') continue;
    matches.push(m.indices![0] as [number, number]);
    for (let i = 0; i < n; i++) {
      const at = m.indices!.groups?.['__' + i];
      if (at && at[1] > at[0]) hits.push({ piece: i, start: at[0], end: at[1] });
    }
    if (matches.length >= 100) break;
  }
  return { hits, matches };
}

// ---- what can be inserted

export interface Choice { label: string; group: string; src: string }
export const choices: Choice[] = [
  { label: 'Number', group: 'Common', src: '\\d+' },
  { label: 'Word', group: 'Common', src: '\\w+' },
  { label: 'Non-blank text', group: 'Common', src: '\\S+' },
  { label: 'Blanks', group: 'Common', src: '\\s+' },
  { label: 'Anything', group: 'Common', src: '.*?' },
  { label: 'Text…', group: 'Common', src: 'text' },
  { label: 'One of…', group: 'Common', src: '(?:up|down)' },
  { label: 'Any of…', group: 'Common', src: '[a-z0-9]+' },
  ...known.filter((k) => k.group === 'Network'),
  ...known.filter((k) => k.group === 'Common').map((k) => ({ ...k, group: 'More' })),
  { label: 'Line start', group: 'Position', src: '^' },
  { label: 'Line end', group: 'Position', src: '$' },
  { label: 'Word edge', group: 'Position', src: '\\b' },
  { label: 'Followed by…', group: 'Position', src: '(?=text)' },
  { label: 'Not followed by…', group: 'Position', src: '(?!text)' },
];

// ---- from an example

const whole = knownPieces.filter((k) => !['host', 'vlan', 'prompt'].includes(k.id)).map((k) => ({ ...k, re: new RegExp(`^(?:${k.src})(?![\\w])`) }));

/** Pieces that match text like the example: 10.0.0.1 becomes "IPv4". */
export function fromExample(text: string): Piece[] {
  let src = '';
  let i = 0;
  while (i < text.length) {
    const rest = text.slice(i);
    const fresh = i === 0 || !/\w/.test(text[i - 1]);
    let best = '';
    let use = '';
    if (fresh) for (const k of whole) {
      const m = k.re.exec(rest)?.[0] ?? '';
      if (m.length > best.length) [best, use] = [m, k.src];
    }
    const simple = /^\d+(?!\w)/.exec(rest)?.[0];
    const blank = /^\s+/.exec(rest)?.[0];
    if (blank) [best, use] = [blank, '\\s+'];
    else if (!best && simple && fresh) [best, use] = [simple, '\\d+'];
    else if (!best) {
      best = /^(?:[A-Za-z_]\w*|\d\w*|.)/su.exec(rest)![0];
      use = escapeText(best);
    }
    src += use;
    i += best.length;
  }
  return parse(src)[0];
}
