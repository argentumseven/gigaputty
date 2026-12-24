import type { Terminal } from '@xterm/xterm';
import type { Highlighter, RuleList } from './client';
import { maxLength, type Span } from './engine';

// Colours are written into the cells of the terminal buffer. That is the only
// way to get bold and underlined text, and it keeps colours in the scrollback
// at no cost. It relies on the cell layout of xterm.js, whose version is
// pinned; painter.test.ts fails when the layout changes.
//
// Every painted cell carries a mark in a bit xterm.js does not use, so that
// painted and original cells can always be told apart, also after the server
// moved them around.

const cells = 3; // CONTENT, FG, BG
const rgb = 0x3000000;
const colourMask = 0x3ffffff;
const bold = 0x8000000;
const underline = 0x10000000;
const inverse = 0x4000000;
const mark = 0x80000000;

interface InternalLine { _data: Uint32Array; length: number; isWrapped: boolean }

export interface Look { fg?: number; bg?: number; bold: boolean; underline: boolean; reverse: boolean }

export function parseColour(c: string): number | undefined {
  const m = /^#([0-9a-f]{6})$/i.exec(c);
  return m ? parseInt(m[1], 16) : undefined;
}

export class Painter {
  /** What was painted where, to skip lines that are up to date. */
  private done = new WeakMap<object, { text: string; generation: number }>();
  /** Colours of the server under painted cells, only kept with overAnsi. */
  private original = new WeakMap<object, Map<number, [number, number]>>();
  private generation = 0;
  private list: RuleList | null = null;
  private looks: Look[] = [];
  private pending = new Set<string>();
  private frame = 0;
  overAnsi = false;
  onPainted: () => void = () => {};

  constructor(private term: Terminal, private engine: Highlighter) {}

