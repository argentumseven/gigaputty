// The one menu of the program: context menus, choices and the "new" menu.
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { get, set, useApp } from './state';
import { Ic, type Icon } from './icons';

export interface MenuItem {
  name: string;
  note?: string;
  noteLook?: CSSProperties;
  keys?: string;
  icon?: Icon;
  /** Shown in front instead of an icon. */
  mark?: ReactNode;
  /** A tick: true or false for things that can be on. */
  on?: boolean;
  off?: boolean;
  danger?: boolean;
  /** The look of the name, for font previews. */
  look?: CSSProperties;
  kind?: 'line' | 'head';
  run?: () => unknown;
}
export interface MenuState { x: number; y: number; top?: number; w?: number; label: string; items: MenuItem[]; back: HTMLElement | null }

export const line: MenuItem = { name: '', kind: 'line' };
export const head = (name: string): MenuItem => ({ name, kind: 'head' });

type At = HTMLElement | { clientX: number; clientY: number };
/** Opens a menu below an element, or where the mouse is. */
export function openMenu(at: At, label: string, items: (MenuItem | false | null | undefined | 0 | '')[]) {
  const list = items.filter((x): x is MenuItem => !!x).filter((x, i, l) => x.kind !== 'line' || (i > 0 && i < l.length - 1 && l[i - 1].kind !== 'line'));
  const back = document.activeElement as HTMLElement | null;
  if (at instanceof HTMLElement) {
    const r = at.getBoundingClientRect();
    set({ menu: { x: r.left, y: r.bottom + 4, top: r.top - 4, w: r.width, label, items: list, back } });
  } else set({ menu: { x: at.clientX, y: at.clientY, label, items: list, back } });
}

export function MenuHost() {
  const m = useApp((s) => s.menu);
  return m && <Menu key={`${m.x},${m.y},${m.label}`} m={m} />;
}

function Menu({ m }: { m: MenuState }) {
  const box = useRef<HTMLDivElement>(null);
  const usable = m.items.map((x, i) => (x.kind || x.off ? -1 : i)).filter((i) => i >= 0);
  const [at, setAt] = useState(() => m.items.findIndex((x) => x.on && !x.off));
  const [pos, setPos] = useState<CSSProperties>({ left: m.x, top: m.y, opacity: 0 });
  const typed = useRef({ text: '', when: 0 });
  useLayoutEffect(() => {
    const r = box.current!.getBoundingClientRect();
    const H = window.innerHeight;
    const left = Math.max(8, Math.min(m.x, window.innerWidth - r.width - 8));
    // At the mouse it moves up as far as it must, so that all of it is there.
    if (m.top === undefined) return setPos({ left, top: Math.max(8, Math.min(m.y, H - r.height - 8)), maxHeight: H - 16 });
    const below = H - m.y - 8;
    const above = m.top - 8;
    const up = r.height > below && above > below;
    const height = Math.min(r.height, up ? above : below);
    setPos({ left, top: up ? m.top - height : m.y, maxHeight: up ? above : Math.max(below, 80) });
  }, []);
  useEffect(() => {
    box.current?.focus();
    const gone = () => close();
    window.addEventListener('resize', gone);
    window.addEventListener('blur', gone);
    return () => (window.removeEventListener('resize', gone), window.removeEventListener('blur', gone));
  }, []);
  useEffect(() => void box.current?.querySelector('[data-at]')?.scrollIntoView({ block: 'nearest' }), [at, pos.top]);
  const close = () => {
    if (get().menu !== m) return;
    set({ menu: null });
    m.back?.focus?.();
  };
  const run = (x?: MenuItem) => {
    if (!x || x.off || x.kind) return;
    close();
    void x.run?.();
  };
  const step = (by: number) => {
    if (!usable.length) return;
    const i = usable.indexOf(at);
    setAt(usable[i < 0 ? (by > 0 ? 0 : usable.length - 1) : (i + by + usable.length) % usable.length]);
  };
  const keys = (e: React.KeyboardEvent) => {
    e.stopPropagation();
    if (e.key === 'Escape' || e.key === 'Tab') close();
    else if (e.key === 'ArrowDown') step(1);
    else if (e.key === 'ArrowUp') step(-1);
    else if (groups > 2 && (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) across(e.key === 'ArrowRight' ? 1 : -1);
    else if (e.key === 'Home') setAt(usable[0]);
    else if (e.key === 'End') setAt(usable[usable.length - 1]);
    else if (e.key === 'Enter' || (e.key === ' ' && !typed.current.text)) run(m.items[at]);
    else if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) {
      const t = typed.current;
      t.text = Date.now() - t.when > 800 ? e.key.toLowerCase() : t.text + e.key.toLowerCase();
      t.when = Date.now();
      const from = usable.filter((i) => i > at || t.text.length > 1);
      const hit = [...from, ...usable].find((i) => m.items[i].name.toLowerCase().startsWith(t.text));
      if (hit !== undefined) setAt(hit);
    } else return;
    e.preventDefault();
  };
  const front = m.items.some((x) => x.on !== undefined || x.icon || x.mark);
  // With many groups they lie next to each other. The arrows go across, too.
  const groups = m.items.filter((x) => x.kind === 'head').length;
  const across = (by: number) => {
    const all = [...box.current!.querySelectorAll<HTMLElement>('.item')];
    const from = box.current!.querySelector<HTMLElement>('[data-at]')?.getBoundingClientRect();
    if (!from) return step(by);
    const far = (e: HTMLElement) => {
      const r = e.getBoundingClientRect();
      return (r.left - from.left) * by > 20 && Math.abs(r.width - from.width) < 40 ? Math.abs(r.left - from.left) * 4 + Math.abs(r.top - from.top) : Infinity;
    };
    const to = all.filter((e) => !e.classList.contains('dim')).reduce<HTMLElement | null>((a, b) => (far(b) < (a ? far(a) : Infinity) ? b : a), null);
    if (to) setAt(+to.dataset.i!);
  };
  const row = (i: number) => {
    const x = m.items[i];
    if (x.kind === 'line') return <div key={i} role="separator" className="rule" />;
    if (x.kind === 'head') return <div key={i} className="g head">{x.name}</div>;
    return (
      <div
        key={i} role={x.on === undefined ? 'menuitem' : 'menuitemradio'} aria-checked={x.on} aria-disabled={x.off} data-at={i === at ? '' : undefined} data-i={i}
        className={'item' + (i === at ? ' at' : '') + (x.off ? ' dim' : '') + (x.danger ? ' bad' : '')}
        onPointerMove={() => !x.off && i !== at && setAt(i)} onClick={() => run(x)}
      >
        {front && <span className="tick">{x.on ? <Ic n="check" s={13} /> : x.mark ?? (x.icon && <Ic n={x.icon} s={14} />)}</span>}
        <span className="name" style={x.look}>{x.name}</span>
        {x.note && <span className="g note" style={x.noteLook}>{x.note}</span>}
        {x.keys && <span className="g keys">{x.keys}</span>}
      </div>
    );
  };
  return (
    <div
      className="under" onPointerDown={(e) => e.target === e.currentTarget && (e.preventDefault(), close())}
      onContextMenu={(e) => {
        e.preventDefault();
        if (e.target !== e.currentTarget) return;
        close();
        const { clientX, clientY } = e;
        requestAnimationFrame(() => document.elementFromPoint(clientX, clientY)?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX, clientY })));
      }}
    >
      <div ref={box} role="menu" aria-label={m.label} tabIndex={-1} className="tile pop menu" onKeyDown={keys} style={{ ...pos, minWidth: Math.max(m.w ?? 0, 150) }}>
        {groups > 2 ? inGroups(m.items).map((part, n) => (part.columns ? <div key={n} className="columns">{part.groups.map((g, k) => <div key={k}>{g.map(row)}</div>)}</div> : part.groups[0].map(row))) : m.items.map((_, i) => row(i))}
      </div>
    </div>
  );
}

