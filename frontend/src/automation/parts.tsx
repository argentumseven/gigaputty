import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { Run } from '../bridge';
import { copy } from '../bridge';
import { Painted, usePainted } from '../Painted';
import { toast, useApp } from '../state';
import { Led, Off } from '../ui';

export const Head = ({ title, sub, children }: { title: string; sub: ReactNode; children?: ReactNode }) => (
  <div style={{ display: 'flex', alignItems: 'center', gap: 10, padding: '11px 14px', borderBottom: '1px solid var(--line)', flexWrap: 'wrap' }}>
    <h2 className="h" style={{ fontSize: 17 }}>{title}</h2>
    <span className="g" style={{ flex: '1 1 160px', minWidth: 0 }}>{sub}</span>
    {children}
  </div>
);

const colors: Record<string, string> = { ok: 'good', changed: 'warn', waiting: 'warn', drifted: 'warn', failed: 'bad', running: 'alert', stopped: 'muted' };
/** Red is for what went wrong. Amber is for what somebody should look at. */
export const StateLed = ({ state }: { state?: string }) => (state && colors[state] ? <Led c={colors[state]} s={7} /> : <Off />);

export function ago(time?: string): string {
  if (!time || time.startsWith('0001')) return '';
  const d = new Date(time);
  const min = (Date.now() - d.getTime()) / 60000;
  if (min < 1) return 'just now';
  if (min < 60) return `${Math.floor(min)} min ago`;
  if (min < 360) return `${Math.floor(min / 60)} h ago`;
  const clock = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  if (d.toDateString() === new Date().toDateString()) return `Today ${clock}`;
  return d.toLocaleDateString([], { day: 'numeric', month: 'short', ...(min > 300 * 1440 && { year: 'numeric' }) });
}
/** How long something took. */
export function spent(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  return s < 90 ? `${s} ${s === 1 ? 'second' : 'seconds'}` : s < 5400 ? `${Math.floor(s / 60)} min ${s % 60} s` : `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
}

const most = 5000;
/** What a tool printed, painted with rules. */
export function Log({ text, sets, running, empty }: { text: string; sets?: [string, number][]; running?: boolean; empty: string }) {
  const version = useApp((s) => s.rulesVersion);
  const [lines, cut] = useMemo(() => {
    const l = text.replace(/\s+$/, '').split(/\r?\n/);
    return [l.slice(-most), l.length > most];
  }, [text]);
  const list = usePainted(sets ?? [['automation', 5], ['network-common', 5]], lines, version);
  if (!text) return <div className="scr g" style={{ flex: 1, padding: '10px 13px' }}>{empty}</div>;
  return <>{cut && <div className="g" style={{ padding: '5px 13px', borderBottom: '1px solid var(--line)', fontSize: 12.5 }}>The last {most} lines</div>}<Painted list={list} lines={lines} follow={running} /></>;
}

/** A tile with output. */
export const Output = ({ title, note, text, sets, empty }: { title: string; note?: ReactNode; text: string; sets?: [string, number][]; empty: string }) => (
  <section className="tile" aria-label={title} style={{ flex: 1 }}>
    <div className="hd" style={{ height: 36 }}>
      <strong style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis' }}>{title}</strong>
      <span style={{ flex: 1 }} />
      {note}
      {text && <button type="button" onClick={() => void copy(text).then(() => toast('Copied'))}>Copy</button>}
    </div>
    <Log text={text} sets={sets} empty={empty} />
  </section>
);

/** Loads something, and loads it again when asked or when a run has ended. */
export function useLoaded<T>(load: () => Promise<T>, keys: unknown[]): [T | null, string, () => void] {
  const [got, setGot] = useState<{ keys: string; value?: T; error?: string }>({ keys: '' });
  const [n, again] = useState(0);
  const key = JSON.stringify(keys);
  useEffect(() => {
    let current = true;
    load().then((value) => current && setGot({ keys: key, value }), (e: Error) => current && setGot({ keys: key, error: e.message }));
    return () => void (current = false);
  }, [key, n]);
  return got.keys === key ? [got.value ?? null, got.error ?? '', () => again((x) => x + 1)] : [null, '', () => again((x) => x + 1)];
}
/** Ends of runs, to load again what they have changed. */
export function useEnd(run: Run | undefined, done: () => void) {
  const was = useRef(run?.state);
  useEffect(() => {
    if (was.current === 'running' && run && run.state !== 'running') done();
    was.current = run?.state;
  }, [run?.state, run?.id]);
}

export const Item = ({ on, state, name, text, color, onClick }: { on: boolean; state?: string; name: string; text: string; color?: string; onClick: () => void }) => (
  <button type="button" className={'nav' + (on ? ' y' : '')} aria-pressed={on} onClick={onClick} style={{ height: 34 }}>
    <StateLed state={state} /><span title={name} style={{ flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{name}</span><span className={color ?? 'g'} style={{ whiteSpace: 'nowrap' }}>{text}</span>
  </button>
);

export const Prod = () => <span className="bad" style={{ fontSize: 12, fontWeight: 700 }}>PROD</span>;
export const grid = (columns: string) => ({ display: 'grid', gridTemplateColumns: columns, gap: 12, alignItems: 'center' }) as const;
