// Choosing colors: the picker itself, a swatch that opens it, and the choice of a marker.
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { colorOf, fromHSV, isHex, markerId, markers, toHSV, type HSV } from './colors';
import { set } from './state';
import { Btn, Ic, IconBtn, Text } from './ui';

export const Mark = ({ c, tall }: { c: string; tall?: boolean }) => <i aria-hidden="true" className={tall ? 'mark tall' : 'mark'} style={{ background: colorOf(c) }} />;
const nameOf = (c: string) => (!c ? 'None' : c.startsWith('#') ? c : (markers.find((m) => m[0] === markerId(c))?.[1] ?? c));
const near = (n: number) => Math.min(1, Math.max(0, n));

/** A field of shades, a slider for the hue, and the value to type. before is the color to compare with. */
export function Picker({ value, before, onChange, label = 'Color' }: { value: string; before?: string; onChange: (hex: string) => void; label?: string }) {
  const [c, setC] = useState<HSV>(() => toHSV(isHex(value) ? value : '#6f9dff'));
  const [text, setText] = useState(value);
  const field = useRef<HTMLDivElement>(null);
  // Follows a color that was chosen elsewhere. Gray has no hue, so the slider stays where it is.
  useEffect(() => {
    setText(value);
    if (isHex(value) && value.toLowerCase() !== fromHSV(c)) setC((o) => ({ ...toHSV(value), ...(toHSV(value).s === 0 && { h: o.h }) }));
  }, [value]);
  const put = (n: HSV) => {
    setC(n);
    setText(fromHSV(n));
    onChange(fromHSV(n));
  };
  const drag = (e: React.PointerEvent) => {
    const r = field.current!.getBoundingClientRect();
    put({ ...c, s: near((e.clientX - r.left) / r.width), v: near(1 - (e.clientY - r.top) / r.height) });
  };
  const keys = (e: React.KeyboardEvent) => {
    const n = e.shiftKey ? 0.1 : 0.01;
    const by = { ArrowLeft: [-n, 0], ArrowRight: [n, 0], ArrowUp: [0, n], ArrowDown: [0, -n] }[e.key];
    if (by) (e.preventDefault(), put({ ...c, s: near(c.s + by[0]), v: near(c.v + by[1]) }));
  };
  const typed = (t: string) => {
    const x = t.startsWith('#') ? t : `#${t}`;
    setText(x);
    const full = /^#[0-9a-f]{3}$/i.test(x) ? x : isHex(x) ? x : '';
    if (isHex(full)) (setC(toHSV(full)), onChange(full.toLowerCase()));
  };
  const Dropper = (window as unknown as { EyeDropper?: new () => { open: () => Promise<{ sRGBHex: string }> } }).EyeDropper;
  const now = isHex(value) ? value : fromHSV(c);
  return (
    <div className="picker" role="group" aria-label={label}>
      <div
        ref={field} className="shades" role="slider" tabIndex={0} aria-label="Shade. Left and right for how strong it is, up and down for how bright" aria-valuenow={Math.round(c.s * 100)} aria-valuetext={`${Math.round(c.s * 100)} % strong, ${Math.round(c.v * 100)} % bright`}
        style={{ '--h': fromHSV({ h: c.h, s: 1, v: 1 }) } as CSSProperties} onKeyDown={keys}
        onPointerDown={(e) => (e.currentTarget.setPointerCapture(e.pointerId), drag(e))} onPointerMove={(e) => e.buttons & 1 && drag(e)}
      >
        <i style={{ left: `${c.s * 100}%`, top: `${(1 - c.v) * 100}%`, background: now }} />
      </div>
      <input type="range" className="hue" aria-label="Hue" min={0} max={359} value={Math.round(c.h)} onChange={(e) => put({ ...c, h: +e.target.value })} />
      <div className="value">
        <span className="pair" aria-hidden="true">{before && isHex(before) && before !== now && <i title={`Before: ${before}`} style={{ background: before }} />}<i title={now} style={{ background: now }} /></span>
        <Text mono label={`${label} as #rrggbb`} value={text} onChange={typed} style={{ flex: 1, minWidth: 0, ...(text && !isHex(text) && { borderColor: 'var(--warn)' }) }} />
        {Dropper && <IconBtn icon="dropper" size={31} label="Take a color from the screen" onClick={() => void new Dropper().open().then((r) => typed(r.sRGBHex), () => {})} />}
      </div>
    </div>
  );
}

