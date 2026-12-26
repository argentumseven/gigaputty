import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { api, type Button, type ButtonBar, type HelpSection, type Item, type MacroPreview, type TabInfo } from './api';
import { chord } from './chord';
import { colorOf } from './colors';
import { ColorPick } from './ColorPick';
import { commands, gets, keysOf, usable } from './commands';
import { MacroEditor } from './macro/MacroEditor';
import { readAsk, readFor, readIf, readPause, readWait, tokenize, writeAsk, writeFor, writeIf, writePause, writeWait, type Token } from './macro/tokens';
import { head, line, openMenu, type MenuItem, type Option } from './menu';
import { readable } from './clean';
import { captured, PatternEditor, patternWords, Sample } from './regex/PatternEditor';
import { attempt, destinations, focused, get, openSession, saveAndOpen, set, subscribe, targets, toast, unchanged, useApp, type AppState } from './state';
import { macroTo, stackOf, termOf } from './term';
import { Btn, Field, Ic, IconBtn, Range, Seg, Select, Switch, Text, useFocus } from './ui';

// ---- which bar belongs to a session

// Only systems that take the commands. The others get the buttons for the program itself.
const families: [RegExp, string][] = [
  [/juniper/, 'juniper'], [/windows/, 'windows'], [/linux/, 'linux'], [/cisco-asa/, 'cisco-asa'], [/cisco/, 'cisco-ios'], [/arista/, 'arista'],
  [/paloalto/, 'paloalto'], [/fortinet/, 'fortinet'], [/checkpoint/, 'checkpoint'], [/f5/, 'f5'], [/nokia/, 'nokia'], [/mikrotik/, 'mikrotik'], [/ruckus/, 'ruckus'],
];
/** The bar that fits what the device is. */
function fitting(s: AppState, t: TabInfo | null): ButtonBar | undefined {
  const bars = s.cfg.bars ?? [];
  const kind = t && (t.detected || stackOf(s, t).find((x) => !x.off)?.id);
  const id = (kind === t?.detected && t?.bar) || families.find(([re]) => kind && re.test(kind))?.[1] || 'general';
  return bars.find((b) => b.id === id) ?? bars[0];
}
/** The one that was set for this session for good. */
const fixedBar = (s: AppState, t: TabInfo | null) => (s.cfg.bars ?? []).find((b) => b.id === t?.session.buttonBar);
/** The bar on screen: picked by hand just now, set for the session, or fitting the device. */
export function barFor(s: AppState, t: TabInfo | null): ButtonBar | undefined {
  return (s.cfg.bars ?? []).find((b) => b.id === s.barOf[t?.id ?? '']) ?? fixedBar(s, t) ?? fitting(s, t);
}
// A bar that was set for a session is there whenever one goes to it. Another one that was looked at in between does not stay.
let been: string | undefined;
subscribe(() => {
  const s = get();
  const t = s.ready ? focused(s) : null;
  if (t?.id === been) return;
  been = t?.id;
  if (t && s.barOf[t.id] && fixedBar(s, t)) set({ barOf: without(s.barOf, [t.id]) });
});
const without = (o: Record<string, string>, ids: string[]) => Object.fromEntries(Object.entries(o).filter(([k]) => !ids.includes(k)));

/** Sends a web request with the values of a session and tells how it went. */
export async function request(id: string, tab: string, ask = '') {
  const go = async () => {
    const a = await attempt(api.SendRequest(id, tab));
    if (a) toast(`${get().automation?.requests?.find((r) => r.id === id)?.name ?? 'Web request'}: ${a.text}, ${a.ms} ms`, a.status >= 400);
    if (tab) termOf(tab)?.term.focus();
  };
  if (ask) set({ popup: { kind: 'confirm', title: `${ask.replace(/…$/, '')}?`, text: 'Sends a web request.', ok: 'Send', run: () => void go() } });
  else await go();
}

// Leaving part of a command in several terminals is particularly risky:
// the user will finish it at the keyboard, where broadcast also applies.
function singleTarget(b: Button) {
  return b.action === 'insert' || (b.action === 'send' && b.target === 'single');
}

function unavailable(b: Button, t: TabInfo | null, s: AppState) {
  if (!singleTarget(b)) return '';
  if (!t || !gets(t)) return 'Open a terminal first.';
  if (s.broadcast.includes(t.id)) return 'Stop broadcasting before using this button.';
  if (b.action === 'insert' && (!b.value.trim() || /[\p{Cc}\p{Zl}\p{Zp}]|(?![\u200c\u200d])\p{Cf}/u.test(b.value))) return 'Enter one line of visible text in the button editor.';
  return '';
}

export function buttonTip(b: Button) {
  if (b.action === 'insert') return 'Insert without Enter · ' + b.value.trimEnd() + (b.tooltip ? ' · ' + b.tooltip : '');
  if (b.action === 'send' && b.target === 'single') return [readable(b.value), b.tooltip].filter(Boolean).join(' · ');
  return b.tooltip;
}

/** What a button does on its own, without asking. */
export async function press(b: Button) {
  const s = get();
  const t = focused(s);
  if (b.action === 'command') {
    const c = commands.find((x) => x.id === b.value);
    if (!c) return toast('This button does something that does not exist any more.');
    return usable(c, s) ? void c.run(t!, s) : toast(t ? `${c.name.replace(/…$/, '')} is not possible right now.` : 'Open a session first.');
  }
  if (b.action === 'session') return void openSession(b.value);
  if (b.action === 'request') return void request(b.value, t?.id ?? '', b.ask === 'always' && !s.automation?.requests?.find((r) => r.id === b.value)?.confirm ? b.label : '');
  const reason = unavailable(b, t, s);
  if (reason) return toast(reason, true);
  const single = singleTarget(b);
  const tabs = single ? [t!.id] : b.target === 'all' ? Object.values(s.tabs).filter((x) => gets(x)).map((x) => x.id) : t ? targets(t.id) : [];
  if (!tabs.length) return toast(b.target === 'all' ? 'No session is connected.' : 'Open a session first.');
  if (b.action !== 'script' && t && b.target !== 'all' && !gets(t)) return toast(`${t.session.name} is not connected.`);
  const reviewed = destinations(tabs);
  const run = () => {
    if (single) {
      const now = get();
      if (focused(now)?.id !== t!.id || !unchanged(reviewed, now.tabs)) return toast('The active terminal changed. Try again.', true);
      const reason = unavailable(b, now.tabs[t!.id], now);
      if (reason) return toast(reason, true);
    }
    if (b.action === 'insert') {
      const term = termOf(t!.id);
      if (!term) return toast('The terminal is not ready.', true);
      term.input(b.value);
    } else if (b.action === 'script') void attempt(api.RunScriptAt(t!.id, t!.generation, b.value, []));
    else macroTo(reviewed, b.label, b.value, t && b.value.includes('{{') ? (termOf(t.id)?.term.getSelection() ?? '') : '');
    if (t) termOf(t.id)?.term.focus();
  };
  if (b.action === 'script' && !t) return toast('Open a session first.');
  if (asks(b, tabs, s)) set({ popup: {
    kind: 'send', title: b.label.replace(/…$/, ''), text: b.action === 'script' ? '' : b.value, literal: b.action === 'insert',
    tabs: b.action === 'script' ? [t!.id] : tabs, danger: tabs.some((id) => s.tabs[id]?.session.production),
    ok: b.action === 'script' ? 'Run the script' : b.action === 'insert' ? 'Insert without Enter' : undefined, run,
  } });
  else run();
}

