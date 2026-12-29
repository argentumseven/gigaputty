// Compares two texts line by line, and changed lines word by word.

export interface Pair { /** Line numbers from 1, 0 = not there. */ a: number; b: number; same: boolean }

/** Edits by the way of Myers: indexes of what both sides have. Gives up beyond a number of differences. */
function common(a: number[], b: number[], limit: number): [number, number][] | null {
  const [n, m] = [a.length, b.length];
  const max = Math.min(n + m, limit);
  const mid = max + 1;
  const v = new Int32Array(2 * max + 3);
  const trail: Int32Array[] = [];
  for (let d = 0; d <= max; d++) {
    trail.push(v.slice(mid - d - 1, mid + d + 2));
    for (let k = -d; k <= d; k += 2) {
      let x = k === -d || (k !== d && v[mid + k - 1] < v[mid + k + 1]) ? v[mid + k + 1] : v[mid + k - 1] + 1;
      let y = x - k;
      while (x < n && y < m && a[x] === b[y]) x++, y++;
      v[mid + k] = x;
      if (x < n || y < m) continue;
      const out: [number, number][] = [];
      for (let e = d; e >= 0; e--) {
        const w = trail[e];
        const at = (q: number) => w[q + e + 1];
        const q = x - y;
        const from = q === -e || (q !== e && at(q - 1) < at(q + 1)) ? q + 1 : q - 1;
        const px = e ? at(from) : 0;
        const py = e ? px - from : 0;
        while (x > px && y > py && x > 0 && y > 0 && a[x - 1] === b[y - 1]) out.push([--x, --y]);
        if (e) [x, y] = [px, py];
      }
      return out.reverse();
    }
  }
  return null;
}

/** Lines that are there once on each side, in an order that both have. They hold large texts together. */
function anchors(a: number[], b: number[]): [number, number][] | null {
  const count = new Map<number, [number, number, number, number]>();
  a.forEach((x, i) => { const c = count.get(x) ?? [0, 0, 0, 0]; c[0]++; c[2] = i; count.set(x, c); });
  let shared = false;
  b.forEach((x, i) => {
    const c = count.get(x);
    if (c) { shared = true; c[1]++; c[3] = i; }
  });
  // Disjoint inputs need no edit-distance search, even with repeated lines.
  if (!shared) return null;
  const both = [...count.values()].filter((c) => c[0] === 1 && c[1] === 1);
  const tops: number[] = [];
  const back: number[] = [];
  both.forEach((c, i) => {
    const last = tops.at(-1);
    if (last === undefined || both[last][3] < c[3]) {
      back[i] = last ?? -1;
      tops.push(i);
      return;
    }
    let [lo, hi] = [0, tops.length];
    while (lo < hi) both[tops[(lo + hi) >> 1]][3] < c[3] ? (lo = ((lo + hi) >> 1) + 1) : (hi = (lo + hi) >> 1);
    back[i] = lo ? tops[lo - 1] : -1;
    tops[lo] = i;
  });
  const out: [number, number][] = [];
  for (let i = tops.at(-1) ?? -1; i >= 0; i = back[i]) out.push([both[i][2], both[i][3]]);
  return out.reverse();
}

function match(a: string[], b: string[], limit = 1500): [number, number][] {
  const ids = new Map<string, number>();
  const id = (s: string) => ids.get(s) ?? (ids.set(s, ids.size), ids.size - 1);
  const [x, y] = [a.map(id), b.map(id)];
  const out: [number, number][] = [];
  const part = (a0: number, a1: number, b0: number, b1: number) => {
    while (a0 < a1 && b0 < b1 && x[a0] === y[b0]) out.push([a0++, b0++]);
    const tail: [number, number][] = [];
    while (a0 < a1 && b0 < b1 && x[a1 - 1] === y[b1 - 1]) tail.push([--a1, --b1]);
    if (a0 < a1 && b0 < b1) {
      const [p, q] = [x.slice(a0, a1), y.slice(b0, b1)];
      const hold = anchors(p, q);
      if (hold?.length) {
        let [i, j] = [a0, b0];
        for (const [u, w] of hold) {
          if (i < a0 + u && j < b0 + w) part(i, a0 + u, j, b0 + w);
          out.push([a0 + u, b0 + w]);
          [i, j] = [a0 + u + 1, b0 + w + 1];
        }
        if (i < a1 && j < b1) part(i, a1, j, b1);
      } else if (hold) for (const [u, w] of common(p, q, limit) ?? []) out.push([a0 + u, b0 + w]);
    }
    for (let n = tail.length - 1; n >= 0; n--) out.push(tail[n]);
  };
  part(0, x.length, 0, y.length);
  return out;
}