/** What comes before the first heading, the groups, and what comes after the line that ends them. */
function inGroups(items: MenuItem[]) {
  const out: { columns: boolean; groups: number[][] }[] = [{ columns: false, groups: [[]] }];
  items.forEach((x, i) => {
    let now = out.at(-1)!;
    if (x.kind === 'head' && !now.columns) out.push((now = { columns: true, groups: [] }));
    if (x.kind === 'line' && now.columns) out.push((now = { columns: false, groups: [[]] }));
    if (x.kind === 'head') now.groups.push([]);
    now.groups.at(-1)!.push(i);
  });
  return out;
}

export type Option = [value: string, text: string] | [value: string, text: string, more: Partial<MenuItem>];
/** A choice from a list. What is chosen now is always shown, also when it is not in the list. */
export function Select({ value, options, onChange, label, style, disabled }: { value: string; options: Option[]; onChange: (v: string) => void; label?: string; style?: CSSProperties; disabled?: boolean }) {
  const now = options.find((o) => o[0] === value && !o[2]?.kind);
  const open = useApp((s) => !!s.menu && s.menu.label === (label ?? 'Choice') && s.menu.items.some((x) => x.on));
  const show = (e: { currentTarget: HTMLElement }) => openMenu(e.currentTarget, label ?? 'Choice', (now ? options : [[value, value || 'Not chosen'] as Option, ...options]).map(([v, name, more]) => (more?.kind ? { name, ...more } : { name, ...more, on: v === value, run: () => onChange(v) })));
  return (
    <button
      type="button" role="combobox" aria-haspopup="menu" aria-expanded={open} aria-label={label} disabled={disabled} className="f pick" style={style} data-value={value} onClick={show}
      onKeyDown={(e) => (e.key === 'ArrowDown' || e.key === 'ArrowUp') && (e.preventDefault(), show(e))}
    >
      {now?.[2]?.mark}
      <span style={now?.[2]?.look}>{now ? now[1] : value || 'Not chosen'}</span>
      <Ic n="chev" s={11} />
    </button>
  );
}
