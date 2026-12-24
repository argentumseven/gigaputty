import { Terminal } from '@xterm/headless';
import { beforeEach, expect, test, vi } from 'vitest';
import type { Highlighter } from './client';
import { compile, paint, type Rule, type Span } from './engine';
import { Painter, type Look } from './painter';

// The headless build shares its buffer code with the one in the window.
beforeEach(() => {
  vi.stubGlobal('requestAnimationFrame', (f: () => void) => (f(), 0));
});

const rules: Rule[] = [
  { id: 'down', pattern: 'down', color: 'bad' },
  { id: 'num', pattern: '\\d+', color: 'number' },
  { id: 'wide', pattern: '名前', color: 'user' },
];
const looks: Look[] = [
  { fg: 0xff0000, bold: true, underline: false, reverse: false },
  { fg: 0x00ff00, bold: false, underline: true, reverse: false },
  { fg: 0x0000ff, bold: false, underline: false, reverse: false },
];

function setup(cols = 40) {
  const term = new Terminal({ cols, rows: 6, allowProposedApi: true }) as any;
  term.refresh = () => {};
  const ok = compile(rules).ok;
  const cache = new Map<string, Span[]>();
  const list = { get: (l: string) => cache.get(l) } as any;
  const engine = { paint: (_: unknown, lines: string[], done: () => void) => (lines.forEach((l) => cache.set(l, paint(ok, l))), done()) } as unknown as Highlighter;
  const p = new Painter(term, engine);
  p.use(list, looks);
  const write = (s: string) => new Promise<void>((r) => term.write(s, r)).then(() => p.update());
  /** One letter per cell: r, g, b for the rules, a for a server colour, . for none. */
  const look = (y: number) => {
    const l = term.buffer.active.getLine(y)!;
    let s = '';
    for (let x = 0; x < term.cols; x++) {
      const c = l.getCell(x)!;
      if (c.isFgRGB()) s += c.getFgColor() === 0xff0000 ? (c.isBold() ? 'r' : '?') : c.getFgColor() === 0x00ff00 ? (c.isUnderline() ? 'g' : '?') : 'b';
      else s += c.isFgDefault() ? '.' : 'a';
    }
    return s.replace(/\.+$/, '');
  };
  return { term, p, list, write, look };
}

test('colours text and follows changes on screen', async () => {
  const { write, look } = setup();
  await write('link down 42');
  expect(look(0)).toBe('.....rrrr.gg');
  await write('\rlink up  ');
  expect(look(0)).toBe('..........gg');
  await write('\x1b[1;1H\x1b[2@'); // insert two blanks: painted cells move
  expect(look(0)).toBe('............gg');
  await write('\x1b[1;1Hdown');
  expect(look(0)).toBe('rrrr........gg');
});

test('leaves colours of the server alone', async () => {
  const { write, look, p, list } = setup();
  await write('\x1b[34mdown\x1b[0m 7');
  expect(look(0)).toBe('aaaa.g');
  p.overAnsi = true;
  p.use(list, looks);
  expect(look(0)).toBe('rrrr.g');
  p.overAnsi = false;
  p.use(list, looks);
  expect(look(0)).toBe('aaaa.g');
  p.use(null, []);
  expect(look(0)).toBe('aaaa');
});

test('handles wide characters, wrapped lines and rewritten text', async () => {
  const { write, look, term, p } = setup(12);
  await write('é名前 5\r\n');
  expect(look(0)).toBe('.bbbb.g');
  await write('0123456789 down x');
  expect(look(1)).toBe('gggggggggg.r');
  expect(look(2)).toBe('rrr');
  await write('\x1b[1;1H\x1b[2K\x1b[1;1Hé名前 5'); // same text, new cells
  expect(look(0)).toBe('.bbbb.g');
  p.reset();
  term.resize(20, 6);
  p.update();
  expect(term.buffer.active.getLine(1).translateToString(true)).toBe('0123456789 down x');
  expect(look(1)).toBe('gggggggggg.rrrr');
});