/** Whether a button asks before it runs. This goes by where it goes and by what the user chose, never by a guess about the commands in it. */
export function asks(b: Button, tabs: string[], s: AppState): boolean {
  if (tabs.length > 1 && tabs.some((id) => s.tabs[id]?.session.production)) return true;
  if (b.ask === 'always') return true;
  if (b.ask === 'never') return false;
  return tabs.length > 1 || (b.ask !== 'many' && tabs.some((id) => s.tabs[id]?.session.production));
}
const singleAskChoices: [string, string][] = [['', 'In production'], ['always', 'Always'], ['never', 'Never']];
export const askChoices: [string, string][] = [['', 'In production and for several sessions'], ['many', 'Only for several sessions'], ['always', 'Always'], ['never', 'Only for production broadcasts']];

/** The bars by group, for menus and choices. */
export function barGroups(bars: ButtonBar[]): [string, ButtonBar[]][] {
  const out: [string, ButtonBar[]][] = [];
  for (const b of bars) {
    const name = b.builtin ? (b.group ?? '') : 'Yours';
    const g = out.find((x) => x[0] === name);
    if (g) g[1].push(b);
    else out.push([name, [b]]);
  }
  return out;
}
export const barOptions = (bars: ButtonBar[]): Option[] => barGroups(bars).flatMap(([name, list]) => [...(name ? [['', name, { kind: 'head' }] as Option] : []), ...list.map((b): Option => [b.id, b.name])]);

/** The menu that switches between the bars. */
export function barMenu(at: HTMLElement) {
  const s = get();
  const t = focused(s);
  const key = t?.id ?? '';
  const now = barFor(s, t);
  const own = s.barOf[key];
  const rest = without(s.barOf, [key]);
  const fits = fitting(s, t);
  const fixed = fixedBar(s, t);
  const name = t?.session.name ?? '';
  const show = (id: string) => set({ barOf: { ...rest, [key]: id } });
  const pick = (b: ButtonBar): MenuItem => ({ name: b.name, on: b.id === own, mark: b === fixed && <Ic n="pin" s={13} />, run: () => (b === fixed ? set({ barOf: rest }) : show(b.id)) });
  // It counts for all tabs of this session, from now on.
  const always = (id: string, text: string) => async () => {
    const done = await attempt(api.EditSessions([t!.session.id], { buttonBar: id }).then(() => true));
    if (!done) return;
    set((x) => ({ barOf: without(x.barOf, Object.values(x.tabs).filter((o) => o.session.id === t!.session.id).map((o) => o.id)) }));
    toast(text);
  };
  const groups = barGroups((s.cfg.bars ?? []).filter((b) => b.id !== 'general'));
  const general = (s.cfg.bars ?? []).find((b) => b.id === 'general');
  openMenu(at, 'Button bar', [
    fixed && { name: `Set for ${name}`, note: fixed.name, on: !own, run: () => set({ barOf: rest }) },
    t && { name: 'Fits the device', note: fits?.name, on: fixed ? own === fits?.id : !own, run: () => (fixed && fits ? show(fits.id) : set({ barOf: rest })) },
    general && fits !== general && pick(general), !t && general && { ...pick(general), on: !own },
    ...groups.flatMap(([g, list]) => [head(g), ...list.map(pick)]), line,
    t && now && (!t.session.id ? { name: `Always use ${now.name} here`, note: 'Save the session first', icon: 'pin' as const, off: true }
      : now === fixed ? { name: `Stop always using ${now.name} for ${name}`, icon: 'pin' as const, run: always('', `${name} opens with the bar that fits the device`) }
      : { name: `Always use ${now.name} for ${name}`, icon: 'pin' as const, run: always(now.id, `${name} always opens with ${now.name}`) }),
    now && { name: `Edit ${now.name}…`, icon: 'edit', run: () => set({ dialog: { kind: 'buttons', bar: now.id } }) }, { name: 'New bar…', icon: 'plus', run: () => newBar() },
  ]);
}
export const newBar = () => set({ popup: { kind: 'text', title: 'New button bar', label: 'Name', value: '', run: (name) => name.trim() && void saveAndOpen({ id: '', name: name.trim(), buttons: [freshButton()] }, 0) } });
/** The next bar, or the one before. */
export function stepBar(by: number) {
  const s = get();
  const bars = s.cfg.bars ?? [];
  const i = bars.findIndex((b) => b.id === barFor(s, focused(s))?.id);
  if (bars.length) set({ barOf: { ...s.barOf, [focused(s)?.id ?? '']: bars[(i + by + bars.length) % bars.length].id } });
}

/** Another page of the bar on screen. */
export function stepPage(by: number, around = false) {
  const s = get();
  const id = barFor(s, focused(s))?.id;
  if (!id) return;
  const to = Math.min(s.barPage[id] ?? 0, s.barPages - 1) + by;
  set({ barPage: { ...s.barPage, [id]: around ? (to + s.barPages) % s.barPages : Math.max(0, Math.min(s.barPages - 1, to)) } });
}

// ---- the ribbon, used in the bar and in the editor

const slot = 118; // the least width of a button, enough for the names of the prebuilt ones
const high = 29;
const gap = 6;

