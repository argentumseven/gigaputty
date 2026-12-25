import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { Ic, type Icon } from './icons';
import { toast } from './state';
export { Select } from './menu';

export { Ic, type Icon };
export const Sun = () => (
  <svg aria-hidden="true" width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
    <circle cx="8" cy="8" r="3" fill="currentColor" />
    <path d="M8 1v1.5M8 13.5V15M1 8h1.5M13.5 8H15M3 3l1.1 1.1M11.9 11.9 13 13M13 3l-1.1 1.1M4.1 11.9 3 13" />
  </svg>
);
export const Moon = () => (
  <svg aria-hidden="true" width="15" height="15" viewBox="0 0 16 16" fill="currentColor">
    <path d="M13.8 10.3A6.3 6.3 0 0 1 5.7 2.2a6.3 6.3 0 1 0 8.1 8.1z" />
  </svg>
);

export const Led = ({ c, s = 8 }: { c: string; s?: number }) => <span aria-hidden="true" style={{ flex: 'none', width: s, height: s, borderRadius: '50%', background: `var(--${c})`, boxShadow: `0 0 7px var(--${c})` }} />;
export const Off = () => <span aria-hidden="true" style={{ flex: 'none', width: 8, height: 8, borderRadius: '50%', border: '1.5px solid var(--sub)', opacity: 0.6 }} />;

interface BtnProps { children?: ReactNode; onClick?: (e: React.MouseEvent<HTMLButtonElement>) => void; pri?: boolean; icon?: Icon; label?: string; style?: CSSProperties; disabled?: boolean; why?: string | false; type?: 'button' | 'submit' }
/** why says what is still missing. Such a button looks disabled and tells it when it is clicked. */
export const Btn = ({ children, onClick, pri, icon, label, style, disabled, why, type = 'button' }: BtnProps) => (
  <button type={type} className={'btn' + (pri ? ' pri' : '')} onClick={why ? (e) => (e.preventDefault(), toast(why)) : onClick} aria-label={label} title={why || label} disabled={disabled} aria-disabled={!!why || undefined} style={style}>
    {icon && <Ic n={icon} s={12} />}
    {children}
  </button>
);
export const IconBtn = ({ icon, label, onClick, on, size = 26, keys }: { icon: Icon; label: string; onClick: (e: React.MouseEvent<HTMLButtonElement>) => void; on?: boolean; size?: number; keys?: string }) => (
  <button type="button" aria-label={label} title={keys ? `${label}  ${keys}` : label} aria-pressed={on} onClick={onClick} className={'icon ' + (on ? 'pri' : 'g')} style={{ width: size, height: size, borderRadius: 'min(var(--r),7px)' }}>
    <Ic n={icon} s={size > 28 ? 16 : 15} />
  </button>
);

export function Seg<T extends string>({ value, options, onChange, label }: { value: T; options: [T, ReactNode][]; onChange: (v: T) => void; label: string }) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map(([v, t]) => (
        <button type="button" key={v} className={v === value ? 'y' : ''} aria-pressed={v === value} onClick={() => onChange(v)} style={{ padding: '0 9px' }}>
          {t}
        </button>
      ))}
    </div>
  );
}

export const Switch = ({ on, onChange, children, label }: { on: boolean; onChange: (v: boolean) => void; children?: ReactNode; label?: string }) => (
  <button type="button" role="switch" aria-checked={on} aria-label={label} onClick={() => onChange(!on)} style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
    <span className="sw" style={{ background: on ? 'var(--acc)' : 'var(--line)', justifyContent: on ? 'flex-end' : 'flex-start' }}>
      <i />
    </span>
    {children}
  </button>
);

