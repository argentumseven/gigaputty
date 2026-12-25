// Searching and grouping of commands. Nothing here is kept anywhere.
import type { Typed, Visit } from './api';

export const words = (text: string) => text.toLowerCase().split(/\s+/).filter(Boolean);

/** Everything about a command that can be searched. */
const about = (e: Typed) => [e.command, e.user, e.host, e.dir, e.level, levelWord(e), ...(e.path ?? []), e.when, e.refused && 'refused'].filter(Boolean).join('\n').toLowerCase();
/** All words must be there, in any order, in the command or in where and by whom it was given. */
export const fits = (e: Typed, w: string[]) => !w.length || ((text) => w.every((x) => text.includes(x)))(about(e));

/** Which commands are shown. */
export type Only = 'all' | 'config' | 'root';
export const allowed = (e: Typed, only: Only) => only === 'all' || (only === 'root' ? e.level === 'root' || (e.level ?? '').startsWith('as ') : e.level === 'config');

export function levelWord(e: Typed): string {
  switch (e.level) {
    case 'user': return 'not enabled';
    case 'enable': return 'enabled';
    case 'config': return 'configuration';
    case 'root': return e.user === 'root' ? '' : 'as root';
    default: return e.level ?? '';
  }
}

export interface Group { key: string; /** The earlier session it is from, at the first group of that. */ of?: Visit; /** Who and at which level, and the way there. */ who: string; way: string[]; list: Typed[] }
/** Commands that follow each other at the same place, the latest first. */
export function groups(list: Typed[], of?: (e: Typed) => Visit | undefined): Group[] {
  let last: Visit | undefined;
  const out: Group[] = [];
  for (const e of list) {
    const who = [e.user && e.host ? `${e.user}@${e.host}` : e.user || e.host, levelWord(e)].filter(Boolean).join(', ');
    const way = [...(e.path ?? []), ...(e.dir ? [e.dir] : [])];
    const key = JSON.stringify([who, way]);
    const v = of?.(e);
    if (out.at(-1)?.key === key && v === last) out.at(-1)!.list.push(e);
    else out.push({ key, who, way, list: [e], ...(v !== last && { of: v }) });
    last = v;
  }
  return out;
}

/** The latest first, and every command once. */
export function once(list: Typed[]): Typed[] {
  const seen = new Set<string>();
  return list.toReversed().filter((e) => {
    // The same command by somebody else or at another place is another one.
    const k = JSON.stringify([e.command, e.user, e.level, e.path, e.dir]);
    return !seen.has(k) && seen.add(k);
  });
}

/** A command with the commands that lead to its level, each one deeper than the one before. */
export const withWay = (e: Typed) => [...(e.path ?? []), e.command].map((c, i) => ' '.repeat(i) + c).join('\n') + '\n';

const two = (n: number) => String(n).padStart(2, '0');
/** The time of day, with the date when it was another day. */
export function clock(at: number, now = Date.now()): string {
  const d = new Date(at);
  const t = `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
  return new Date(now).toDateString() === d.toDateString() ? t : `${two(d.getMonth() + 1)}-${two(d.getDate())} ${t}`;
}

/** When an earlier session was. */
export function span(v: Visit): string {
  const l = v.list ?? [];
  const a = new Date(l[0]?.at ?? 0), b = new Date(l.at(-1)?.at ?? 0);
  const time = (d: Date) => `${two(d.getHours())}:${two(d.getMinutes())}`;
  const day = (d: Date) => d.toLocaleDateString('en-US', { weekday: 'short', month: 'short', day: 'numeric', ...(d.getFullYear() !== new Date().getFullYear() && { year: 'numeric' }) });
  const same = a.toDateString() === b.toDateString();
  return `${day(a)}, ${time(a)}` + (same ? (time(a) === time(b) ? '' : ` to ${time(b)}`) : ` to ${day(b)}, ${time(b)}`);
}

/** Pieces of a text, with those that were searched for. */
export function pieces(text: string, w: string[]): [string, boolean][] {
  if (!w.length) return [[text, false]];
  const low = text.toLowerCase();
  if (low.length !== text.length) return [[text, false]];
  const on = new Uint8Array(text.length);
  for (const x of w) for (let i = low.indexOf(x); i >= 0; i = low.indexOf(x, i + 1)) on.fill(1, i, i + x.length);
  const out: [string, boolean][] = [];
  for (let i = 0; i < text.length;) {
    let j = i;
    while (j < text.length && on[j] === on[i]) j++;
    out.push([text.slice(i, j), !!on[i]]);
    i = j;
  }
  return out;
}
