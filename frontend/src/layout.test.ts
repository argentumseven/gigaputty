import { expect, test } from 'vitest';
import { add, arrange, leafOf, leaves, move, neighbour, rects, remove, resize, tabsOf, type Node } from './layout';

const show = (n: Node | null): string => (!n ? '-' : n.kind === 'leaf' ? n.tabs.map((t) => (t === n.active ? t.toUpperCase() : t)).join('+') : `${n.dir}(${n.children.map(show).join(' ')})`);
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
  const m = arrange(r, 'main', id(r, 'c'))!;
  expect(show(m)).toBe('col(C row(A B D))');
  expect(neighbour(m, id(m, 'c'), 'down')).toBe(id(m, 'a'));
  expect(neighbour(m, id(m, 'b'), 'up')).toBe(id(m, 'c'));
  expect(neighbour(m, id(m, 'b'), 'right')).toBe(id(m, 'd'));
  expect(neighbour(m, id(m, 'a'), 'left')).toBeNull();
  expect(show(arrange(r, 'grid')!)).toBe('col(row(A B) row(C D))');
  let stack: Node = add(null, 'a', null, 'right');
  for (const t of ['b', 'c']) stack = add(stack, t, null, 'center');
  expect(show(arrange(stack, 'cols'))).toBe('row(C A B)');
  const s = resize(m, [], 0, 9);
  expect(s.kind === 'split' && s.sizes[1]).toBeCloseTo(0.08);
  expect(leaves(m).length).toBe(4);
});