export const Field = ({ label, children, style }: { label: string; children: ReactNode; style?: CSSProperties }) => (
  <label style={{ display: 'flex', flexDirection: 'column', gap: 5, minWidth: 0, ...style }}>
    <span className="g">{label}</span>
    {children}
  </label>
);
/** A Field for several buttons. A click on the text of a label would press the first of them. */
export const Part = ({ label, children, style }: { label: string; children: ReactNode; style?: CSSProperties }) => (
  <div style={{ display: 'flex', flexDirection: 'column', gap: 5, minWidth: 0, ...style }}>
    <span className="g">{label}</span>
    {children}
  </div>
);
interface TextProps { value: string; onChange: (v: string) => void; mono?: boolean; placeholder?: string; type?: string; label?: string; auto?: boolean; style?: CSSProperties; list?: string }
export const Text = ({ value, onChange, mono, placeholder, type, label, auto, style, list }: TextProps) => (
  <input className={'f' + (mono ? ' m' : '')} type={type ?? 'text'} value={value} placeholder={placeholder} aria-label={label} autoFocus={auto} list={list} spellCheck={false} autoComplete="off" onChange={(e) => onChange(e.target.value)} style={style} />
);
export const Range = ({ value, onChange, label, min = 1, max = 5 }: { value: number; onChange: (v: number) => void; label: string; min?: number; max?: number }) => (
  <input type="range" className="rng" min={min} max={max} step={1} value={value} aria-label={label} onChange={(e) => onChange(+e.target.value)} style={{ ['--p' as string]: `${((value - min) / (max - min)) * 100}%` }} />
);

/** Gives a full-size editor the keyboard, also when the focused part of it goes away, so that Escape always reaches it. */
export function useFocus() {
  const r = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!r.current?.contains(document.activeElement)) r.current?.focus();
    const lost = (e: KeyboardEvent) => {
      if (e.target !== document.body || !r.current) return;
      r.current.focus();
      r.current.dispatchEvent(new KeyboardEvent('keydown', { key: e.key, code: e.code, bubbles: true, cancelable: true }));
    };
    window.addEventListener('keydown', lost);
    return () => window.removeEventListener('keydown', lost);
  }, []);
  return r;
}

/** A window over the main window. Escape and a click beside it close it. */
export function Modal({ title, children, onClose, width = 460, foot, onSubmit }: { title: string; children: ReactNode; onClose: () => void; width?: number; foot?: ReactNode; onSubmit?: () => void }) {
  const box = useRef<HTMLFormElement>(null);
  const before = useRef(document.activeElement as HTMLElement | null);
  useEffect(() => {
    if (!box.current?.contains(document.activeElement)) (box.current?.querySelector('input,select,textarea,button.pri') as HTMLElement | null)?.focus();
    return () => before.current?.focus?.();
  }, []);
  // When what had the keyboard is gone, Escape and Tab must still work here.
  useEffect(() => {
    const now = document.activeElement as HTMLButtonElement | null;
    if (!now || now === document.body || now.disabled) (box.current?.querySelector('button.pri:not(:disabled),button.btn:not(:disabled)') as HTMLElement | null)?.focus();
  });
  return (
    <div onMouseDown={(e) => e.target === e.currentTarget && onClose()} style={{ position: 'fixed', inset: 0, zIndex: 40, display: 'grid', gridTemplate: 'minmax(0,1fr) / minmax(0,1fr)', placeItems: 'center', background: 'rgba(0,0,0,.38)', padding: 'min(20px,2.4vw)' }}>
      <form
        ref={box} role="dialog" aria-modal="true" aria-label={title} className="tile pop"
        onSubmit={(e) => (e.preventDefault(), onSubmit?.())}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === 'Escape') onClose();
        }}
        style={{ width, maxWidth: '100%', maxHeight: '100%', position: 'relative', boxShadow: '0 24px 70px rgba(0,0,0,.6),var(--edge)', padding: 18, gap: 14, overflow: 'auto' }}
      >
        <strong style={{ fontWeight: 600, fontSize: 16 }}>{title}</strong>
        {children}
        {foot && <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>{foot}</div>}
      </form>
    </div>
  );
}
export interface Col<T> {
  name: string;
  /** Width, as in CSS grids. */
  w: string;
  cell: (x: T) => ReactNode;
  /** What the column is sorted by. Without it, it cannot be. */
  by?: (x: T) => string | number;
  /** Numbers stand on the right, and so does their heading. */
  num?: boolean;
  title?: (x: T) => string | undefined;
}
/** The one table of the program: every value stands below the heading of its column, and a click on a heading sorts. */
export function Table<T>({ label, cols, rows, id, first, height, grow, title, none = 'Nothing fits.' }: { label: string; cols: Col<T>[]; rows: T[]; id: (x: T) => string | number; first?: { col: number; down?: boolean }; height?: number; grow?: boolean; title?: (x: T) => string | undefined; none?: string }) {
  const [sort, setSort] = useState(first);
  const by = sort && cols[sort.col]?.by;
  const list = !by ? rows : [...rows].sort((a, b) => {
    const [x, y] = [by(a), by(b)];
    const d = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y), undefined, { numeric: true });
    return sort.down ? -d : d;
  });
  return (
    <div className={'list table' + (grow ? ' grow' : '')} role="table" aria-label={label} style={{ '--cols': cols.map((c) => c.w).join(' '), ...(height ? { maxHeight: height } : {}) } as CSSProperties}>
      <div role="row" className="heads">
        {cols.map((c, i) => {
          const on = sort?.col === i;
          return (
            <span key={i} role="columnheader" className={c.num ? 'num' : undefined} aria-sort={on ? (sort.down ? 'descending' : 'ascending') : undefined}>
              {c.by ? <button type="button" onClick={() => setSort({ col: i, down: on && !sort.down })}>{c.name}{on && <i className={sort.down ? 'down' : 'up'} />}</button> : c.name}
            </span>
          );
        })}
      </div>
      {list.map((x) => <div key={id(x)} role="row" title={title?.(x)}>{cols.map((c, i) => <span key={i} role="cell" className={c.num ? 'cut num' : 'cut'} title={c.title?.(x)}>{c.cell(x)}</span>)}</div>)}
      {!list.length && <div role="row"><span role="cell" className="g" style={{ gridColumn: '1/-1' }}>{none}</span></div>}
    </div>
  );
}