  /** Changes rules or colours and repaints. */
  use(list: RuleList | null, looks: Look[]) {
    this.list = list;
    this.looks = looks;
    this.generation++;
    this.schedule();
  }

  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.update();
    });
  }

  private line(y: number): InternalLine | undefined {
    const buffer = (this.term as any)._core?.buffer;
    const l = buffer?.lines?.get(y);
    return l && l._data instanceof Uint32Array ? l : undefined;
  }

  /** Paints what is on screen. Lines the worker has not seen yet follow. */
  update() {
    const b = this.term.buffer.active;
    const top = b.viewportY;
    const bottom = Math.min(b.length, top + this.term.rows) - 1;
    const missing: string[] = [];
    let first = -1;
    let last = -1;
    let y = top;
    while (y > 0 && y > top - 50 && b.getLine(y)?.isWrapped) y--;
    while (y <= bottom) {
      let end = y;
      while (end + 1 < b.length && end - y < 50 && b.getLine(end + 1)?.isWrapped) end++;
      let text = '';
      for (let i = y; i <= end; i++) text += b.getLine(i)!.translateToString(i === end);
      const state = this.paintLine(y, end, text);
      if (state === 'missing') missing.push(text);
      if (state === 'changed') {
        if (first < 0) first = y;
        last = end;
      }
      y = end + 1;
    }
    if (first >= 0) {
      this.term.refresh(Math.max(0, first - top), Math.min(this.term.rows - 1, last - top));
      this.onPainted();
    }
    const list = this.list;
    const ask = [...new Set(missing)].filter((l) => !this.pending.has(l));
    if (list && ask.length) {
      ask.forEach((l) => this.pending.add(l));
      this.engine.paint(list, ask, () => {
        ask.forEach((l) => this.pending.delete(l));
        this.update();
      });
    }
  }

  private paintLine(from: number, to: number, text: string): 'same' | 'missing' | 'changed' {
    const head = this.line(from);
    if (!head) return 'same';
    let spans: Span[] | undefined = [];
    if (this.list && text !== '') {
      spans = this.list.get(text);
      if (!spans) return 'missing';
    }
    const known = this.done.get(head);
    if (known && known.text === text && known.generation === this.generation && this.intact(from, spans)) return 'same';
    this.done.set(head, { text, generation: this.generation });
    let changed = false;
    for (let y = from; y <= to; y++) changed = this.clear(y) || changed;
    if (spans.length) changed = this.apply(from, to, spans) || changed;
    return changed ? 'changed' : 'same';
  }

  /** A server can write the same text again, which removes the colours. */
  private intact(y: number, spans: Span[]): boolean {
    const cols = this.term.cols;
    for (const [s] of spans) {
      const l = this.line(y + Math.floor(s / cols));
      const x = s % cols;
      if (!l || x >= l.length) continue;
      const bg = l._data[x * cells + 2];
      if (!(bg & mark) && this.plain(l._data[x * cells + 1], bg)) return false;
    }
    return true;
  }

  private plain(fg: number, bg: number): boolean {
    return (fg & (colourMask | bold | underline | inverse)) === 0 && (bg & colourMask) === 0;
  }

  /** Restores the cells of one row. */
  private clear(y: number): boolean {
    const l = this.line(y);
    if (!l) return false;
    const d = l._data;
    const saved = this.original.get(l);
    let changed = false;
    for (let x = 0; x < l.length; x++) {
      const i = x * cells;
      if (!(d[i + 2] & mark)) continue;
      const o = saved?.get(x);
      if (o) {
        d[i + 1] = o[0];
        d[i + 2] = o[1];
      } else {
        d[i + 1] = d[i + 1] & ~(colourMask | bold | underline | inverse);
        d[i + 2] = d[i + 2] & ~(colourMask | mark);
      }
      changed = true;
    }
    this.original.delete(l);
    return changed;
  }

  private apply(from: number, to: number, spans: Span[]): boolean {
    // Walk cells and text together: wide and combined characters make the
    // column differ from the index.
    let at = 0;
    let s = 0;
    let changed = false;
    for (let y = from; y <= to && s < spans.length; y++) {
      const l = this.line(y);
      const row = this.term.buffer.active.getLine(y);
      if (!l || !row) break;
      const d = l._data;
      let x = 0;
      while (x < l.length && s < spans.length && at < maxLength) {
        const content = d[x * cells];
        const width = content >>> 22;
        // A single simple character needs no lookup.
        const n = content & 0x200000 ? row.getCell(x)!.getChars().length || 1 : (content & 0x1fffff) > 0xffff ? 2 : 1;
        while (s < spans.length && spans[s][1] <= at) s++;
        if (s < spans.length && spans[s][0] <= at) {
          const look = this.looks[spans[s][2]];
          if (look) for (let k = 0; k < Math.max(1, width); k++) changed = this.cell(l, x + k, look) || changed;
        }
        at += n;
        x += Math.max(1, width);
      }
    }
    return changed;
  }

  private cell(l: InternalLine, x: number, look: Look): boolean {
    if (x >= l.length) return false;
    const i = x * cells;
    const fg = l._data[i + 1];
    const bg = l._data[i + 2];
    if (!this.plain(fg, bg)) {
      // Text the server already coloured is left alone, unless asked for.
      if (!this.overAnsi) return false;
      let o = this.original.get(l);
      if (!o) this.original.set(l, (o = new Map()));
      o.set(x, [fg, bg]);
    }
    let f = look.fg === undefined ? fg : (fg & ~colourMask) | rgb | look.fg;
    if (look.bold) f |= bold;
    if (look.underline) f |= underline;
    if (look.reverse) f ^= inverse;
    l._data[i + 1] = f;
    l._data[i + 2] = (look.bg === undefined ? bg : (bg & ~colourMask) | rgb | look.bg) | mark;
    return true;
  }

  /** To be called before lines are wrapped to a new width. */
  reset() {
    // Marked cells find their way by themselves; saved colours do not.
    const n = this.term.buffer.active.length;
    for (let y = 0; y < n; y++) {
      const l = this.line(y);
      if (l && this.original.has(l)) this.clear(y);
    }
    this.done = new WeakMap();
  }
}
