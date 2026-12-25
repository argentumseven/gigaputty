// The tiling tree of a workspace: splits, and leaves that hold a stack of tabs.

export type Side = 'left' | 'right' | 'up' | 'down' | 'center';
export interface Leaf { kind: 'leaf'; id: string; tabs: string[]; active: string }
export interface Split { kind: 'split'; dir: 'row' | 'col'; children: Node[]; sizes: number[] }
export type Node = Leaf | Split;

let counter = 0;
export const newId = () => `${Date.now().toString(36)}${(counter++).toString(36)}`;
export const leaf = (...tabs: string[]): Leaf => ({ kind: 'leaf', id: newId(), tabs, active: tabs[0] });

export const leaves = (n: Node | null): Leaf[] => (!n ? [] : n.kind === 'leaf' ? [n] : n.children.flatMap(leaves));
export const tabsOf = (n: Node | null) => leaves(n).flatMap((l) => l.tabs);
export const leafOf = (n: Node | null, tab: string) => leaves(n).find((l) => l.tabs.includes(tab));

/** A tile without a session holds a tab of this kind. */
export const newEmpty = () => `empty:${newId()}`;
export const isEmpty = (tab: string | null | undefined) => !!tab?.startsWith('empty:');
export function replace(root: Node, tab: string, by: string): Node {
  return map(root, (l) => (l.tabs.includes(tab) ? { ...l, tabs: l.tabs.map((t) => (t === tab ? by : t)), active: l.active === tab ? by : l.active } : l));
}
/** Exchanges two tiles. */
export function swap(root: Node, a: string, b: string): Node {
  const all = leaves(root);
  const [x, y] = [all.find((l) => l.id === a), all.find((l) => l.id === b)];
  return x && y ? map(root, (l) => (l === x ? y : l === y ? x : l)) : root;
}

const even = (n: number) => Array<number>(n).fill(1 / n);

/** Removes empty leaves and needless splits. */
function tidy(n: Node | null): Node | null {
  if (!n) return null;
  if (n.kind === 'leaf') return n.tabs.length ? n : null;
  const children: Node[] = [];
  const sizes: number[] = [];
  n.children.forEach((c, i) => {
    const t = tidy(c);
    if (!t) return;
    if (t.kind === 'split' && t.dir === n.dir) t.children.forEach((x, k) => (children.push(x), sizes.push(n.sizes[i] * t.sizes[k])));
    else children.push(t), sizes.push(n.sizes[i]);
  });
  if (children.length <= 1) return children[0] ?? null;
  const sum = sizes.reduce((a, b) => a + b, 0);
  return { ...n, children, sizes: sizes.map((s) => s / sum) };
}

function map(n: Node, f: (l: Leaf) => Node): Node {
  return n.kind === 'leaf' ? f(n) : { ...n, children: n.children.map((c) => map(c, f)) };
}

export function activate(root: Node, tab: string): Node {
  return map(root, (l) => (l.tabs.includes(tab) && l.active !== tab ? { ...l, active: tab } : l));
}

/** Puts a tab into a leaf, or into a new tile next to it. */
export function add(root: Node | null, tab: string, at: string | null, side: Side): Node {
  if (!root) return leaf(tab);
  const all = leaves(root);
  const target = all.find((l) => l.id === at) ?? all[all.length - 1];
  return tidy(
    map(root, (l) => {
      if (l !== target) return l;
      if (side === 'center') {
        const i = l.tabs.indexOf(l.active) + 1;
        return { ...l, tabs: [...l.tabs.slice(0, i), tab, ...l.tabs.slice(i)], active: tab };
      }
      const fresh = leaf(tab);
      const first = side === 'left' || side === 'up';
      return { kind: 'split', dir: side === 'left' || side === 'right' ? 'row' : 'col', children: first ? [fresh, l] : [l, fresh], sizes: [0.5, 0.5] };
    }),
  )!;
}

export function remove(root: Node | null, tab: string): Node | null {
  if (!root) return null;
  return tidy(
    map(root, (l) => {
      const i = l.tabs.indexOf(tab);
      if (i < 0) return l;
      const tabs = l.tabs.filter((t) => t !== tab);
      return { ...l, tabs, active: l.active === tab ? (tabs[Math.min(i, tabs.length - 1)] ?? '') : l.active };
    }),
  );
}

export function move(root: Node, tab: string, to: string, side: Side): Node {
  const from = leafOf(root, tab);
  if (!from || (from.id === to && (side === 'center' || from.tabs.length === 1))) return root;
  return add(remove(root, tab), tab, to, side);
}