/** How critical a device is, 1 to 10. */
export const levelName = (n: number) => (n > 8 ? 'critical' : n > 6 ? 'high' : n > 3 ? 'medium' : 'low');
const levelColor = (n: number) => `var(--crit${n > 8 ? 4 : n > 6 ? 3 : n > 3 ? 2 : 1})`;
const levelStyle = (n: number) => ({ '--lv': levelColor(n) }) as CSSProperties;

/** Says "crit 9" in lists. A number alone would look like a count of something. */
export const Criticality = ({ n, full, onClick }: { n: number; full?: boolean; onClick?: () => void }) => {
  const title = `Criticality ${n} of 10, ${levelName(n)}`;
  const inner = <>{full ? <><span className="long">CRITICALITY</span><span className="short">CRIT</span></> : <span>crit</span>} {n}</>;
  const look = 'crit' + (full ? ' full' : '');
  return onClick ? <button type="button" className={look} style={levelStyle(n)} title={title} aria-label={`${title}. Change it`} onClick={onClick}>{inner}</button> : <span className={look} style={levelStyle(n)} title={title} aria-label={title} role="img">{inner}</span>;
};

/** Chooses a level, or none. Arrow keys move the choice. */
export function Scale({ value, onChange }: { value: number; onChange: (n: number) => void }) {
  const row = useRef<HTMLDivElement>(null);
  const go = (n: number) => (onChange(n), (row.current?.children[n] as HTMLElement).focus());
  const keys: Record<string, number> = { ArrowRight: value + 1, ArrowUp: value + 1, ArrowLeft: value - 1, ArrowDown: value - 1, Home: 0, End: 10, Delete: 0 };
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
      <span className="g" style={{ display: 'flex', justifyContent: 'space-between' }}><span>Criticality</span>{!!value && <span className="crit" style={{ ...levelStyle(value), fontSize: 'inherit', fontWeight: 600, textTransform: 'capitalize' }}>{levelName(value)}</span>}</span>
      <div ref={row} className="seg levels" role="radiogroup" aria-label="Criticality" onKeyDown={(e) => e.key in keys && (e.preventDefault(), go(Math.min(10, Math.max(0, keys[e.key]))))}>
        {Array.from({ length: 11 }, (_, n) => (
          <button type="button" key={n} role="radio" aria-checked={n === value} tabIndex={n === value ? 0 : -1} aria-label={n ? `${n}, ${levelName(n)}` : undefined} style={n ? levelStyle(n) : undefined} onClick={() => onChange(n)}>{n || 'Not marked'}</button>
        ))}
      </div>
    </div>
  );
}

export const Production = () => <span className="prod" title="Production" style={{ flex: 'none', fontSize: 11.5, fontWeight: 700, padding: '1px 6px', borderRadius: 3, background: 'var(--prod)', color: '#fff' }}>PROD<span className="rest">UCTION</span></span>;