const words = (s: string) => s.match(/[\w./:-]+|\s+|[^\w\s]/g) ?? [];

/** Puts changed lines beside each other when they are about the same thing: they begin with the same word. */
function beside(a: string[], b: string[], a0: number, a1: number, b0: number, b1: number, out: Pair[]) {
  const first = (s: string) => /\S+/.exec(s)?.[0] ?? '';
  const twins: [number, number][] = [];
  const where = new Map<string, number[]>();
  for (let k = b0; k < b1; k++) {
    const w = first(b[k]);
    if (w) where.get(w)?.push(k) ?? where.set(w, [k]);
  }
  let j = b0;
  for (let i = a0; i < a1; i++) {
    const l = where.get(first(a[i]));
    while (l?.length && l[0] < j) l.shift();
    if (l?.length) (twins.push([i, l[0]]), (j = l.shift()! + 1));
  }
  if (!twins.length && a1 - a0 === b1 - b0) for (let i = 0; i < a1 - a0; i++) twins.push([a0 + i, b0 + i]);
  let [i, k] = [a0, b0];
  for (const [u, w] of [...twins, [a1, b1] as [number, number]]) {
    while (i < u) out.push({ a: ++i, b: 0, same: false });
    while (k < w) out.push({ a: 0, b: ++k, same: false });
    if (u < a1) out.push({ a: ++i, b: ++k, same: false });
  }
}

/** Compares lines. key says what counts: lines with the same key are the same. */
export function compare(a: string[], b: string[], key: (line: string) => string = (x) => x): Pair[] {
  const out: Pair[] = [];
  let [i, j] = [0, 0];
  const [x, y] = [a.map(key), b.map(key)];
  for (const [u, w] of [...match(x, y), [a.length, b.length] as [number, number]]) {
    if (i < u || j < w) beside(a, b, i, u, j, w, out);
    if (u < a.length || w < b.length) if (u < a.length && w < b.length) out.push({ a: u + 1, b: w + 1, same: true });
    [i, j] = [u + 1, w + 1];
  }
  return out;
}

/** The pieces of two lines, and which of them the other line does not have. */
export function pieces(a: string, b: string): [[string, boolean][], [string, boolean][]] {
  const [x, y] = [words(a), words(b)];
  const m = match(x, y, 200);
  const side = (list: string[], at: Set<number>): [string, boolean][] => {
    const out: [string, boolean][] = [];
    list.forEach((w, i) => {
      const changed = !at.has(i);
      if (out.length && out.at(-1)![1] === changed) out.at(-1)![0] += w;
      else out.push([w, changed]);
    });
    return out;
  };
  return [side(x, new Set(m.map((p) => p[0]))), side(y, new Set(m.map((p) => p[1])))];
}

export interface Ignore { spaces: boolean; pattern: string }
/** What counts in a line, or null when the pattern is none. */
export function keyFor({ spaces, pattern }: Ignore): ((line: string) => string) | null {
  let re: RegExp | null = null;
  try {
    if (pattern) re = new RegExp(pattern, 'g');
  } catch {
    return null;
  }
  return (l) => {
    const t = re ? l.replace(re, '') : l;
    return spaces ? t.trim().replace(/\s+/g, ' ') : t;
  };
}

/** Lines of a text, without what only a terminal needs. */
export const linesOf = (text: string) => {
  const l = text.replace(/\r\n?/g, '\n').replace(/\n+$/, '').split('\n').map((x) => x.replace(/\s+$/, ''));
  return l.length === 1 && !l[0] ? [] : l;
};

/** The differences as text, to paste somewhere. */
export function report(a: string[], b: string[], list: Pair[], names: [string, string]): string {
  const out = [`--- ${names[0]}`, `+++ ${names[1]}`];
  let gap = true;
  for (const p of list) {
    if (p.same) { gap = true; continue; }
    if (gap) out.push(`@@ line ${p.a || '-'} / ${p.b || '-'} @@`);
    gap = false;
    if (p.a) out.push(`- ${a[p.a - 1]}`);
    if (p.b) out.push(`+ ${b[p.b - 1]}`);
  }
  return out.join('\n') + '\n';
}
