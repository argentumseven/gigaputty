import { useEffect, useState, type CSSProperties } from 'react';
import { api } from './api';
import { fontStack, loadFont, terminalFonts } from './fonts';
import { head, openMenu, type MenuItem } from './menu';
import { attempt, set } from './state';
import { Ic } from './ui';

let installed: Promise<string[]> | undefined;
/** The monospaced fonts of this computer, without those that come with the program. */
export const installedFonts = () => (installed ??= api.Fonts().then((l) => (l ?? []).filter((f) => !terminalFonts.includes(f))).catch(() => []));

/** Chooses a font. Every one is shown as it looks. */
export function FontPick({ value, onChange, inherit, style }: { value: string; onChange: (f: string) => void; /** What applies when none is chosen, where that is possible. */ inherit?: string; style?: CSSProperties }) {
  const [more, setMore] = useState<string[]>([]);
  useEffect(() => void installedFonts().then(setMore), []);
  const now = value || (inherit === undefined ? terminalFonts[0] : '');
  const show = (e: { currentTarget: HTMLElement }) => {
    const item = (f: string): MenuItem => ({ name: f, look: { fontFamily: fontStack(f), fontSize: 14 }, note: '0O 1lI {}', noteLook: { fontFamily: fontStack(f), fontSize: 13 }, on: f === now, run: () => onChange(f) });
    openMenu(e.currentTarget, 'Font', [
      inherit !== undefined && { name: `As in the settings, ${inherit}`, on: !value, run: () => onChange('') },
      head('Come with the program'), ...terminalFonts.map(item),
      more.length > 0 && head('On this computer'), ...more.map(item),
      { name: '', kind: 'line' }, { name: 'Another one by its name…', icon: 'edit', run: () => set({ popup: { kind: 'text', title: 'Font of the terminal', label: 'Name of an installed font', value: now, run: (f) => f.trim() && onChange(f.trim()) } }) },
    ]);
  };
  return (
    <button type="button" role="combobox" aria-haspopup="menu" aria-expanded={false} aria-label="Font" className="f pick" style={style} onClick={show}>
      <span style={now ? { fontFamily: fontStack(now) } : undefined}>{now || `As in the settings, ${inherit}`}</span>
      <Ic n="chev" s={11} />
    </button>
  );
}

const sample: [string, string][][] = [
  [['sub', 'core-sw1#'], ['', 'show interfaces status']],
  [['', 'Gi1/0/14  uplink  '], ['good', 'connected'], ['', '   trunk  a-full']],
  [['', 'Gi1/0/15  printer '], ['bad', 'err-disabled'], ['', ' 20    auto']],
  [['', '0O 1lI| {}[]() <=> != ~~ 10.0.18.250 fe80::1']],
];
/** How the terminal looks with these settings. */
export function FontSample({ font, size, height, spacing }: { font?: string; size?: number; height?: number; spacing?: number }) {
  const [, there] = useState(0);
  useEffect(() => void attempt(loadFont(font).then(() => there((n) => n + 1))), [font]);
  return (
    <div className="scr sample" aria-label="Example" style={{ fontFamily: fontStack(font), fontSize: size || 13, lineHeight: height || 1.15, letterSpacing: spacing || 0 }}>
      {sample.map((l, i) => <div key={i}>{l.map(([c, t], k) => <span key={k} className={c && c !== 'sub' ? c : ''} style={c === 'sub' ? { opacity: 0.7 } : undefined}>{t}</span>)}</div>)}
    </div>
  );
}