interface RibbonProps { bar: ButtonBar; unlocked: boolean; /** So many lines at once, with pages for the others. 0 = all. */ lines?: number; selected: number; onSelect: (i: number) => void; onChange: (b: Button[], sel: number) => void }
/** The buttons, all of the same size so that every one keeps its place. */
export function Ribbon({ bar, unlocked, lines = 0, selected, onSelect, onChange }: RibbonProps) {
  const s = useApp((x) => x);
  const [drag, setDrag] = useState<number | null>(null);
  const list = bar.buttons ?? [];
  const t = focused(s);
  const box = useRef<HTMLDivElement>(null);
  const [cols, setCols] = useState(0);
  useLayoutEffect(() => {
    const el = box.current!;
    const measure = () => setCols(Math.max(1, Math.floor((el.clientWidth + gap) / (slot + gap))));
    measure();
    const o = new ResizeObserver(measure);
    o.observe(el);
    return () => o.disconnect();
  }, []);
  const per = cols * lines; // buttons on a page
  const pages = per ? Math.max(1, Math.ceil(list.length / per)) : 1;
  const page = Math.min(s.barPage[bar.id] ?? 0, pages - 1);
  const show = (i: number) => per && Math.floor(i / per) !== page && set((x) => ({ barPage: { ...x.barPage, [bar.id]: Math.floor(i / per) } }));
  useEffect(() => void (lines && s.barPages !== pages && set({ barPages: pages })), [pages, lines, s.barPages]);
  useEffect(() => void (unlocked && selected >= 0 && show(selected)), [unlocked, selected, list.length]);
  const empty = per ? pages * per - list.length : 0; // so that the last page is a whole one
  return (
    <div ref={box} role="toolbar" aria-label={`${bar.name} buttons`} className="shelf" style={lines ? { height: lines * (high + gap) - gap, overflow: 'clip' } : undefined}>
      <div key={bar.id} className="ribbon" style={{ gridTemplateColumns: `repeat(${cols || 1},minmax(0,1fr))`, transform: page ? `translateY(${-page * lines * (high + gap)}px)` : undefined }}>
      {list.map((b, i) => {
        const c = b.action === 'command' ? commands.find((x) => x.id === b.value) : undefined;
        const on = !unlocked && !!c?.on?.(t, s);
        const reason = unlocked ? '' : unavailable(b, t, s);
        const off = !!reason || (!unlocked && !!c && !usable(c, s));
        const keys = b.hotkey || (c ? keysOf(c, s) : '');
        const tip = [b.label.length > 13 ? b.label : '', reason, buttonTip(b) || c?.name || (b.action === 'send' ? readable(b.value) : ''), keys].filter(Boolean).join('  ');
        return (
        <button
          type="button" key={b.id || i} className={'btn' + (on ? ' lit' : '') + (off ? ' dim' : '')} title={unlocked ? undefined : tip} draggable={unlocked} aria-pressed={unlocked ? i === selected : c?.on ? on : undefined} aria-disabled={off || undefined}
          onContextMenu={(e) => {
            e.preventDefault();
            onSelect(i);
            openMenu(e, b.label, [
              { name: 'Edit…', icon: 'edit', run: () => set({ dialog: { kind: 'buttons', bar: bar.id, button: b.id } }) },
              { name: 'Duplicate', icon: 'copy', run: () => onChange([...list.slice(0, i + 1), { ...b, id: '', hotkey: undefined, label: `${b.label} copy` }, ...list.slice(i + 1)], i + 1) },
              { name: 'Remove', icon: 'trash', run: () => onChange(list.filter((_, k) => k !== i), Math.max(0, i - 1)) },
              line, { name: 'Add a button here…', icon: 'plus', run: () => void saveAndOpen({ ...bar, buttons: [...list.slice(0, i + 1), freshButton(), ...list.slice(i + 1)] }, i + 1) },
            ]);
          }}
          onFocus={() => drag === null && show(i)} onClick={() => (unlocked ? onSelect(i) : void press(b))}
          onDoubleClick={() => unlocked && set({ dialog: { kind: 'buttons', bar: bar.id, button: b.id } })}
          onDragStart={(e) => (e.dataTransfer.setData('text/plain', b.label), (e.dataTransfer.effectAllowed = 'move'), setDrag(i), onSelect(i))}
          onDragEnter={() => {
            if (drag === null || drag === i) return;
            const l = [...list];
            l.splice(i, 0, l.splice(drag, 1)[0]);
            setDrag(i);
            onChange(l, i);
          }}
          onDragOver={(e) => drag !== null && e.preventDefault()} onDragEnd={() => setDrag(null)}
          style={{ cursor: unlocked ? 'grab' : 'pointer', ...(unlocked && i === selected && { borderColor: 'var(--acc)', background: 'var(--sel)' }), opacity: drag === i ? 0.45 : 1 }}
        >
          {b.color && <i aria-hidden="true" className="mark tall" style={{ background: colorOf(b.color) }} />}
          {b.action === 'insert' && <Ic n="edit" s={13} />}
          {c?.icon && <Ic n={c.icon} s={13} />}
          <span className="cut">{b.label}</span>
        </button>
        );
      })}
      {Array.from({ length: list.length ? empty : 0 }, (_, i) => <i key={i} aria-hidden="true" className={unlocked ? 'free' : ''} />)}
      {!list.length && <span className="g" style={{ lineHeight: '29px', gridColumn: '1/-1' }}>This bar is empty.</span>}
      </div>
    </div>
  );
}

const freshButton = (): Button => ({ id: '', label: 'New button', action: 'send', value: '\\r' });

