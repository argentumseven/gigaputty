import { useLayoutEffect, useRef, useState, type CSSProperties } from 'react';
import { colourOf, markerId, markers } from './colours';
import { set } from './state';
import { Btn, Ic, Text } from './ui';

export const Mark = ({ c, tall }: { c: string; tall?: boolean }) => <i aria-hidden="true" className={tall ? 'mark tall' : 'mark'} style={{ background: colourOf(c) }} />;
const nameOf = (c: string) => (!c ? 'None' : c.startsWith('#') ? c : (markers.find((m) => m[0] === markerId(c))?.[1] ?? c));

/** Chooses a marker colour: none, one of the list, or any other. */
export function ColourPick({ value, onChange, label = 'Marker', style }: { value: string; onChange: (c: string) => void; label?: string; style?: CSSProperties }) {
  const [at, setAt] = useState<DOMRect | null>(null);
  return (
    <>
      <button type="button" className="f pick" aria-label={label} aria-haspopup="dialog" aria-expanded={!!at} style={style} onClick={(e) => setAt(e.currentTarget.getBoundingClientRect())}>
        {value && <Mark c={value} />}
        <span>{nameOf(value)}</span>
        <Ic n="chev" s={11} />
      </button>
      {at && <Colours at={at} value={value} label={label} onChange={onChange} onClose={() => setAt(null)} />}
    </>
  );
}

/** Asks for a colour in a small window of its own. */
export const askColour = (title: string, value: string, run: (c: string) => void) => set({ popup: { kind: 'colour', title, value, run } });

export function Swatches({ value, onChange }: { value: string; onChange: (c: string) => void }) {
  const id = markerId(value);
  const own = value.startsWith('#');
  const [text, setText] = useState(own ? value : '#');
  const put = (t: string) => {
    setText(t);
    if (/^#[0-9a-f]{6}$/i.test(t)) onChange(t.toLowerCase());
  };
  return (
    <>
      <div className="swatches" role="radiogroup" aria-label="Colours">
        <button type="button" role="radio" aria-checked={!value} className="none" onClick={() => onChange('')}>No colour</button>
        {markers.map(([k, n]) => <button type="button" key={k} role="radio" aria-checked={k === id} aria-label={n} title={n} onClick={() => onChange(k)} style={{ background: colourOf(k) }} />)}
      </div>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <span style={{ flex: 1 }}>Any other</span>
        <input type="color" aria-label="Pick any colour" value={/^#[0-9a-f]{6}$/i.test(text) ? text : '#6f9dff'} onChange={(e) => put(e.target.value)} className="f" style={{ width: 40, padding: 3, height: 31 }} />
        <Text mono label="Colour as #rrggbb" value={text} onChange={(t) => put(t.startsWith('#') ? t : '#' + t)} style={{ width: 96, ...(own && { borderColor: 'var(--acc)' }) }} />
      </div>
    </>
  );
}

function Colours({ at, value, onChange, onClose, label }: { at: DOMRect; value: string; onChange: (c: string) => void; onClose: () => void; label: string }) {
  const box = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<CSSProperties>({ opacity: 0, left: 0, top: 0 });
  useLayoutEffect(() => {
    const r = box.current!.getBoundingClientRect();
    const below = at.bottom + 4 + r.height < window.innerHeight - 8;
    setPos({ left: Math.max(8, Math.min(at.left, window.innerWidth - r.width - 8)), top: below ? at.bottom + 4 : Math.max(8, at.top - 4 - r.height) });
    (box.current!.querySelector('[aria-checked=true]') as HTMLElement | null ?? box.current!).focus();
  }, []);
  return (
    <div className="under" onPointerDown={(e) => e.target === e.currentTarget && (e.preventDefault(), onClose())} onKeyDown={(e) => (e.key === 'Escape' || e.key === 'Enter') && (e.preventDefault(), e.stopPropagation(), onClose())}>
      <div ref={box} role="dialog" aria-label={label} tabIndex={-1} className="tile pop menu colours" style={pos}>
        <Swatches value={value} onChange={onChange} />
        <div style={{ display: 'flex', justifyContent: 'flex-end' }}><Btn pri onClick={onClose}>Done</Btn></div>
      </div>
    </div>
  );
}
