import { expect, test } from 'vitest';
import { compare, keyFor, linesOf, pieces, report, type Pair } from './diff';

const L = (s: string) => s.split(' ').filter(Boolean);
/** Whatever is found, each line must be there once and in order, and what is the same must be the same. */
function sound(a: string[], b: string[], list: Pair[], key = (x: string) => x) {
  expect(list.filter((p) => p.a).map((p) => p.a)).toEqual(a.map((_, i) => i + 1));
  expect(list.filter((p) => p.b).map((p) => p.b)).toEqual(b.map((_, i) => i + 1));
  for (const p of list) if (p.same) expect(key(a[p.a - 1])).toBe(key(b[p.b - 1]));
}
const changed = (list: Pair[]) => list.filter((p) => !p.same).map((p) => `${p.a}/${p.b}`);

test('the same, nothing, and one side empty', () => {
  expect(changed(compare(L('a b c'), L('a b c')))).toEqual([]);
  expect(compare([], [])).toEqual([]);
  expect(changed(compare([], L('a b')))).toEqual(['0/1', '0/2']);
  expect(changed(compare(L('a b'), []))).toEqual(['1/0', '2/0']);
});

test('added, removed and changed lines', () => {
  expect(changed(compare(L('a b c d'), L('a c d')))).toEqual(['2/0']);
  expect(changed(compare(L('a c d'), L('a b c d')))).toEqual(['0/2']);
  expect(changed(compare(['x', 'Gi1/0/3 up up', 'y'], ['x', 'Gi1/0/3 down down', 'y']))).toEqual(['2/2']);
  // The one that changed stands beside itself, not beside the new one.
  expect(changed(compare(['x', 'Gi3 up', 'y'], ['x', 'Gi2 up', 'Gi3 down', 'y']))).toEqual(['0/2', '2/3']);
});

test('only what counts', () => {
  const key = keyFor({ spaces: true, pattern: 'uptime is .*' })!;
  expect(changed(compare(['sw uptime is 3 days', 'a  b'], ['sw uptime is 4 days', 'a b'], key))).toEqual([]);
  expect(keyFor({ spaces: false, pattern: '(' })).toBeNull();
});

test('random texts are never told wrong', () => {
  let seed = 7;
  const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) & 0x7fffffff) >> 8) % n;
  for (let round = 0; round < 3000; round++) {
    const kinds = 2 + rnd(12);
    const a = Array.from({ length: rnd(14) }, () => 'l' + rnd(kinds));
    const b = rnd(2) ? a.filter(() => rnd(4)).flatMap((x) => (rnd(5) ? [x] : [x, 'n' + rnd(3)])) : Array.from({ length: rnd(14) }, () => 'l' + rnd(kinds));
    sound(a, b, compare(a, b));
  }
});

test('large texts, also ones that have nothing in common, take no time', () => {
  const a = Array.from({ length: 30000 }, (_, i) => `interface ${i} ${i % 7}`);
  const b = a.map((x, i) => (i % 100 ? x : `${x} changed`)).filter((_, i) => i % 1000 !== 5);
  const t = performance.now();
  const list = compare(a, b);
  const none = compare(Array.from({ length: 8000 }, (_, i) => 'a' + (i % 40)), Array.from({ length: 8000 }, (_, i) => 'b' + (i % 40)));
  const took = performance.now() - t;
  expect(took).toBeLessThan(2000);
  expect(changed(list).length).toBe(330);
  expect(none.length).toBeGreaterThanOrEqual(8000);
  sound(a, b, list);
});

test('words, and the text to paste', () => {
  expect(pieces('Gi1/0/3 up up', 'Gi1/0/3 down down')[1]).toEqual([['Gi1/0/3 ', false], ['down', true], [' ', false], ['down', true]]);
  const [a, b] = [linesOf('x\r\nold  \ny\n\n'), linesOf('x\nnew\ny')];
  expect(report(a, b, compare(a, b), ['before', 'after'])).toBe('--- before\n+++ after\n@@ line 2 / 2 @@\n- old\n+ new\n');
  expect(linesOf('')).toEqual([]);
});