export function Bar() {
  const s = useApp((x) => x);
  const t = focused(s);
  const saved = barFor(s, t);
  const [draft, setDraft] = useState<ButtonBar | null>(null);
  const [sel, setSel] = useState(0);
  const timer = useRef(0);
  const flip = useRef(0);
  const root = useRef<HTMLElement>(null);
  useEffect(() => setDraft(null), [s.cfg.bars, saved?.id]);
  // The wheel turns the pages. A touchpad sends many small steps for one move.
  useEffect(() => {
    let sum = 0;
    let last = 0;
    const wheel = (e: WheelEvent) => {
      if (e.ctrlKey || !e.deltaY || get().barPages < 2) return;
      e.preventDefault();
      const now = Date.now();
      if (now - last > 250 || sum * e.deltaY < 0) sum = 0;
      last = now;
      sum += e.deltaMode ? e.deltaY * 40 : e.deltaY;
      if (Math.abs(sum) < 60) return;
      stepPage(Math.sign(sum));
      sum = 0;
    };
    const el = root.current;
    el?.addEventListener('wheel', wheel, { passive: false });
    return () => el?.removeEventListener('wheel', wheel);
  }, [!saved]);
  if (!saved) return null;
  const bar = draft?.id === saved.id ? draft : saved;
  const list = bar.buttons ?? [];
  const fixed = !!t && fixedBar(s, t)?.id === bar.id;
  const open = !s.panels.locked;
  const at = Math.min(sel, list.length - 1);
  const lines = s.panels.lines || 1;
  const pages = s.barPages;
  const page = Math.min(s.barPage[bar.id] ?? 0, pages - 1);
  const change = (buttons: Button[], i: number) => {
    setSel(i);
    const next = { ...bar, buttons };
    setDraft(next);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void attempt(api.SaveBar(next)), 350);
  };
  const move = (to: number) => {
    if (to < 0 || to >= list.length) return;
    const l = [...list];
    l.splice(to, 0, l.splice(at, 1)[0]);
    change(l, to);
  };
  return (
    <section ref={root} className="tile barbox" aria-label="Button bar" style={{ flex: 'none', padding: 9, gap: 9, ...(open && { boxShadow: 'var(--focus)' }) }}>
      <div className="barline">
        <button type="button" className="f pick" aria-haspopup="menu" aria-label={`Button bar: ${bar.name}`} title={fixed ? `${bar.name} is set for ${t!.session.name}. Click to switch to another bar` : 'Switch to another bar'} onClick={(e) => barMenu(e.currentTarget)}>{fixed && <Ic n="pin" s={12} />}<span>{bar.name}</span><Ic n="chev" s={11} /></button>
        <Ribbon bar={bar} unlocked={open} lines={lines} selected={open ? at : -1} onSelect={setSel} onChange={change} />
        <div className="pager" role="group" aria-label="Pages of the button bar" style={{ visibility: pages > 1 ? undefined : 'hidden' }}>
          <span className="flip">
            {([[-1, 'Previous page', 'chevu'], [1, 'Next page', 'chev']] as const).map(([by, name, icon]) => <button type="button" key={by} aria-label={name} title={`${name}. The mouse wheel does the same`} disabled={by < 0 ? page < 1 : page >= pages - 1} onClick={() => stepPage(by)} onDragEnter={() => (flip.current = window.setTimeout(() => stepPage(by), 350))} onDragLeave={() => window.clearTimeout(flip.current)}><Ic n={icon} s={11} /></button>)}
          </span>
          <span aria-live="polite">{page + 1}<span className="g">/{pages}</span></span>
        </div>
        <IconBtn icon={open ? 'unlock' : 'lock'} on={open} label={open ? 'Lock the bar' : 'Unlock to move, add or edit buttons'} onClick={() => set({ panels: { ...s.panels, locked: open } })} />
        <IconBtn icon="bottom" label="Hide the button bar" onClick={() => set({ panels: { ...s.panels, bar: false } })} />
      </div>
      {open && (
        <div style={{ display: 'flex', gap: 7, alignItems: 'center', flexWrap: 'wrap', borderTop: '1px solid var(--line)', paddingTop: 9 }}>
          <Btn icon="plus" onClick={() => { const l = [...list]; l.splice(at + 1, 0, freshButton()); change(l, at + 1); }}>Add button</Btn>
          {list[at] && (
            <>
              <span style={{ width: 1, height: 18, background: 'var(--line)', margin: '0 3px' }} />
              <strong style={{ fontWeight: 600 }}>{list[at].label}</strong>
              <span className="g">{at + 1} of {list.length}</span>
              <Btn label="Move left" onClick={() => move(at - 1)}>←</Btn>
              <Btn label="Move right" onClick={() => move(at + 1)}>→</Btn>
              <Btn onClick={() => { window.clearTimeout(timer.current); void saveAndOpen(bar, at); }}>Edit</Btn>
              <Btn onClick={() => { const l = [...list]; l.splice(at + 1, 0, { ...list[at], id: '', hotkey: undefined, label: list[at].label + ' copy' }); change(l, at + 1); }}>Duplicate</Btn>
              <Btn onClick={() => change(list.filter((_, i) => i !== at), Math.max(0, at - 1))}>Remove</Btn>
            </>
          )}
          <span className="g hide" style={{ flex: 1, textAlign: 'right' }}>Drag to rearrange. Nothing is sent while unlocked.</span>
          <span className="g">Lines</span>
          <Seg label="Lines at once" value={String(lines)} onChange={(n) => set({ panels: { ...s.panels, lines: +n } })} options={[['1', '1'], ['2', '2'], ['3', '3']]} />
        </div>
      )}
    </section>
  );
}

// ---- the editor

const insertions: [string, [string, string][]][] = [
  ['Keys', [['Enter', '\\r'], ['New line', '\\n'], ['Tab', '\\t'], ['Escape', '\\e'], ['Ctrl+C', '\\x03'], ['Ctrl+Z', '\\x1a'], ['Break', '{{break}}'], ['Pause', '\\p']]],
  ['Values', [['Username', '{{username}}'], ['Password', '{{password}}'], ['Enable password', '{{enable}}'], ['Host', '{{host}}'], ['Date', '{{date}}'], ['Clipboard', '{{clipboard}}'], ['Selection', '{{selection}}']]],
  ['Ask', [['Ask for a value…', '{{?Value}}'], ['Pick from a list…', '{{?Choose|first|second}}'], ['Hidden value…', '{{?!Secret}}']]],
  ['Output', [['Wait for text…', '{{wait:text}}'], ['Capture text…', '{{wait 5 or continue:(?<value>\\S+)}}'], ['Captured value', '{{$value}}'], ['If / else…', '{{if:text}}{{else}}{{end}}']]],
  ['Repeat', [['For each in a list…', '{{for item:a,b,c}}{{$item}}{{end}}'], ['For a range…', '{{for n:1-4}}{{$n}}{{end}}']]],
];
const samples: Record<string, string[]> = {
  'cisco-ios': ['sw#show mac address-table | include 7c2e', '  10  0050.56a1.7c2e  DYNAMIC  Gi1/0/14', '  20  0050.56a1.9f07  DYNAMIC  Te1/1/1', 'sw#show interfaces Gi1/0/14 | include line', 'GigabitEthernet1/0/14 is up, line protocol is up (connected)', 'sw#'],
  'cisco-nxos': ['nx-01# show mac address-table | include 7c2e', '*   10     0050.56a1.7c2e   dynamic  0         F      F    Eth1/14', 'nx-01# show interface Eth1/14 brief', 'Eth1/14       10      eth  access up      none                       10G(D) --', 'nx-01#'],
  'cisco-iosxr': ['RP/0/RP0/CPU0:pe-01#show ipv4 interface brief', 'Interface                      IP-Address      Status          Protocol Vrf-Name', 'TenGigE0/0/0/0                 10.0.0.1        Up              Up       default', 'RP/0/RP0/CPU0:pe-01#'],
  juniper: ['admin@fw> show interfaces terse ge-0/0/2', 'Interface               Admin Link Proto    Local', 'ge-0/0/2.0              up    down inet     10.0.2.1/24', 'admin@fw>'],
  linux: ['root@web-02:~# systemctl is-active nginx', 'failed', 'root@web-02:~# ss -tln', 'LISTEN  0  511  127.0.0.1:8080  0.0.0.0:*', 'root@web-02:~#'],
  'hermes-agent': ['❯ /status', 'Session', 'Model   llama3.2', '❯ '],
  'ollama-chat': ['>>> /show info', '  Model', '    architecture        llama', '>>> '],
  'llama-cli': ['available commands:', '  /regen    regenerate the last response', '> '],
  'ai-shell': ['$ ollama list', 'NAME           ID              SIZE', 'hermes3:8b     123456789abc    4.7 GB', '$ '],
  windows: ['PS C:\\Users\\svc-admin> Get-Service Spooler,MSSQLSERVER', 'Running  Spooler            Print Spooler', 'Stopped  MSSQLSERVER        SQL Server (MSSQLSERVER)', 'PS C:\\Users\\svc-admin>'],
};
samples['active-directory'] = samples.windows;
samples.general = samples['linux-debian'] = samples['linux-redhat'] = samples['linux-other'] = samples.linux;
samples['cisco-ios-router'] = ['rt#show interfaces Gi0/0/0 | include line protocol|drops', 'GigabitEthernet0/0/0 is up, line protocol is up', '  Input queue: 0/375/0/0 (size/max/drops/flushes); Total output drops: 14', 'rt#'];
samples['cisco-asa'] = ['fw-01# show nameif', 'Interface                Name                     Security', 'GigabitEthernet0/0       outside                    0', 'GigabitEthernet0/1       inside                   100', 'fw-01# show conn count', '1284 in use, 9120 most used', 'fw-01#'];
samples['juniper-srx'] = samples.juniper;
samples.sonic = samples.linux;
samples.arista = ['leaf-01#show interfaces status', 'Port       Name        Status       Vlan     Duplex Speed  Type', 'Et1        srv-01      connected    10       full   10G    10GBASE-SR', 'leaf-01#'];

