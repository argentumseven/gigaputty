// The editor for every colour of the window, the terminal and the highlighting.
import { useMemo, useState, type ReactNode } from 'react';
import { api, type Look } from './api';
import { themeFrom } from './Import';
import { newId } from './layout';
import { attempt, get, modeOf, saveSettings, set, toast, useApp } from './state';
import { ansiColours, markerColours, plainOf, shapeRange, terminalColours, themes, themeStyle, themeVars, windowColours, type CustomTheme, type Mode, type Shape } from './themes';
import { Btn, IconBtn, Led, Moon, Production, Range, Seg, Select, Sun, Text, useFocus } from './ui';

type Pair = [dark: string, light: string];
const nameOf = (id: string) => themes.find((t) => t[0] === id)?.[1] ?? 'Faceplate';
const fresh = (from: string): CustomTheme => ({ id: newId(), name: `My ${nameOf(from).toLowerCase()}`, from: themeVars[from] ? from : 'faceplate', colours: {}, shape: {} });

/** Contrast of two colours as WCAG counts it, 1 to 21. */
export function contrast(a: string, b: string): number {
  const [x, y] = [a, b].map((c) => [1, 3, 5].map((i) => parseInt(c.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0)).sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}
const pairs: [text: string, on: string, what: string][] = [['ink', 'side', 'Text on panels'], ['sub', 'side', 'Secondary text on panels'], ['ink', 'raise', 'Text on buttons'], ['on', 'fill', 'Text on the main button'], ['thi', 'thf', 'Focused title'], ['tink', 'term', 'Terminal text'], ['curt', 'cur', 'Text under the cursor']];

const sample: [string, string][][] = [
  [['prompt', 'core-sw-01#'], ['', 'show ip interface brief']],
  [['interface', 'Vlan10    '], ['address', ' 10.20.10.1 '], ['', ' YES NVRAM '], ['good', 'up    up']],
  [['interface', 'Gi1/0/14  '], ['muted', ' unassigned '], ['', ' YES unset '], ['bad', 'down  down']],
  [['protocol', 'O E2  '], ['address', '10.40.0.0/16 '], ['route', '[110/20]'], ['', ' via '], ['address', '172.16.0.1']],
  [['info', '%OSPF-5-ADJCHG'], ['', ': Nbr '], ['address', '10.255.0.2'], ['', ' to '], ['good', 'FULL']],
  [['bad', '     12 input errors, 12 CRC'], ['', ', '], ['muted', '0 frame']],
  [['', ' switchport access '], ['vlan', 'vlan 10']],
  [['good', 'Success rate is 80 percent (4/5)']],
];

export function Appearance({ first }: { first?: string }) {
  const s = useApp((x) => x);
  const mode = modeOf(s);
  const rules = s.rules.palette ?? [];
  const [t, setT] = useState<CustomTheme>(() => structuredClone(s.look.custom.find((c) => c.id === (first ?? s.look.theme)) ?? fresh(first ?? s.look.theme)));
  const [pal, setPal] = useState<Record<string, Pair>>({});
  const [size, setSize] = useState(s.cfg.settings.terminal.fontSize ?? 13);
  const [dirty, setDirty] = useState(false);
  const root = useFocus();
  const stored = s.look.custom.some((c) => c.id === t.id);
  const plain = useMemo(() => plainOf(t.from), [t.from]);
  const colours = { ...plain.colours, ...t.colours };
  const shape: Shape = { ...plain.shape, ...t.shape };
  const palette = rules.map((c) => ({ ...c, dark: pal[c.name]?.[0] ?? c.dark, light: pal[c.name]?.[1] ?? c.light }));

  const edit = (p: Partial<CustomTheme>) => (setT({ ...t, ...p }), setDirty(true));
  const load = (x: CustomTheme, changed = false) => (setT(structuredClone(x)), setPal({}), setDirty(changed));
  const guard = (run: () => void) => {
    if (!dirty) return run();
    set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: `The theme "${t.name}" has changes that are not saved.`, ok: 'Discard', danger: true, run } });
  };
  const close = () => guard(() => set({ dialog: null }));
  const save = async () => {
    const theme = { ...t, name: t.name.trim() || `My ${nameOf(t.from).toLowerCase()}` };
    set((x) => ({ look: { ...x.look, theme: theme.id, custom: x.look.custom.some((c) => c.id === theme.id) ? x.look.custom.map((c) => (c.id === theme.id ? theme : c)) : [...x.look.custom, theme] } }));
    for (const [name, [d, l]] of Object.entries(pal)) await attempt(api.SetPaletteColor(name, d, l));
    const term = get().cfg.settings.terminal;
    if (term.fontSize !== size) saveSettings({ terminal: { ...term, fontSize: size } });
    (setT(theme), setPal({}), setDirty(false));
    toast(`${theme.name} saved`);
  };
  const remove = () =>
    set({
      popup: {
        kind: 'confirm', title: 'Delete the theme?', text: `"${t.name}" is removed for good.`, ok: 'Delete', danger: true,
        run: () => {
          set((x) => ({ look: { ...x.look, theme: x.look.theme === t.id ? t.from : x.look.theme, custom: x.look.custom.filter((c) => c.id !== t.id) } }));
          load(fresh(t.from));
        },
      },
    });
  const read = async () => {
    const path = (await attempt(api.PickFiles('Themes and terminal colours', false)))?.[0];
    const found = path && (await attempt(api.Themes(path)));
    if (!found || !found.length) return;
    const list = found.map((x) => fromFile(x, t.from));
    const add = () => {
      if (list.length > 1) set((x) => ({ look: { ...x.look, custom: [...x.look.custom, ...list.slice(1)] } }));
      load(list[0], true);
      setPal(Object.fromEntries(Object.entries(found[0].rules ?? {}).filter(([k, v]) => v.length === 2 && rules.some((r) => r.name === k))) as Record<string, Pair>);
      toast(list.length > 1 ? `${list.length} themes read. The others are under Window theme.` : `${list[0].name} read. Save it to keep it.`);
    };
    guard(add);
  };
  const write = async () => {
    const path = await attempt(api.PickSave('Save the theme', `${t.name}.json`));
    if (!path) return;
    const changed = Object.fromEntries(palette.filter((c) => c.changed || pal[c.name]).map((c) => [c.name, [c.dark, c.light]]));
    const l: Look = { format: '', name: t.name, from: t.from, colours: t.colours, shape: t.shape as Record<string, number>, backdrop: t.backdrop, glow: t.glow, rules: changed };
    if ((await attempt(api.SaveTheme(path, l).then(() => true)))) toast('Theme saved to the file');
  };

  const head = (name: string) => <div style={{ ...grid, height: 27, alignItems: 'end', paddingBottom: 4 }}><h2 className="h">{name}</h2><span className="g" style={{ textAlign: 'center', fontSize: 12 }}>Dark</span><span className="g" style={{ textAlign: 'center', fontSize: 12 }}>Light</span></div>;
  const row = (key: string, name: string, v: Pair, run: (v: Pair) => void, undo?: () => void) => (
    <div key={key} className="row" style={{ ...grid, height: 24.5, alignItems: 'center' }}>
      <span style={{ display: 'flex', alignItems: 'center', gap: 4, minWidth: 0 }}>
        <span style={{ whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{name}</span>
        {undo && <IconBtn icon="again" size={20} label={`Undo ${name}`} onClick={undo} />}
      </span>
      {([0, 1] as const).map((i) => <input key={i} type="color" className="cw" aria-label={`${name}, ${i ? 'light' : 'dark'}`} title={v[i]} value={v[i]} onChange={(e) => run(i ? [v[0], e.target.value] : [e.target.value, v[1]])} />)}
    </div>
  );
  const mine = ([key, name]: readonly string[]) =>
    row(key, name, colours[key], (v) => edit({ colours: { ...t.colours, [key]: v } }), t.colours[key] && (() => edit({ colours: Object.fromEntries(Object.entries(t.colours).filter(([k]) => k !== key)) })));
  const slide = (name: string, value: number, min: number, max: number, unit: string, run: (v: number) => void) => (
    <div key={name} style={{ display: 'grid', gridTemplateColumns: '104px minmax(0,1fr) 42px', gap: 10, alignItems: 'center', height: 27 }}><span>{name}</span><Range label={name} value={value} min={min} max={max} onChange={run} /><span className="g">{value}{unit}</span></div>
  );
  const weak = (['dark', 'light'] as const).map((m, i) => pairs.filter(([a, b]) => contrast(colours[a][i], colours[b][i]) < 3).map(([, , what]) => `${what}, ${m}`)).flat();

  return (
    <div ref={root} tabIndex={-1} role="dialog" aria-label="Appearance" className="overlay" onKeyDown={(e) => e.key === 'Escape' && !s.popup && (e.stopPropagation(), close())}>
      <header className="bar top">
        <h1>Appearance</h1>
        <span className="g hide">Start from</span>
        <Select label="Start from" value={stored ? t.id : t.from} onChange={(id) => guard(() => load(s.look.custom.find((c) => c.id === id) ?? fresh(id)))} options={[...themes.map(([id, n]): [string, string] => [id, n]), ...s.look.custom.map((c): [string, string] => [c.id, c.name])]} style={{ width: 150 }} />
        <Text label="Name of the theme" value={t.name} onChange={(name) => edit({ name })} style={{ width: 170 }} />
        <Btn onClick={() => (setT({ ...t, colours: {}, shape: {}, backdrop: undefined, glow: undefined }), setPal({}), setDirty(true))}>Reset</Btn>
        {stored && <Btn onClick={remove}>Delete</Btn>}
        <span style={{ flex: 1 }} />
        <Btn onClick={() => void read()}>Import</Btn>
        <Btn onClick={() => void write()}>Export</Btn>
        <Btn onClick={close}>Close</Btn>
        <Btn pri disabled={!dirty && stored} onClick={() => void save()}>Save theme</Btn>
        <Seg label="Appearance" value={mode} onChange={(appearance) => saveSettings({ appearance })} options={[['light', <><Sun />Light</>], ['dark', <><Moon />Dark</>]]} />
      </header>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        <Column>
          {head('Window')}{windowColours.map(mine)}
          <div style={{ height: 10 }} />{head('Markers')}{markerColours.map(mine)}
          <h2 className="h" style={{ padding: '14px 0 4px' }}>Shape</h2>
          {shapeRange.map(([k, name, min, max, unit]) => slide(name, shape[k], min, max, unit, (v) => edit({ shape: { ...t.shape, [k]: v } })))}
        </Column>
        <Column>
          {head('Terminal')}{terminalColours.map(mine)}
          <div style={{ height: 10 }} />{head('ANSI colours')}{ansiColours.map(mine)}
          <h2 className="h" style={{ padding: '14px 0 4px' }}>Text and backdrop</h2>
          {slide('Terminal font', size, 7, 28, 'px', (v) => (setSize(v), setDirty(true)))}
          <Line name="Backdrop"><Seg label="Backdrop" value={t.backdrop ?? plain.backdrop} onChange={(backdrop) => edit({ backdrop })} options={[['none', 'Plain'], ['dots', 'Dots'], ['grid', 'Grid'], ['scan', 'Scan']]} /></Line>
          <Line name="Focus glow"><Seg label="Focus glow" value={(t.glow ?? plain.glow) ? 'on' : 'off'} onChange={(v) => edit({ glow: v === 'on' })} options={[['off', 'Off'], ['on', 'On']]} /></Line>
        </Column>
        <Column>
          {head('Highlighting')}
          {palette.map((c) => row(c.name, c.label, [c.dark, c.light], (v) => (setPal({ ...pal, [c.name]: v }), setDirty(true)), pal[c.name] ? () => setPal(Object.fromEntries(Object.entries(pal).filter(([k]) => k !== c.name))) : c.changed ? () => void attempt(api.SetPaletteColor(c.name, '', '')) : undefined))}
          <p className="g" style={{ margin: 0, paddingTop: 12 }}>Every rule set and every theme shares these. A single rule can still have a colour of its own.</p>
        </Column>
        <section className="hide" style={{ flex: 1.75, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          {(['dark', 'light'] as const).map((m) => <Preview key={m} t={t} mode={m} size={size} palette={palette} />)}
          {weak.length > 0 && <div className="tile" role="status" style={{ flex: 'none', padding: '9px 12px' }}><span className="warn">Hard to read: {weak.slice(0, 4).join('; ')}{weak.length > 4 ? ` and ${weak.length - 4} more` : ''}.</span></div>}
        </section>
      </div>
    </div>
  );
}

/** A theme from a file. Schemes of other terminals only bring terminal colours. */
function fromFile(l: Look, base: string): CustomTheme {
  const all = l.colours ?? {};
  if (!l.format) return { ...themeFrom({ name: l.name, colours: Object.fromEntries(Object.entries(all).map(([k, v]) => [k, v[0]])) }, base), name: l.name };
  const from = l.from && themeVars[l.from] ? l.from : 'faceplate';
  const plain = plainOf(from);
  const shape = Object.fromEntries(shapeRange.flatMap(([k, , min, max]) => (l.shape?.[k] === undefined ? [] : [[k, Math.min(max, Math.max(min, l.shape[k]))]])));
  const backdrop = (['none', 'dots', 'grid', 'scan'] as const).find((b) => b === l.backdrop);
  return { id: newId(), name: l.name, from, shape, backdrop, glow: l.glow, colours: Object.fromEntries(Object.entries(all).filter(([k, v]) => v.length === 2 && plain.colours[k])) as Record<string, Pair> };
}

const grid = { display: 'grid', gridTemplateColumns: 'minmax(0,1fr) 34px 34px', gap: '0 6px' } as const;
const Column = ({ children }: { children: ReactNode }) => <section className="tile" style={{ flex: 1, padding: '10px 13px 12px', overflow: 'auto', display: 'block' }}>{children}</section>;
const Line = ({ name, children }: { name: string; children: ReactNode }) => <div style={{ display: 'grid', gridTemplateColumns: '86px minmax(0,1fr)', gap: 8, alignItems: 'center', height: 35 }}><span>{name}</span><span>{children}</span></div>;

function Preview({ t, mode, size, palette }: { t: CustomTheme; mode: Mode; size: number; palette: Parameters<typeof themeStyle>[4] }) {
  const pill = { display: 'grid', placeItems: 'center', height: 25, padding: '0 10px', borderRadius: 'min(var(--r),7px)' } as const;
  return (
    <div className="app" role="img" aria-label={`Preview, ${mode}`} style={{ ...themeStyle(t.id, [t], mode, mode, palette), flex: 1, minHeight: 0, borderRadius: 'var(--r)', padding: 'var(--gap)', display: 'flex', flexDirection: 'column', gap: 'var(--gap)', overflow: 'hidden', fontSize: 12.5 }}>
      <div className="bar" style={{ display: 'flex', alignItems: 'center', gap: 6, height: 36, flex: 'none', padding: '0 6px', borderRadius: 'var(--r)' }}>
        <span style={{ ...pill, background: 'var(--fill)', color: 'var(--on)' }}>1 Core</span><span className="g" style={{ padding: '0 8px', flex: 1, whiteSpace: 'nowrap' }}>2 Servers</span>
        <span style={{ ...pill, border: '1px solid var(--line)', background: 'var(--field)' }}>Field</span><span style={{ ...pill, border: '1px solid var(--line)', background: 'var(--raise)' }}>Button</span>
      </div>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        <div className="tile" style={{ width: 112, flex: 'none', padding: 7, gap: 2 }}>
          <span className="g" style={{ padding: '2px 6px' }}>Core</span>
          {[['up', 'core-sw-01'], ['alert', 'web-02']].map(([c, n], i) => <span key={n} style={{ padding: '3px 6px', borderRadius: 'min(var(--r),5px)', background: i ? undefined : 'var(--sel)', display: 'flex', gap: 7, alignItems: 'center', whiteSpace: 'nowrap' }}><Led c={c} s={7} />{n}</span>)}
          <span style={{ padding: '3px 6px', color: 'var(--acc)' }}>Accent</span>
        </div>
        <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          <div className="tile on" style={{ flex: 1 }}>
            <div className="hd" style={{ height: 28 }}><strong style={{ fontWeight: 600 }}>core-sw-01</strong><Production /></div>
            <div className="scr" style={{ flex: 1, padding: '7px 9px', overflow: 'hidden' }}>
              <div className="t" style={{ fontSize: size, whiteSpace: 'pre' }}>
                {sample.map((line, i) => <div key={i}>{line.map(([c, text], k) => <span key={k} className={c}>{text}</span>)}</div>)}
                <div><span className="prompt">core-sw-01#</span><span style={{ background: 'var(--selb)' }}>selected</span> <span style={{ background: 'var(--find)' }}>match</span> <span style={{ background: 'var(--cur)', color: 'var(--curt)' }}>x</span></div>
              </div>
            </div>
          </div>
          <div className="tile" style={{ flex: 'none' }}>
            <div className="hd" style={{ height: 26 }}><span style={{ flex: 1 }}>web-02</span><span style={{ fontSize: 11, fontWeight: 700, padding: '0 5px', borderRadius: 3, background: 'var(--bcast)', color: '#0b0d0f' }}>Shares keys</span></div>
            <div className="scr" style={{ padding: '6px 9px', display: 'flex', gap: 3 }}>{ansiColours.map(([k]) => <span key={k} style={{ flex: 1, height: 13, borderRadius: 2, background: `var(--${k})` }} />)}</div>
          </div>
        </div>
      </div>
    </div>
  );
}
