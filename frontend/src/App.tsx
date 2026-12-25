import { useEffect, useState } from 'react';
import { Bar, barFor, press } from './Buttons';
import { chord } from './chord';
import { broadcastHere, commands, keysOf, runKeys, stopRecording } from './commands';
import { Dialogs } from './Dialogs';
import { FilesPane } from './Files';
import { HighlightPane } from './Highlighting';
import * as L from './layout';
import { ServersPane } from './Servers';
import { Sidebar } from './Sidebar';
import { addSpace, closeSpace, focused, get, modeOf, saveSettings, set, setSpace, showSpace, spaceOf, termModeOf, useApp } from './state';
import { themes, themeStyle, type Mode } from './themes';
import { Tiles } from './Tiles';
import { TunnelsPane } from './Tunnels';
import { api } from './api';
import { Btn, Ic, IconBtn, Led, Moon, Seg, Sun } from './ui';

export function App() {
  const s = useApp((x) => x);
  useEffect(() => {
    window.addEventListener('keydown', keys, true);
    let last = 0; // the vault stays open while someone works here
    const active = () => {
      if (Math.abs(Date.now() - last) > 5000) (last = Date.now(), void api.Active().catch(() => {}));
    };
    const all = ['keydown', 'pointerdown', 'pointermove', 'wheel'];
    all.forEach((e) => window.addEventListener(e, active, { capture: true, passive: true }));
    return () => (window.removeEventListener('keydown', keys, true), all.forEach((e) => window.removeEventListener(e, active, { capture: true })));
  }, []);
  if (s.failed) return <p style={{ font: '15px system-ui', padding: 30 }}>GigaPuTTY could not start: {s.failed}</p>;
  if (!s.ready) return null;
  const mode = modeOf(s);
  const style = themeStyle(s.look.theme, s.look.custom, mode, termModeOf(s), s.rules.palette ?? []);
  const panel = (p: Partial<typeof s.panels>) => set({ panels: { ...s.panels, ...p } });
  const open = Object.values(s.tabs);
  const up = open.filter((t) => t.state === 'open').length;
  const logs = open.filter((t) => t.logging).length;
  const from = s.look.custom.find((c) => c.id === s.look.theme)?.from ?? s.look.theme;
  return (
    <div className={`app th-${from} ${mode}`} style={{ ...style, colorScheme: mode, height: '100%', padding: 'var(--gap)', display: 'flex', flexDirection: 'column', gap: 'var(--gap)', overflow: 'hidden', position: 'relative' } as React.CSSProperties}>
      <TopBar mode={mode} />
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        {s.panels.side && <Sidebar />}
        <main style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          <Tiles />
          {s.panels.bar && <Bar />}
        </main>
        {s.panels.pane === 'eye' && <HighlightPane />}
        {s.panels.pane === 'files' && <FilesPane />}
        {s.panels.pane === 'servers' && <ServersPane />}
        {s.panels.pane === 'tunnels' && <TunnelsPane />}
        <nav className="tile hide" aria-label="Tools" style={{ width: 40, flex: 'none', alignItems: 'center', padding: '6px 0', gap: 4 }}>
          {panes.map(([k, icon, label]) => <IconBtn key={k} icon={icon} size={31} label={label} on={s.panels.pane === k} onClick={() => panel({ pane: s.panels.pane === k ? null : k })} />)}
          <IconBtn icon="script" size={31} label="Scripts" onClick={() => set({ dialog: { kind: 'scripts' } })} />
          <IconBtn icon="link" size={31} label="Automation" onClick={() => set({ dialog: { kind: 'automation' } })} />
          <IconBtn icon="edit" size={31} label="Buttons and macros" onClick={() => set({ dialog: { kind: 'buttons', bar: barFor(get(), focused(get()))?.id ?? 'general' } })} />
          <span style={{ flex: 1 }} />
          <IconBtn icon="gear" size={31} label="Settings" onClick={() => set({ dialog: { kind: 'settings', page: 'terminal' } })} />
        </nav>
      </div>
      <footer className="bar" style={{ display: 'flex', alignItems: 'center', gap: 16, height: 29, flex: 'none', padding: '0 8px', borderRadius: 'var(--r)', fontSize: 12.5, whiteSpace: 'nowrap', overflow: 'hidden' }}>
        <button className={s.panels.side ? '' : 'g'} aria-pressed={s.panels.side} onClick={() => panel({ side: !s.panels.side })} style={foot}><Ic n="folder" s={13} />Sessions</button>
        <button className={s.panels.bar ? '' : 'g'} aria-pressed={s.panels.bar} onClick={() => panel({ bar: !s.panels.bar })} style={foot}><Ic n="script" s={13} />Buttons</button>
        <button className={s.panels.pane === 'eye' ? '' : 'g'} aria-pressed={s.panels.pane === 'eye'} onClick={() => panel({ pane: s.panels.pane === 'eye' ? null : 'eye' })} style={foot}><Ic n="eye" s={13} />Highlighting</button>
        <span style={{ width: 1, height: 14, background: 'var(--line)' }} />
        <span className="g" style={foot}>{up > 0 && <Led c="up" s={7} />}{up} connected</span>
        {s.broadcast.length > 0 && <button onClick={broadcastHere} style={{ ...foot, fontWeight: 600, background: 'var(--bcast)', color: '#111', padding: '1px 9px', borderRadius: 'min(var(--r),4px)' }}>Typing into {s.broadcast.length} sessions. Stop</button>}
        {open.filter((t) => t.recording).map((t) => <button key={t.id} onClick={() => void stopRecording(t)} style={{ ...foot, fontWeight: 600 }}><Led c="alert" s={7} />Recording {t.session.name}. Stop</button>)}
        {logs > 0 && <span className="g hide">Logging {logs}</span>}
        {s.jobs.map((j) => <span key={j.id} style={foot}><Led c="alert" s={7} />{j.name}{j.size ? ` ${Math.round(((j.done ?? 0) / j.size) * 100)} %` : ''}<button onClick={() => void api.StopJob(j.id)} className="g">Stop</button></span>)}
        <span style={{ flex: 1 }} />
        {['palette', 'find', 'broadcast', 'fill'].map((id) => commands.find((c) => c.id === id)!).map((c) => <button key={c.id} className="g hide" onClick={() => void c.run(focused(s)!, s)} disabled={!!c.when && !c.when(focused(s), s)}>{keysOf(c, s)} {c.name.toLowerCase()}</button>)}
      </footer>
      <div aria-live="polite" style={{ position: 'absolute', right: 60, bottom: 50, zIndex: 60, display: 'flex', flexDirection: 'column', gap: 8, maxWidth: 460 }}>
        {s.toasts.map((t) => (
          <button key={t.id} className="tile pop" onClick={() => set({ toasts: s.toasts.filter((x) => x !== t) })} style={{ flexDirection: 'row', gap: 10, alignItems: 'center', padding: '10px 13px', position: 'relative', boxShadow: '0 12px 40px rgba(0,0,0,.5),var(--edge)', overflowWrap: 'anywhere' }}>
            <Led c={t.bad ? 'bad' : 'acc'} />{t.text}
          </button>
        ))}
      </div>
      <Dialogs />
    </div>
  );
}
const panes = [['eye', 'eye', 'Highlighting'], ['files', 'files', 'Files'], ['tunnels', 'tunnel', 'Tunnels'], ['servers', 'server', 'Servers on this computer']] as const;
const foot = { display: 'flex', gap: 6, alignItems: 'center' } as const;