const stepColor: Record<string, string> = { ask: 'info', wait: 'warn', if: 'keyword', else: 'keyword', for: 'route', sleep: 'muted', break: 'muted' };

/** What a button does, and with what. */
function Does({ b, edit }: { b: Button; edit: (p: Partial<Button>) => void }) {
  const s = useApp((x) => x);
  const [scripts, setScripts] = useState<[string, string][]>([]);
  useEffect(() => {
    if (b.action === 'script') void api.Scripts().then((l) => setScripts((l?.files ?? []).map((f) => [f.path, f.name])));
  }, [b.action]);
  const what: Record<string, [label: string, options: [string, string][], none: string]> = {
    session: ['Session', (s.cfg.sessions ?? []).map((x) => [x.id, [x.folder, x.name].filter(Boolean).join('/')]), 'Save a session first.'],
    script: ['Script', scripts, 'Write a script first.'],
    command: ['Command', commands.filter((c) => !/^(space-\d|log-start|log-stop|record-stop)$/.test(c.id)).map((c) => [c.id, `${c.group}: ${c.name}`]), ''],
    request: ['Web request', (s.automation?.requests ?? []).map((r) => [r.id, r.name]), 'Make one under Automation, Web requests.'],
  };
  const x = what[b.action];
  return (
    <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end' }}>
      <Field label="What it does" style={{ flex: '0 0 210px' }}><Select value={b.action || 'send'} options={[['send', 'Sends text or a macro'], ['insert', 'Inserts without Enter'], ['session', 'Opens a session'], ['script', 'Runs a script'], ['command', 'Does something in this program'], ['request', 'Sends a web request']]} onChange={(action) => edit({ action, target: '', value: action === 'send' ? '\\r' : '' })} /></Field>
      {b.action === 'insert' && <Field label="Text to type in the active terminal, without Enter" style={{ flex: '1 1 260px' }}><Text mono value={b.value} onChange={(value) => edit({ value })} /></Field>}
      {x && (x[1].length ? <Field label={x[0]} style={{ flex: '1 1 220px' }}><Select value={b.value} options={[...(x[1].some(([id]) => id === b.value) ? [] : [[b.value, b.value ? 'Does not exist any more' : 'Choose one'] as [string, string]]), ...x[1]]} onChange={(value) => edit({ value })} /></Field> : <span className="g" style={{ lineHeight: '31px' }}>{x[2]}</span>)}
    </div>
  );
}