export interface Rect { id: string; x: number; y: number; w: number; h: number }
export function rects(n: Node | null, x = 0, y = 0, w = 1, h = 1): Rect[] {
  if (!n) return [];
  if (n.kind === 'leaf') return [{ id: n.id, x, y, w, h }];
  let at = 0;
  return n.children.flatMap((c, i) => {
    const s = n.sizes[i];
    const r = n.dir === 'row' ? rects(c, x + at * w, y, w * s, h) : rects(c, x, y + at * h, w, h * s);
    at += s;
    return r;
  });
}

/** The tile next to another one, the one with the longest common edge. */
export function neighbor(root: Node | null, id: string, side: Exclude<Side, 'center'>): string | null {
  const all = rects(root);
  const a = all.find((r) => r.id === id);
  if (!a) return null;
  const e = 1e-6;
  let best: Rect | null = null;
  let most = 0;
  for (const b of all) {
    const touches = side === 'left' ? Math.abs(b.x + b.w - a.x) < e : side === 'right' ? Math.abs(a.x + a.w - b.x) < e : side === 'up' ? Math.abs(b.y + b.h - a.y) < e : Math.abs(a.y + a.h - b.y) < e;
    if (!touches || b === a) continue;
    const common = side === 'left' || side === 'right' ? Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y) : Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
    if (common > most + e) [best, most] = [b, common];
  }
  return best?.id ?? null;
}

export type Arrangement = 'cols' | 'main' | 'left' | 'grid';
const least: Record<Arrangement, number> = { cols: 2, main: 3, left: 3, grid: 4 };

function lay(list: Leaf[], how: Arrangement): Node {
  const line = (dir: 'row' | 'col', l: Node[]): Node => (l.length === 1 ? l[0] : { kind: 'split', dir, children: l, sizes: even(l.length) });
  if (how === 'cols') return line('row', list);
  if (how === 'grid') {
    const cols = Math.ceil(Math.sqrt(list.length));
    const rows: Node[] = [];
    for (let i = 0; i < list.length; i += cols) rows.push(line('row', list.slice(i, i + cols)));
    return line('col', rows);
  }
  const rest = line(how === 'main' ? 'row' : 'col', list.slice(1));
  return tidy({ kind: 'split', dir: how === 'main' ? 'col' : 'row', children: [list[0], rest], sizes: how === 'main' ? [0.64, 0.36] : [0.6, 0.4] })!;
}

/** Tiles of equal size for tabs that were opened together. Many share four tiles, in their order. */
export function spread(tabs: string[]): Node {
  const n = tabs.length > 6 ? 4 : tabs.length;
  const each = Math.ceil(tabs.length / n);
  return lay(Array.from({ length: n }, (_, i) => leaf(...tabs.slice(i * each, (i + 1) * each))).filter((l) => l.tabs.length), n < 4 ? 'cols' : 'grid');
}

/** Lays all tiles out anew, the focused one first. A lone stack of tabs is spread out, and empty tiles fill up what the picture of the layout shows. */
export function arrange(root: Node | null, how: Arrangement, focus?: string | null): Node {
  root = withoutEmpty(root);
  const all = root?.kind === 'leaf' ? root.tabs.map((t) => leaf(t)) : leaves(root);
  const lead = all.find((l) => l.tabs.includes(focus ?? '')) ?? all[0];
  const list = lead ? [lead, ...all.filter((l) => l !== lead)] : [];
  while (list.length < least[how]) list.push(leaf(newEmpty()));
  return lay(list, how);
}

/** The layout that the tiles have now, if it is one of ours. */
export function arrangementOf(root: Node | null): Arrangement | null {
  const shape = (n: Node): string => (n.kind === 'leaf' ? '.' : `${n.dir}(${n.children.map(shape).join('')})`);
  const all = leaves(root);
  return (Object.keys(least) as Arrangement[]).find((h) => all.length >= least[h] && shape(lay(all, h)) === shape(root!)) ?? null;
}

/** Whatever is left when all empty tiles are gone. */
export function withoutEmpty(root: Node | null): Node | null {
  for (const t of tabsOf(root)) if (isEmpty(t)) root = remove(root, t);
  return root;
}

/** Moves the border after child i of the split at path. */
export function resize(root: Node, path: number[], i: number, delta: number): Node {
  if (root.kind === 'leaf') return root;
  if (path.length) return { ...root, children: root.children.map((c, k) => (k === path[0] ? resize(c, path.slice(1), i, delta) : c)) };
  const sizes = [...root.sizes];
  const d = Math.max(0.08 - sizes[i], Math.min(sizes[i + 1] - 0.08, delta));
  sizes[i] += d;
  sizes[i + 1] -= d;
  return { ...root, sizes };
}
