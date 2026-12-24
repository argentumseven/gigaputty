// Finds what to colour in one line of text. Runs in a worker, see worker.ts.

export interface Rule {
  id: string;
  set?: string;
  name?: string;
  pattern: string;
  literal?: boolean;
  matchCase?: boolean;
  wordMode?: boolean;
  group?: number;
  color?: string;
  background?: string;
  style?: string;
  layer?: number;
  /** Above the chosen thoroughness: claims its text without colouring it. */
  silent?: boolean;
}

export interface Compiled { index: number; re: RegExp; group: number; key: string; layer: number; silent: boolean }

/** start, end (UTF-16 units) and index of the rule. */
export type Span = [start: number, end: number, rule: number];

const escape = (s: string) => s.replace(/[\\^$.*+?()[\]{}|/-]/g, '\\$&');

/** Compiles rules. The ones JavaScript does not understand are returned in bad. */
export function compile(rules: Rule[]): { ok: Compiled[]; bad: { index: number; error: string }[] } {
  const ok: Compiled[] = [];
  const bad: { index: number; error: string }[] = [];
  rules.forEach((r, index) => {
    try {
      let p = r.literal ? escape(r.pattern) : r.pattern;
      let ignore = !r.matchCase;
      const inline = p.match(/^\(\?([ims]+)\)/);
      if (inline && !r.literal) {
        p = p.slice(inline[0].length);
        if (inline[1].includes('i')) ignore = true;
      }
      if (r.wordMode) p = `(?<!\\S)(?:${p})(?!\\S)`;
      ok.push({ index, re: new RegExp(p, ignore ? 'gdi' : 'gd'), group: r.group ?? 0, key: r.color ?? '', layer: r.layer ?? 0, silent: !!r.silent });
    } catch (e) {
      bad.push({ index, error: String((e as Error).message) });
    }
  });
  return { ok, bad };
}

/** Longer lines are only looked at up to here. */
export const maxLength = 4000;

/**
 * The first rule that matches a character colours it. Silent rules keep their
 * claim within their layer: later rules of the layer may only paint the same
 * text in the same colour.
 */
export function paint(rules: Compiled[], line: string): Span[] {
  const n = Math.min(line.length, maxLength);
  if (n === 0) return [];
  const text = line.length > n ? line.slice(0, n) : line;
  const owner = new Int32Array(n).fill(-1);
  let veto: (string | null)[] | null = null;
  let layer = -1;
  for (const r of rules) {
    if (r.layer !== layer) {
      layer = r.layer;
      veto = null;
    }
    r.re.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = r.re.exec(text))) {
      if (m[0] === '') r.re.lastIndex++;
      const at = m.indices![r.group];
      if (!at) continue;
      for (let i = at[0]; i < at[1]; i++) {
        if (owner[i] >= 0 || (veto && veto[i] !== null && veto[i] !== r.key)) continue;
        if (r.silent) (veto ??= new Array(n).fill(null))[i] = r.key;
        else owner[i] = r.index;
      }
    }
  }
  const out: Span[] = [];
  for (let i = 0; i < n; ) {
    let j = i + 1;
    while (j < n && owner[j] === owner[i]) j++;
    if (owner[i] >= 0) out.push([i, j, owner[i]]);
    i = j;
  }
  return out;
}