export function ButtonEditor({ bar: barId, button }: { bar: string; button?: string }) {
  const bars = useApp((s) => s.cfg.bars) ?? [];
  const tab = useApp((s) => focused(s)?.id);
  const [bar, setBar] = useState<ButtonBar>(() => structuredClone(bars.find((b) => b.id === barId) ?? bars[0]));
  const [sel, setSel] = useState(() => Math.max(0, bar.buttons?.findIndex((b) => b.id === button) ?? 0));
  const [dirty, setDirty] = useState(false);
  const [token, setToken] = useState<number | null>(null);
  const [piece, setPiece] = useState(0);
  const [help, setHelp] = useState(false);
  const [live, setLive] = useState(false);
  const [preview, setPreview] = useState<MacroPreview>({ questions: [], steps: [] });
  const caret = useRef(0);
  const root = useFocus();
  const list = bar.buttons ?? [];
  const b = list[Math.min(sel, list.length - 1)] as Button | undefined;

  useEffect(() => {
    if (!b || b.action !== 'send') return;
    let current = true;
    const id = window.setTimeout(() => void api.PreviewMacro(b.value, {}).then((p) => current && setPreview(p)), 120);
    return () => ((current = false), window.clearTimeout(id));
  }, [b?.value, b?.action]);

  const change = (buttons: Button[], at = sel) => (setBar({ ...bar, buttons }), setSel(at), setDirty(true));
  const edit = (p: Partial<Button>) => change(list.map((x, i) => (i === sel ? { ...x, ...p } : x)));
  const pickButton = (i: number) => (setSel(i), setToken(null), setPiece(0));
  const tokens = useMemo(() => tokenize(b?.value ?? ''), [b?.value]);
  const cur = token !== null ? tokens[token] : undefined;
  const setSrc = (src: string) => edit({ value: tokens.map((t, i) => (i === token ? src : t.src)).join('') });
  const insert = (src: string) => {
    if (!b) return;
    // After the selected bubble, or where the caret was.
    const at = token !== null ? tokens.slice(0, token + 1).reduce((n, t) => n + t.src.length, 0) : Math.min(caret.current, b.value.length);
    const value = b.value.slice(0, at) + src + b.value.slice(at);
    edit({ value });
    caret.current = at + src.length;
    // Select what was inserted, so that it can be filled in.
    let n = 0;
    const i = tokenize(value).findIndex((t) => (n += t.src.length) > at);
    setToken(i >= 0 && ['ask', 'wait', 'if', 'for', 'pause', 'captured'].includes(tokenize(value)[i].kind) ? i : null);
    setPiece(0);
  };
  const close = () => {
    const go = () => set({ dialog: null });
    if (dirty) set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: `The bar "${bar.name}" has changes that are not saved.`, ok: 'Discard', danger: true, run: go } });
    else go();
  };
  const save = async () => {
    const saved = await attempt(api.SaveBar(bar));
    if (!saved) return false;
    setBar(structuredClone(saved));
    setDirty(false);
    toast(`${bar.name} saved`);
    return true;
  };
  const openBar = (x: ButtonBar) => {
    if (dirty) return toast('Save or close first. This bar has changes.', true);
    setBar(structuredClone(x));
    pickButton(0);
  };

  const pattern = cur?.kind === 'wait' ? readWait(cur.src).pattern : cur?.kind === 'if' ? readIf(cur.src).pattern : cur?.kind === 'ask' ? readAsk(cur.src).pattern : null;
  const setPattern = (p: string) => cur && setSrc(cur.kind === 'wait' ? writeWait({ ...readWait(cur.src), pattern: p }) : cur.kind === 'if' ? writeIf({ ...readIf(cur.src), pattern: p }) : writeAsk({ ...readAsk(cur.src), pattern: p }));
  const single = b && singleTarget(b);
  const lines = useMemo(() => (live && tab && termOf(tab)?.lastLines(14)) || samples[bar.id] || samples['cisco-ios'], [live, tab, bar.id]);
  const got = pattern !== null ? captured(pattern, lines) : { found: false, names: [] };

  return (
    <div ref={root} tabIndex={-1} role="dialog" aria-label="Buttons" onKeyDown={(e) => e.key === 'Escape' && (e.stopPropagation(), close())} className="overlay">
      <header className="bar top">
        <h1>Buttons</h1>
        <span className="g" style={{ flex: 1 }}>Bars, macros and hotkeys</span>
        {bar.builtin && <Btn onClick={() => void attempt(api.DeleteBar(bar.id)).then(() => (setDirty(false), set({ dialog: null })))}>Restore the original</Btn>}
        <Btn onClick={close}>Close</Btn>
        <Btn pri disabled={!dirty} onClick={() => void save()}>Save</Btn>
      </header>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        <nav className="tile hide" aria-label="Bars" style={{ width: 204, flex: 'none', padding: 8, overflow: 'auto' }}>
          {barGroups(bars).map(([name, list]) => (
            <div key={name} role="group" aria-label={name || undefined} style={{ flex: 'none', display: 'flex', flexDirection: 'column' }}>
              {name && <div className="g" style={{ padding: '12px 9px 4px' }}>{name}</div>}
              {list.map((x) => <button type="button" key={x.id} aria-current={x.id === bar.id || undefined} className={'nav' + (x.id === bar.id ? ' y' : '')} style={{ height: 30 }} onClick={() => openBar(x)}>{x.name}</button>)}
            </div>
          ))}
          <div style={{ height: 8, flex: 'none' }} />
          <button type="button" className="nav" style={{ height: 30 }} onClick={() => !dirty ? void attempt(api.SaveBar({ id: '', name: 'New bar', buttons: [freshButton()] })).then((n) => n && (setBar(structuredClone(n)), pickButton(0))) : toast('Save or close first. This bar has changes.', true)}>
            <Ic n="plus" s={12} />New bar
          </button>
        </nav>
        <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          <section className="tile" style={{ flex: 'none', padding: '10px 12px', gap: 9 }}>
            <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
              {bar.builtin ? <strong style={{ fontWeight: 600 }}>{bar.name} bar</strong> : <Text label="Name of the bar" value={bar.name} onChange={(name) => (setBar({ ...bar, name }), setDirty(true))} style={{ width: 190 }} />}
              <span className="g" style={{ flex: 1 }}>In the order it has on screen. Drag, or use the arrows.</span>
              <Btn label="Move left" onClick={() => { if (sel < 1) return; const l = [...list]; l.splice(sel - 1, 0, l.splice(sel, 1)[0]); change(l, sel - 1); }}>←</Btn>
              <Btn label="Move right" onClick={() => { if (sel >= list.length - 1) return; const l = [...list]; l.splice(sel + 1, 0, l.splice(sel, 1)[0]); change(l, sel + 1); }}>→</Btn>
              <Btn disabled={!b} onClick={() => { const l = [...list]; l.splice(sel + 1, 0, { ...b!, id: '', hotkey: undefined, label: b!.label + ' copy' }); change(l, sel + 1); }}>Duplicate</Btn>
              <Btn disabled={!b} onClick={() => (change(list.filter((_, i) => i !== sel), Math.max(0, sel - 1)), setToken(null))}>Remove</Btn>
              <Btn icon="plus" onClick={() => { const l = [...list]; l.splice(sel + 1, 0, freshButton()); change(l, sel + 1); setToken(null); }}>Button</Btn>
            </div>
            <Ribbon bar={bar} unlocked selected={sel} onSelect={pickButton} onChange={(l, i) => (change(l, i), setToken(null))} />
          </section>
          {b && (
            <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
              <main className="tile" style={{ flex: 1.55, padding: '16px 18px', gap: 13, overflow: 'auto' }}>
                <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
                  <Field label="Label" style={{ flex: '1 1 130px' }}><Text value={b.label} onChange={(label) => edit({ label })} /></Field>
                  <Field label="Tooltip" style={{ flex: '2 1 200px' }}><Text value={b.tooltip ?? ''} onChange={(tooltip) => edit({ tooltip })} /></Field>
                  <Field label="Hotkey" style={{ flex: '0 1 130px' }}><Hotkey value={b.hotkey ?? ''} onChange={(hotkey) => edit({ hotkey })} /></Field>
                  <Field label="Marker" style={{ flex: '0 1 122px' }}><ColorPick value={b.color ?? ''} onChange={(color) => edit({ color })} /></Field>
                </div>
                <Does b={b} edit={(p) => (edit(p), setToken(null))} />
                {b.action === 'send' && <><div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
                    <span className="g" style={{ flex: 1 }}>Text to send. Click a bubble to change it.</span>
                    {cur && cur.kind !== 'text' && <Btn icon="plus" onClick={() => setToken(null)}>Insert</Btn>}
                    <Btn pri={help} onClick={() => setHelp(!help)}><Ic n="help" s={15} />Help</Btn>
                  </div>
                  <MacroEditor key={b.id || sel} value={b.value} selected={token} onSelect={(i) => (setToken(i), setPiece(0))} onChange={(value) => (edit({ value }), setToken(null))} caretRef={caret} />
                  {preview.error && <span className="bad" role="alert">{preview.error}</span>}
                </div>
                <div style={{ borderTop: '1px solid var(--line)', paddingTop: 12 }}>
                  {cur && cur.kind !== 'text' ? (
                    <TagEditor key={token} t={cur} setSrc={setSrc} pattern={pattern} setPattern={setPattern} piece={piece} setPiece={setPiece} remove={() => (setSrc(''), setToken(null))} />
                  ) : (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
                      {insertions.map(([name, l]) => (
                        <div key={name} style={{ display: 'grid', gridTemplateColumns: '62px minmax(0,1fr)' }}>
                          <span className="g" style={{ lineHeight: '27px' }}>{name}</span>
                          <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>{l.map(([label, src]) => <Btn key={label} style={{ height: 27 }} onClick={() => insert(src)}>{label}</Btn>)}</span>
                        </div>
                      ))}
                    </div>
                  )}
                </div></>}
                <div style={{ display: 'flex', gap: 22, flexWrap: 'wrap', alignItems: 'flex-end' }}>
                  {!['command', 'session'].includes(b.action) && <Field label="Ask before it runs" style={{ width: 300 }}><Select label="Ask before it runs" value={single && b.ask === 'many' ? 'never' : b.ask ?? ''} options={single ? singleAskChoices : askChoices} onChange={(ask) => edit({ ask })} /></Field>}
                  {b.action === 'send' && <Field label="Send to" style={{ width: 275 }}><Select label="Send to" value={b.target === 'broadcast' ? '' : b.target ?? ''} options={[['', 'Active terminal or broadcast group'], ['single', 'Active terminal, block during broadcast'], ['all', 'All connected sessions']]} onChange={(target) => edit({ target })} /></Field>}
                  {b.action === 'insert' && <span className="g">Types one line literally. It leaves the cursor at the prompt and is disabled during broadcast.</span>}
                </div>
              </main>
              {b.action === 'send' && <aside style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
                {help ? (
                  <Help onClose={() => setHelp(false)} onInsert={insert} />
                ) : (
                  <>
                    <section className="tile" style={{ flex: 1 }}>
                      <div className="hd" style={{ height: 38 }}>
                        <strong style={{ fontWeight: 600, flex: 1 }}>Try it on {live ? 'this session' : 'sample output'}</strong>
                        <button type="button" onClick={() => setLive(!live)} disabled={!tab}>{live ? 'Use the sample' : 'Use this session'}</button>
                      </div>
                      <div className="scr" style={{ flex: 1, padding: '10px 13px', overflow: 'auto' }}>
                        <Sample lines={lines} value={pattern ?? ''} onAdd={(src) => {
                          if (pattern === null) return insert(`{{wait 5 or continue:${src}}}`);
                          setPattern(pattern + src);
                          setPiece(99);
                        }} />
                      </div>
                      <div style={{ padding: '9px 13px', borderTop: '1px solid var(--line)', display: 'flex', gap: 14, flexWrap: 'wrap' }}>
                        {pattern !== null && <span className={got.found ? 'good' : 'warn'}>{got.found ? 'Found' : 'Nothing here matches'}</span>}
                        {got.names.map(([n, v]) => <span key={n}>{n} is <span className="m good">{v}</span></span>)}
                        <span className="g" style={{ flex: 1, textAlign: 'right' }}>{pattern === null ? 'Click words to wait for them' : 'Click words to add bubbles'}</span>
                      </div>
                    </section>
                    <section className="tile" style={{ flex: 0.8 }}>
                      <div className="hd" style={{ height: 38 }}><strong style={{ fontWeight: 600 }}>What it does, step by step</strong></div>
                      <div className="m" style={{ padding: '10px 13px', fontSize: 12, overflow: 'auto' }}>
                        {(preview.questions ?? []).map((q) => <Step key={q.label} name="Ask" color="info">{q.label}</Step>)}
                        {(preview.steps ?? []).map((x, i) => <PreviewStep key={i} x={x} />)}
                      </div>
                    </section>
                  </>
                )}
              </aside>}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

const Step = ({ name, color, children, depth = 0 }: { name: string; color?: string; children: ReactNode; depth?: number }) => (
  <div style={{ display: 'flex', gap: 10, padding: '3px 0' }}>
    <span className={color} style={{ width: 62, flex: 'none' }}>{name}</span>
    <span style={{ paddingLeft: depth * 14, overflowWrap: 'anywhere' }}>{children}</span>
  </div>
);
const ifWords = (t: string) => {
  const m = /^(‹[^›]+›) (.*)$/s.exec(t);
  return !m ? `the output has ${patternWords(t)}` : m[2] === '.' ? `${m[1]} was found` : `${m[1]} is ${patternWords(m[2])}`;
};
const PreviewStep = ({ x }: { x: Item }) => (
  <Step name={x.kind[0].toUpperCase() + x.kind.slice(1)} color={stepColor[x.kind]} depth={x.depth}>
    {x.kind === 'wait' ? `up to ${(x.ms ?? 0) / 1000} s for ${patternWords(x.text ?? '')}${x.soft ? ', then carry on' : ''}` : x.kind === 'sleep' ? `${(x.ms ?? 0) / 1000} s` : x.kind === 'if' ? ifWords(x.text ?? '') : x.text}
  </Step>
);

function TagEditor({ t, setSrc, pattern, setPattern, piece, setPiece, remove }: { t: Token; setSrc: (s: string) => void; pattern: string | null; setPattern: (p: string) => void; piece: number; setPiece: (i: number) => void; remove: () => void }) {
  const title = (s: string) => <strong style={{ fontWeight: 600, fontSize: 15 }}>{s}</strong>;
  const [validate, setValidate] = useState(!!pattern);
  if (t.kind === 'wait') {
    const w = readWait(t.src);
    const times = [5, 10, 30, 60, 90, 300];
    return (
      <PatternEditor value={w.pattern} onChange={setPattern} selected={piece} onSelect={setPiece} head={<>
        {title('Wait for')}
        <Select label="Give up after" value={String(w.seconds)} options={[...new Set([...times, w.seconds])].sort((a, b) => a - b).map((n) => [String(n), `up to ${n} s`])} onChange={(v) => setSrc(writeWait({ ...w, seconds: +v }))} style={{ width: 108, height: 29 }} />
        <Select label="If nothing matches" value={w.soft ? 'y' : ''} options={[['y', 'then carry on'], ['', 'then stop the macro']]} onChange={(v) => setSrc(writeWait({ ...w, soft: !!v }))} style={{ width: 158, height: 29 }} />
      </>} />
    );
  }
  if (t.kind === 'if') {
    const i = readIf(t.src);
    return (
      <PatternEditor value={i.pattern} onChange={setPattern} selected={piece} onSelect={setPiece} head={<>
        {title('If')}
        <Select label="What to test" value={i.of} options={[['output', 'the output'], ['captured', 'a captured value'], ['answer', 'an answer']]} onChange={(of) => setSrc(writeIf({ ...i, of: of as 'output', name: of === 'output' ? '' : i.name || 'value' }))} style={{ width: 150, height: 29 }} />
        {i.of !== 'output' && <Text label="Name" mono value={i.name} onChange={(name) => name && setSrc(writeIf({ ...i, name }))} style={{ width: 100, height: 29 }} />}
        <span className="g">contains</span>
      </>} />
    );
  }
  const row = (children: ReactNode) => <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end' }}>{children}<span style={{ flex: 1 }} /><Btn onClick={remove}>Remove</Btn></div>;
  if (t.kind === 'ask') {
    const a = readAsk(t.src);
    const clean = (s: string) => s.replace(/[|{}]/g, '');
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 11 }}>
        {title('Ask before sending')}
        {row(<>
          <Field label="Question" style={{ width: 190 }}><Text value={a.label} onChange={(label) => label && setSrc(writeAsk({ ...a, label: clean(label) }))} /></Field>
          {!a.choices.length && !a.secret && <Field label="Filled in already" style={{ width: 150 }}><Text mono value={a.default} onChange={(d) => setSrc(writeAsk({ ...a, default: clean(d) }))} /></Field>}
          {a.choices.map((c, i) => <Field key={i} label={i ? `Choice ${i + 1}` : 'First choice'} style={{ width: 110 }}><Text mono value={c} onChange={(v) => setSrc(writeAsk({ ...a, choices: a.choices.map((x, k) => (k === i ? clean(v) : x)) }))} /></Field>)}
          {!a.secret && <Btn icon="plus" onClick={() => setSrc(writeAsk({ ...a, default: '', choices: a.choices.length ? [...a.choices, 'another'] : [a.default || 'first', 'second'] }))}>Choice</Btn>}
        </>)}
        <div style={{ display: 'flex', gap: 22 }}>
          <Switch on={a.secret} onChange={(secret) => setSrc(writeAsk({ ...a, secret, choices: secret ? [] : a.choices }))}>Hide what is typed</Switch>
          <Switch on={validate} onChange={(on) => (setValidate(on), on || setPattern(''))}>Only accept answers that match a pattern</Switch>
        </div>
        {validate && <PatternEditor names={false} value={a.pattern} onChange={setPattern} selected={piece} onSelect={setPiece} head={title('The whole answer has to be')} />}
      </div>
    );
  }
  if (t.kind === 'for') {
    const f = readFor(t.src);
    return row(<>
      <Field label="For each value of" style={{ width: 260 }}><Text mono value={f.list} onChange={(list) => list && setSrc(writeFor({ ...f, list }))} placeholder="1-8,12 or Gi1/0/1-4" /></Field>
      <Field label="Call it" style={{ width: 110 }}><Text mono value={f.name} onChange={(n) => /^[A-Za-z_]\w*$/.test(n) && setSrc(writeFor({ ...f, name: n }))} /></Field>
    </>);
  }
  if (t.kind === 'pause') {
    const ms = readPause(t.src);
    return row(<Field label={`Pause for ${ms / 1000} s`} style={{ width: 260 }}><Range label="Pause in tenths of a second" min={1} max={100} value={Math.round(ms / 100)} onChange={(v) => setSrc(writePause(v * 100))} /></Field>);
  }
  if (t.kind === 'captured') return row(<Field label="Captured value" style={{ width: 160 }}><Text mono value={t.src.slice(3, -2)} onChange={(n) => /^\w+$/.test(n) && setSrc(`{{$${n}}}`)} /></Field>);
  return row(<span className="g" style={{ lineHeight: '29px' }}>{t.kind === 'end' ? 'Closes the nearest If or For each.' : t.kind === 'else' ? 'What follows runs when the If above does not apply.' : 'Written as '}{!['end', 'else'].includes(t.kind) && <span className="m">{t.src}</span>}</span>);
}