/** Something that floats beside what opened it. Escape, Enter and a click elsewhere close it. */
function Popover({ at, label, onClose, children }: { at: DOMRect; label: string; onClose: () => void; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const back = useRef(document.activeElement as HTMLElement | null);
  const [pos, setPos] = useState<CSSProperties>({ opacity: 0, left: 0, top: 0 });
  useLayoutEffect(() => {
    const r = box.current!.getBoundingClientRect();
    const below = at.bottom + 4 + r.height < window.innerHeight - 8;
    setPos({ left: Math.max(8, Math.min(at.left, window.innerWidth - r.width - 8)), top: below ? at.bottom + 4 : Math.max(8, at.top - 4 - r.height) });
    (box.current!.querySelector<HTMLElement>('[aria-checked=true]') ?? box.current!.querySelector<HTMLElement>('.shades') ?? box.current!).focus();
    return () => back.current?.focus?.();
  }, []);
  return (
    <div className="under" onPointerDown={(e) => e.target === e.currentTarget && (e.preventDefault(), onClose())} onKeyDown={(e) => (e.stopPropagation(), (e.key === 'Escape' || (e.key === 'Enter' && (e.target as HTMLElement).tagName !== 'BUTTON')) && (e.preventDefault(), onClose()))}>
      <div ref={box} role="dialog" aria-label={label} tabIndex={-1} className="tile pop menu colors" style={pos}>
        {children}
        <div style={{ display: 'flex', justifyContent: 'flex-end' }}><Btn pri onClick={onClose}>Done</Btn></div>
      </div>
    </div>
  );
}

/** A swatch that opens the picker. settle waits until the color stays, for changes that cost something. */
export function Swatch({ value, label, onChange, settle, className = 'cw', style, children }: { value: string; label: string; onChange: (hex: string) => void; settle?: boolean; className?: string; style?: CSSProperties; children?: ReactNode }) {
  const [at, setAt] = useState<DOMRect | null>(null);
  const [now, setNow] = useState(value);
  const [before, setBefore] = useState(value);
  const wait = useRef(0);
  const run = useRef(onChange);
  run.current = onChange;
  useEffect(() => setNow(value), [value]);
  const put = (c: string) => {
    setNow(c);
    window.clearTimeout(wait.current);
    if (settle) wait.current = window.setTimeout(() => run.current(c), 250);
    else onChange(c);
  };
  return (
    <>
      <button type="button" className={className} aria-label={label} title={`${label}: ${now}`} aria-haspopup="dialog" aria-expanded={!!at} data-value={now} style={{ background: now, ...style }} onClick={(e) => (setBefore(now), setAt(e.currentTarget.getBoundingClientRect()))}>{children}</button>
      {at && <Popover at={at} label={label} onClose={() => setAt(null)}><span className="g">{label}</span><Picker value={now} before={before} onChange={put} /></Popover>}
    </>
  );
}

/** Chooses a marker color: none, one of the list, or any other. */
export function ColorPick({ value, onChange, label = 'Marker', style }: { value: string; onChange: (c: string) => void; label?: string; style?: CSSProperties }) {
  const [at, setAt] = useState<DOMRect | null>(null);
  return (
    <>
      <button type="button" className="f pick" aria-label={label} aria-haspopup="dialog" aria-expanded={!!at} style={style} onClick={(e) => setAt(e.currentTarget.getBoundingClientRect())}>
        {value && <Mark c={value} />}
        <span>{nameOf(value)}</span>
        <Ic n="chev" s={11} />
      </button>
      {at && <Popover at={at} label={label} onClose={() => setAt(null)}><Swatches value={value} onChange={onChange} /></Popover>}
    </>
  );
}

/** Asks for a color in a small window of its own. */
export const askColor = (title: string, value: string, run: (c: string) => void) => set({ popup: { kind: 'color', title, value, run } });

export function Swatches({ value, onChange }: { value: string; onChange: (c: string) => void }) {
  const id = markerId(value);
  const [before] = useState(value);
  // The picker shows the color that is used now, also one from the list.
  const shown = value.startsWith('#') || !value ? value : getComputedStyle(document.querySelector('.app')!).getPropertyValue(`--m-${id}`).trim();
  return (
    <>
      <div className="swatches" role="radiogroup" aria-label="Colors">
        <button type="button" role="radio" aria-checked={!value} className="none" onClick={() => onChange('')}>No color</button>
        {markers.map(([k, n]) => <button type="button" key={k} role="radio" aria-checked={k === id} aria-label={n} title={n} onClick={() => onChange(k)} style={{ background: colorOf(k) }} />)}
      </div>
      <Picker value={shown} before={before.startsWith('#') ? before : undefined} onChange={onChange} label="Any other color" />
    </>
  );
}
