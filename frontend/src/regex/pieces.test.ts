import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { choices, describe as words, fromExample, locate, parse, PatternError, print, printPiece, rewrap, unwrap, withName, withRepeat } from './pieces';

const root = new URL('../../../', import.meta.url).pathname;
const labels = (s: string) => parse(s).map((a) => a.map((p) => words(p).label));

// Outside of the test, which has a time limit: Go may have to compile first.
const all = JSON.parse(execFileSync('go', ['run', './internal/keywords/dump'], { cwd: root, maxBuffer: 1 << 28 }).toString());

test('every built-in pattern survives unchanged', () => {
  const patterns = new Set<string>(Object.values<any>(all).flatMap((l) => l[5].map((r: any) => r.pattern)));
  expect(patterns.size).toBeGreaterThan(500);
  for (const p of patterns) {
    const pieces = parse(p);
    expect(print(pieces)).toBe(p);
    for (const x of pieces.flat()) expect(words(x).label, p).toBeTruthy();
  }
});

test('ready-made pieces match what they say', () => {
  for (const k of JSON.parse(readFileSync(root + 'internal/rx/known.json', 'utf8'))) {
    expect(parse(k.src)[0], k.id).toHaveLength(1);
    expect(parse(k.src)[0][0].kind, k.id).toBe('known');
    const re = new RegExp(`^(?:${k.src})$`);
    for (const y of k.yes) expect(re.test(y), `${k.id}: ${y}`).toBe(true);
    for (const n of k.no) expect(re.test(n), `${k.id}: ${n}`).toBe(false);
  }
});

test('says what it means', () => {
  expect(labels('^Gi\\S+ is (?<state>up|down)$')).toEqual([['Line start', 'Gi', 'Non-blank text', '␣is␣', 'state', 'Line end']]);
  expect(labels('a|b.*?')).toEqual([['a'], ['b', 'Anything']]);
  expect(labels('ab+')).toEqual([['a', 'b']]);
  expect(labels('x{2}{')).toEqual([['x', '{']]);
  expect(labels('[^:]+:\\s*\\d{3}')).toEqual([['Anything except :', ':', 'Blanks', 'Digit']]);
});

test('says what is wrong', () => {
  for (const [s, at] of [['(a', 2], ['a)', 1], ['[a', 0], ['+a', 0], ['a\\', 1], ['(?a', 0]] as const) {
    try {
      parse(s);
      expect.unreachable(s);
    } catch (e) {
      expect(e, s).toBeInstanceOf(PatternError);
      expect((e as PatternError).at, s).toBe(at);
    }
  }
});

test('changes one piece at a time', () => {
  const [text, blank] = parse('up\\s+')[0];
  expect(printPiece(withRepeat(text, { min: 1, max: 1, lazy: false }))).toBe('up');
  expect(printPiece(withRepeat(text, { min: 0, max: 1, lazy: false }))).toBe('(?:up)?');
  expect(printPiece(withRepeat(blank, { min: 2, max: 5, lazy: true }))).toBe('\\s{2,5}?');
  const named = withName(blank, 'gap');
  expect(print([named])).toBe('(?<gap>\\s+)');
  expect(print([withName(named[0], 'x')])).toBe('(?<x>\\s+)');
  expect(print([withName(named[0], '')])).toBe('\\s+');
  expect(print([withName(parse('(?:a|b)?')[0][0], 'x')])).toBe('(?<x>a|b)?');
});

test('learns from an example', () => {
  const like = (s: string) => fromExample(s).map((p) => words(p).label);
  expect(like('10  0050.56a1.7c2e  DYNAMIC  Gi1/0/14')).toEqual(['Number', 'Blanks', 'MAC', 'Blanks', 'DYNAMIC', 'Blanks', 'Interface']);
  expect(like('10.40.0.0/16 via 172.16.0.1')).toEqual(['IP prefix', 'Blanks', 'via', 'Blanks', 'IPv4']);
  expect(like('/dev/sda2 98% (full)')).toEqual(['Path', 'Blanks', 'Percentage', 'Blanks', '(full)']);
  for (const s of ['Success rate is 80 percent (4/5)', '%LINK-3-UPDOWN: Interface Gi1/0/14, changed state to down', 'O E2 10.0.0.0/8 [110/20]']) {
    expect(new RegExp('^' + print([fromExample(s)]) + '$').test(s), s).toBe(true);
  }
});

test('shows which piece matched what', () => {
  const p = parse('(?<port>Gi\\S+)\\s+(up|down)');
  const line = 'x Gi1/0/1  up  Gi2 down';
  const r = locate(p, line)!;
  expect(r.hits.map((h) => [h.piece, line.slice(h.start, h.end)])).toEqual([[0, 'Gi1/0/1'], [1, '  '], [2, 'up'], [0, 'Gi2'], [1, ' '], [2, 'down']]);
  expect(locate(parse('(?i)B'), 'ab', true)!.matches).toEqual([[1, 2]]);
  expect(locate(parse('a(?i)B'), 'ab')).toBeNull();
  expect(locate(parse('(a)\\1'), 'aab')!.matches).toEqual([[0, 2]]);
});

test('edits below a name keep the name', () => {
  const [p] = parse('(?<port>\\d+)')[0];
  const { name, inner } = unwrap(p);
  expect([name, printPiece(inner)]).toEqual(['port', '\\d+']);
  expect(printPiece(rewrap(p, withRepeat(inner, { min: 3, max: 3, lazy: false })))).toBe('(?<port>\\d{3})');
});

test('everything in the picker is one bubble', () => {
  for (const c of choices) expect(parse(c.src).flat(), c.label).toHaveLength(1);
});