const drawings: [L.Arrangement | 'full', string, string][] = [
  ['main', 'One over the others', 'M1.5 1.5h14v11h-14zM1.5 8h14M8.5 8v4.5'], ['left', 'One beside the others', 'M1.5 1.5h14v11h-14zM9.5 1.5v11M9.5 7h6'],
  ['cols', 'Columns', 'M1.5 1.5h14v11h-14zM6.2 1.5v11M10.8 1.5v11'], ['grid', 'Grid', 'M1.5 1.5h14v11h-14zM8.5 1.5v11M1.5 7h14'], ['full', 'One tile', 'M1.5 1.5h14v11h-14z'],
];

function TopBar({ mode }: { mode: Mode }) {
  const s = useApp((x) => x);
  const [pop, setPop] = useState(false);
  const w = spaceOf(s);
  const name = s.look.custom.find((c) => c.id === s.look.theme)?.name ?? themes.find((t) => t[0] === s.look.theme)?.[1];
  const look = (p: Partial<typeof s.look>) => set({ look: { ...s.look, ...p } });
  return (
    <header className="bar" style={{ display: 'flex', alignItems: 'center', gap: 7, height: 47, flex: 'none', padding: '0 9px', borderRadius: 'var(--r)', position: 'relative', zIndex: 30 }}>
      {s.spaces.map((x, i) => {
        const on = x.id === s.space;
        const alert = !on && L.tabsOf(x.root).some((t) => s.alert[t]);
        return (
          <button key={x.id} aria-pressed={on} onClick={() => showSpace(x.id)} onAuxClick={(e) => e.button === 1 && !x.root && closeSpace(x.id)}
            onDoubleClick={() => set({ popup: { kind: 'text', title: 'Rename the workspace', label: 'Name', value: x.name, run: (v) => v && setSpace((y) => ({ ...y, name: v }), x.id) } })}
            onDragOver={(e) => s.drag && e.preventDefault()} onDrop={() => s.drag && sendTo(s.drag, x.id)}
            style={{ display: 'flex', alignItems: 'center', gap: 8, height: 30, padding: '0 13px 0 5px', borderRadius: 'min(var(--r),8px)', whiteSpace: 'nowrap', ...(on ? { background: 'var(--fill)', color: 'var(--on)', boxShadow: 'var(--sh)' } : { color: 'var(--sub)' }) }}>
            <span style={{ display: 'grid', placeItems: 'center', width: 21, height: 21, borderRadius: 'min(var(--r),5px)', background: on ? 'rgba(0,0,0,.24)' : 'var(--field)', fontWeight: 600 }}>{i + 1}</span>
            {x.name}
            {alert && <Led c="alert" s={7} />}
          </button>
        );
      })}
      <IconBtn icon="plus" size={28} label="New workspace" onClick={addSpace} />
      <span style={{ flex: 1 }} />
      <div className="seg hide" role="group" aria-label="Tiling layout">
        {drawings.map(([k, n, p]) => (
          <button key={k} aria-label={n} title={n} className={k === 'full' && w.full ? 'y' : ''} style={{ padding: '0 7px' }} onClick={() => setSpace((x) => (k === 'full' ? { ...x, full: !x.full } : { ...x, full: false, root: L.arrange(x.root, k, x.focus ? L.leafOf(x.root, x.focus)?.id : undefined) }))}>
            <svg aria-hidden="true" width="17" height="14" viewBox="0 0 17 14" fill="none" stroke="currentColor" strokeWidth="1.5"><path d={p} /></svg>
          </button>
        ))}
      </div>
      <button className="btn" aria-expanded={pop} aria-label="Window theme" onClick={() => setPop(!pop)} style={{ height: 31 }}>
        <span aria-hidden="true" style={{ display: 'flex' }}>{['bg', 'acc', 'ink'].map((v, i) => <span key={v} style={{ width: 13, height: 13, borderRadius: '50%', background: `var(--${v})`, border: '1px solid var(--line)', marginLeft: i ? -5 : 0 }} />)}</span>
        <span className="hide">{name}</span><Ic n="chev" s={11} />
      </button>
      <Seg label="Appearance" value={mode} onChange={(appearance) => saveSettings({ appearance })} options={[['light', <><Sun />Light</>], ['dark', <><Moon />Dark</>]]} />
      {pop && (
        <div className="popover pop" role="group" aria-label="Window theme">
          <strong style={{ fontWeight: 600, fontSize: 16 }}>Window theme</strong>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4,minmax(0,1fr))', gap: 10 }}>
            {[...themes.map((t) => [t[0], t[1]]), ...s.look.custom.map((c) => [c.id, c.name])].map(([id, n]) => {
              const v = themeStyle(id, s.look.custom, mode, termModeOf(s), []);
              return (
                <button key={id} aria-pressed={id === s.look.theme} onClick={() => look({ theme: id })} style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                  <span className="app" aria-hidden="true" style={{ ...v, display: 'flex', flexDirection: 'column', gap: 3, height: 70, width: '100%', padding: 5, borderRadius: 6, outline: `2px solid ${id === s.look.theme ? style('--acc') : 'transparent'}`, outlineOffset: 2 } as React.CSSProperties}>
                    <span className="bar" style={{ height: 11, borderRadius: 'min(var(--r),4px)', display: 'flex', alignItems: 'center', padding: '0 3px' }}><span style={{ width: 16, height: 6, borderRadius: 'min(var(--r),2px)', background: 'var(--fill)' }} /></span>
                    <span style={{ flex: 1, display: 'flex', gap: 4 }}>{[1.5, 1].map((f, i) => <span key={f} className={'tile' + (i ? '' : ' on')} style={{ flex: f, borderRadius: 'min(var(--r),4px)' }}><span style={{ height: 9, background: i ? 'var(--th)' : 'var(--thf)' }} /><span style={{ flex: 1, background: 'var(--term)' }} /></span>)}</span>
                  </span>
                  <span>{n}</span>
                </button>
              );
            })}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, borderTop: '1px solid var(--line)', paddingTop: 12 }}>
            <span style={{ flex: 1 }}>Terminal colours</span>
            <Seg label="Terminal colours" value={s.look.term} onChange={(term) => look({ term })} options={[['follow', 'Follow'], ['dark', 'Always dark'], ['light', 'Always light']]} />
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}><Btn icon="edit" onClick={() => (setPop(false), set({ dialog: { kind: 'appearance' } }))}>Change every colour</Btn><Btn pri onClick={() => setPop(false)}>Done</Btn></div>
        </div>
      )}
    </header>
  );
}
const style = (name: string) => getComputedStyle(document.querySelector('.app') ?? document.body).getPropertyValue(name);

function sendTo(tab: string, to: string) {
  const from = get().spaces.find((x) => L.leafOf(x.root, tab));
  if (!from || from.id === to) return set({ drag: null });
  set((s) => ({
    drag: null,
    spaces: s.spaces.map((x) => {
      if (x.id === from.id) {
        const root = L.remove(x.root, tab);
        return { ...x, root, focus: x.focus === tab ? (L.leaves(root)[0]?.active ?? null) : x.focus, full: false };
      }
      return x.id === to ? { ...x, root: L.add(x.root, tab, x.focus ? (L.leafOf(x.root, x.focus)?.id ?? null) : null, 'right'), focus: tab } : x;
    }),
  }));
}

/** Shortcuts. They are looked at before the terminal gets the key. */
function keys(e: KeyboardEvent) {
  const s = get();
  if (!s.ready || s.dialog || s.popup || s.asks.length) return;
  const b = barFor(s, focused(s))?.buttons?.find((x) => x.hotkey && x.hotkey === chord(e));
  const done = runKeys(e);
  if (!done && !b) return;
  e.preventDefault();
  e.stopPropagation();
  if (!done) void press(b!);
}