function Hotkey({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <input
      className="f" readOnly value={value} placeholder="Press keys" aria-label="Hotkey, press the keys"
      onKeyDown={(e) => {
        if ((e.key === 'Tab' && !e.ctrlKey) || e.key === 'Escape') return;
        e.preventDefault();
        if (e.key === 'Backspace' || e.key === 'Delete') return onChange('');
        const c = chord(e.nativeEvent);
        if (c) onChange(c);
      }}
    />
  );
}
function Help({ onClose, onInsert }: { onClose: () => void; onInsert: (s: string) => void }) {
  const [all, setAll] = useState<HelpSection[]>([]);
  const [tab, setTab] = useState(0);
  const [find, setFind] = useState('');
  useEffect(() => void api.MacroHelp().then(setAll), []);
  const f = find.trim().toLowerCase();
  const entries = f ? all.flatMap((x) => x.entries ?? []).filter((e) => [e.syntax, e.text, e.example, e.result].join(' ').toLowerCase().includes(f)) : (all[tab]?.entries ?? []);
  return (
    <section className="tile" aria-label="How macros work" style={{ flex: 1 }}>
      <div className="hd" style={{ height: 42, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, flex: 1 }}>How macros work</strong>
        <IconBtn icon="x" label="Close help" onClick={onClose} />
      </div>
      <div style={{ padding: '10px 12px', borderBottom: '1px solid var(--line)', display: 'flex', flexDirection: 'column', gap: 9 }}>
        <Text label="Search help" placeholder="Search, for example: wait" value={find} onChange={setFind} />
        <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
          {all.map((x, i) => <Btn key={x.title} pri={!f && i === tab} style={{ height: 26, padding: '0 9px' }} onClick={() => (setTab(i), setFind(''))}>{x.title}</Btn>)}
        </div>
      </div>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '4px 13px' }}>
        {entries.map((e, i) => (
          <div key={i} style={{ padding: '10px 0', borderBottom: '1px solid var(--line)', display: 'flex', flexDirection: 'column', gap: 5 }}>
            <div style={{ display: 'flex', gap: 8, alignItems: 'flex-start' }}>
              <code className="m info" style={{ flex: 1, fontSize: 12.5, overflowWrap: 'anywhere' }}>{e.syntax}</code>
              {e.example && <Btn style={{ height: 24, padding: '0 8px' }} onClick={() => onInsert(e.example!)}>Insert</Btn>}
            </div>
            <span>{e.text}</span>
            {e.example && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 3, background: 'var(--field)', borderRadius: 'min(var(--r),6px)', padding: '7px 9px' }}>
                <code className="m" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>{e.example}</code>
                <span className="g" style={{ fontSize: 12.5 }}>{e.result}</span>
              </div>
            )}
          </div>
        ))}
        {!entries.length && <p className="g">Nothing found.</p>}
      </div>
    </section>
  );
}
