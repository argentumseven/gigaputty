import { useEffect, useRef, type CSSProperties, type ReactNode } from 'react';

const paths = {
  folder: 'M2 4h4l1.5 2H14v7H2z', plus: 'M8 3v10M3 8h10', search: 'M7 2.5a4.5 4.5 0 1 1 0 9 4.5 4.5 0 0 1 0-9zM10.5 10.5 14 14', x: 'M4 4l8 8M12 4l-8 8',
  files: 'M3 2h6l4 4v8H3zM9 2v4h4', tunnel: 'M1 8h5M10 8h5M6 5v6M10 5v6M6 8h4', eye: 'M1 8s2.5-4.5 7-4.5S15 8 15 8s-2.5 4.5-7 4.5S1 8 1 8zM8 6.2A1.8 1.8 0 1 1 8 9.8 1.8 1.8 0 0 1 8 6.2',
  script: 'M5 4 1.5 8 5 12M11 4l3.5 4-3.5 4', note: 'M3 2h10v12H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3', lock: 'M4 7.5h8V14H4zM5.5 7.5V5a2.5 2.5 0 0 1 5 0v2.5', unlock: 'M4 7.5h8V14H4zM5.5 7.5V5a2.5 2.5 0 0 1 4.8-1',
  split: 'M2 3h12v10H2zM8 3v10', fill: 'M2 3h12v10H2z', up: 'M8 13V3M4 7l4-4 4 4', down: 'M8 3v10M4 9l4 4 4-4', chev: 'M4 6l4 4 4-4', chevr: 'M6 4l4 4-4 4',
  drag: 'M6 3v.01M10 3v.01M6 8v.01M10 8v.01M6 13v.01M10 13v.01', help: 'M8 1.8a6.2 6.2 0 1 1 0 12.4A6.2 6.2 0 0 1 8 1.8zM6.2 6.3a1.85 1.85 0 1 1 2.7 1.65c-.6.35-.9.7-.9 1.35M8 11.4v.1',
  again: 'M13 8a5 5 0 1 1-1.5-3.5M13 2v3h-3', menu: 'M2.5 4.5h11M2.5 8h11M2.5 11.500h11', edit: 'M3 13l.8-3L11 2.800l2.200 2.200L6 12.200z',
  server: 'M2.5 2.500h11v4.500h-11zM2.500 9h11v4.500h-11zM5 4.750v.01M5 11.250v.01',
  gear: 'M2 4.500h6M11 4.500h3M9.500 3v3M2 11.500h3M8 11.500h6M6.500 10v3',
  gauge: 'M2.500 12.500a6.200 6.200 0 1 1 11 0M8 9.500l2.800-3.800M8 9.500v.01',
  link: 'M8 5.500V2.500M8 13.500v-3M5.500 8h-3M13.500 8h-3M8 5.500a2.500 2.500 0 1 1 0 5 2.500 2.500 0 0 1 0-5zM8 1v1.500h.01M8 13.500V15M1 8h1.500M13.500 8H15',
  left: 'M2 3h12v10H2zM6 3v10M11.5 6l-2 2 2 2', right: 'M2 3h12v10H2zM10 3v10M4.5 6l2 2-2 2', bottom: 'M2 3h12v10H2zM2 9.5h12M6 5l2 2 2-2',
};
export type Icon = keyof typeof paths;
export const Ic = ({ n, s = 16 }: { n: Icon; s?: number }) => (
  <svg aria-hidden="true" width={s} height={s} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth={n === 'drag' ? 2 : 1.4} strokeLinecap="round" strokeLinejoin="round" style={{ flex: 'none' }}>
    <path d={paths[n]} />
  </svg>
);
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

interface BtnProps { children?: ReactNode; onClick?: () => void; pri?: boolean; icon?: Icon; label?: string; style?: CSSProperties; disabled?: boolean; type?: 'button' | 'submit' }
export const Btn = ({ children, onClick, pri, icon, label, style, disabled, type = 'button' }: BtnProps) => (
  <button type={type} className={'btn' + (pri ? ' pri' : '')} onClick={onClick} aria-label={label} title={label} disabled={disabled} style={style}>
    {icon && <Ic n={icon} s={12} />}
    {children}
  </button>
);
export const IconBtn = ({ icon, label, onClick, on, size = 26 }: { icon: Icon; label: string; onClick: () => void; on?: boolean; size?: number }) => (
  <button type="button" aria-label={label} title={label} aria-pressed={on} onClick={onClick} className={on ? 'pri' : 'g'} style={{ display: 'grid', placeItems: 'center', width: size, height: size, borderRadius: 'min(var(--r),7px)' }}>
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
interface TextProps { value: string; onChange: (v: string) => void; mono?: boolean; placeholder?: string; type?: string; label?: string; auto?: boolean; style?: CSSProperties; list?: string }
export const Text = ({ value, onChange, mono, placeholder, type, label, auto, style, list }: TextProps) => (
  <input className={'f' + (mono ? ' m' : '')} type={type ?? 'text'} value={value} placeholder={placeholder} aria-label={label} autoFocus={auto} list={list} spellCheck={false} autoComplete="off" onChange={(e) => onChange(e.target.value)} style={style} />
);
export const Select = ({ value, options, onChange, label, style }: { value: string; options: [string, string][]; onChange: (v: string) => void; label?: string; style?: CSSProperties }) => (
  <select className="f" value={value} aria-label={label} onChange={(e) => onChange(e.target.value)} style={style}>
    {options.map(([v, t]) => (
      <option key={v} value={v}>
        {t}
      </option>
    ))}
  </select>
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
  return (
    <div onMouseDown={(e) => e.target === e.currentTarget && onClose()} style={{ position: 'fixed', inset: 0, zIndex: 40, display: 'grid', placeItems: 'center', background: 'rgba(0,0,0,.38)', padding: 20 }}>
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
/** How critical a device is, 1 to 10. */
export const levelName = (n: number) => (n > 8 ? 'critical' : n > 6 ? 'high' : n > 3 ? 'medium' : 'low');
const levelColour = (n: number) => `var(--crit${n > 8 ? 4 : n > 6 ? 3 : n > 3 ? 2 : 1})`;
const levelStyle = (n: number) => ({ '--lv': levelColour(n) }) as CSSProperties;

/** Says "crit 9" in lists. A number alone would look like a count of something. */
export const Criticality = ({ n, full, onClick }: { n: number; full?: boolean; onClick?: () => void }) => {
  const title = `Criticality ${n} of 10, ${levelName(n)}`;
  const inner = <><span>{full ? 'CRITICALITY' : 'crit'}</span> {n}</>;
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

export const Production = () => <span style={{ fontSize: 11.5, fontWeight: 700, padding: '1px 6px', borderRadius: 3, background: 'var(--prod)', color: '#fff' }}>PRODUCTION</span>;
