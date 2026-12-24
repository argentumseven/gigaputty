import { useMemo, type ReactNode } from 'react';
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

const colours: Record<string, string> = { ok: 'good', changed: 'warn', waiting: 'warn', drifted: 'warn', failed: 'bad', running: 'alert', stopped: 'muted' };
/** Red is for what went wrong. Amber is for what somebody should look at. */
export const StateLed = ({ state }: { state?: string }) => (state && colours[state] ? <Led c={colours[state]} s={7} /> : <Off />);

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
export function took(r: Run): string {
  const s = Math.max(0, Math.round((new Date(r.end ?? Date.now()).getTime() - new Date(r.start).getTime()) / 1000));
  return s < 90 ? `${s} ${s === 1 ? 'second' : 'seconds'}` : `${Math.floor(s / 60)} min ${s % 60} s`;
}

const most = 5000;
/** Output of a tool, painted with rules. */
export function Output({ title, note, text, sets, running, empty, children }: { title: string; note?: ReactNode; text: string; sets?: [string, number][]; running?: boolean; empty: string; children?: ReactNode }) {
  const version = useApp((s) => s.rulesVersion);
  const [lines, cut] = useMemo(() => {
    const l = text.replace(/\s+$/, '').split(/\r?\n/);
    return [l.slice(-most), l.length > most];
  }, [text]);
  const list = usePainted(sets ?? [['automation', 5], ['network-common', 5]], lines, version);
  return (
    <section className="tile" aria-label={title} style={{ flex: 1 }}>
      <div className="hd" style={{ height: 36 }}>
        <strong style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis' }}>{title}</strong>
        <span style={{ flex: 1 }} />
        {cut && <span className="g hide">The last {most} lines</span>}
        {note}
        {children}
        {text && <button type="button" onClick={() => void copy(text).then(() => toast('Copied'))}>Copy</button>}
      </div>
      {text ? <Painted list={list} lines={lines} follow={running} /> : <div className="scr g" style={{ flex: 1, padding: '10px 13px' }}>{empty}</div>}
    </section>
  );
}

export const Prod = () => <span className="bad" style={{ fontSize: 12, fontWeight: 700 }}>PROD</span>;
export const grid = (columns: string) => ({ display: 'grid', gridTemplateColumns: columns, gap: 12, alignItems: 'center' }) as const;
