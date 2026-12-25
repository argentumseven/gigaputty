import { expect, test } from 'vitest';
import { add, arrange, arrangementOf, isEmpty, leafOf, leaves, move, neighbour, rects, remove, resize, swap, tabsOf, withoutEmpty, type Arrangement, type Node } from './layout';

const show = (n: Node | null): string => (!n ? '-' : n.kind === 'leaf' ? n.tabs.map((t) => (isEmpty(t) ? '_' : t === n.active ? t.toUpperCase() : t)).join('+') : `${n.dir}(${n.children.map(show).join(' ')})`);
const id = (n: Node, tab: string) => leafOf(n, tab)!.id;

test('tiles split, stack and close', () => {
  let r: Node = add(null, 'a', null, 'right');
  r = add(r, 'b', id(r, 'a'), 'right');
  r = add(r, 'c', id(r, 'b'), 'right');
  expect(show(r)).toBe('row(A B C)');
  r = add(r, 'd', id(r, 'b'), 'down');
  expect(show(r)).toBe('row(A col(B D) C)');
  r = add(r, 'e', id(r, 'b'), 'center');
  expect(show(r)).toBe('row(A col(b+E D) C)');
  expect(show(remove(r, 'e'))).toBe('row(A col(B D) C)');
  expect(show(remove(remove(r, 'b'), 'e'))).toBe('row(A D C)');
  expect(rects(r).reduce((s, x) => s + x.w * x.h, 0)).toBeCloseTo(1);
  r = move(r, 'a', id(r, 'd'), 'up');
  expect(show(r)).toBe('row(col(b+E A D) C)');
  expect(tabsOf(r).length).toBe(5);
  expect(remove(add(null, 'x', null, 'right'), 'x')).toBeNull();
});

test('finds neighbours and arranges', () => {
  let r: Node = add(null, 'a', null, 'right');
  for (const t of ['b', 'c', 'd']) r = add(r, t, null, 'right');
  const m = arrange(r, 'main', 'c');
  expect(show(m)).toBe('col(C row(A B D))');
  expect(neighbour(m, id(m, 'c'), 'down')).toBe(id(m, 'a'));
  expect(neighbour(m, id(m, 'b'), 'up')).toBe(id(m, 'c'));
  expect(neighbour(m, id(m, 'b'), 'right')).toBe(id(m, 'd'));
  expect(neighbour(m, id(m, 'a'), 'left')).toBeNull();
  expect(show(arrange(r, 'grid'))).toBe('col(row(A B) row(C D))');
  let stack: Node = add(null, 'a', null, 'right');
  for (const t of ['b', 'c']) stack = add(stack, t, null, 'center');
  expect(show(arrange(stack, 'cols'))).toBe('row(A B C)');
  const s = resize(m, [], 0, 9);
  expect(s.kind === 'split' && s.sizes[1]).toBeCloseTo(0.08);
  expect(leaves(m).length).toBe(4);
});

test('every layout works with any number of tiles, and loses none', () => {
  const four: Record<Arrangement, string> = { cols: 'row(A B C D)', main: 'col(A row(B C D))', left: 'row(A col(B C D))', grid: 'col(row(A B) row(C D))' };
  const none: Record<Arrangement, string> = { cols: 'row(_ _)', main: 'col(_ row(_ _))', left: 'row(_ col(_ _))', grid: 'col(row(_ _) row(_ _))' };
  for (const how of Object.keys(four) as Arrangement[]) {
    expect(show(arrange(null, how))).toBe(none[how]);
    let r: Node | null = null;
    for (let n = 1; n <= 9; n++) {
      r = add(r, 'abcdefghi'[n - 1], null, 'right');
      const x = arrange(r, how, 'a');
      expect(tabsOf(withoutEmpty(x)).sort().join('')).toBe('abcdefghi'.slice(0, n));
      expect(arrangementOf(x)).toBe(how);
      if (n === 4) expect(show(x)).toBe(four[how]);
      // A second time changes nothing, also when there are empty tiles.
      expect(show(arrange(x, how, 'a'))).toBe(show(x));
    }
  }
  expect(arrangementOf(null)).toBeNull();
});

test('swaps two tiles with their tabs', () => {
  let r: Node = add(null, 'a', null, 'right');
  r = add(r, 'b', null, 'right');
  r = add(r, 'c', id(r, 'b'), 'down');
  r = add(r, 'd', id(r, 'c'), 'center');
  expect(show(swap(r, id(r, 'a'), id(r, 'c')))).toBe('row(c+D col(B A))');
  expect(swap(r, 'none', id(r, 'a'))).toBe(r);
});
