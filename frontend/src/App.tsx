import { useEffect } from 'react';
import { Bar, barFor, press } from './Buttons';
import { chord } from './chord';
import { broadcastHere, commands, keysFor, keysOf, runKeys, stopRecording, pane } from './commands';
import { Deliveries } from './Send';
import { Dialogs } from './Dialogs';
import { FilesPane } from './Files';
import { HighlightPane } from './Highlighting';
import { HistoryPane } from './History';
import { windowFont } from './fonts';
import { watchKeyboard } from './keyboard';
import { MenuHost } from './menu';
import { ServersPane } from './Servers';
import { Sidebar } from './Sidebar';
import { focused, get, isOff, showTool, modeOf, set, termModeOf, useApp, type AppState } from './state';
import { themeStyle } from './themes';
import { Tiles } from './Tiles';
import { TopBar } from './TopBar';
import { TunnelsPane } from './Tunnels';
import { api } from './api';
import { Ic, IconBtn, Led } from './ui';

export function App() {
  const s = useApp((x) => x);
  useEffect(watchKeyboard, []);
  useEffect(() => {
    window.addEventListener('keydown', keys, true);
    const own = (e: MouseEvent) => !(e.target as HTMLElement).closest?.('input,textarea,[contenteditable]') && e.preventDefault();
    window.addEventListener('contextmenu', own);
    let last = 0; // the vault stays open while someone works here
    const active = () => {
      if (Math.abs(Date.now() - last) > 5000) (last = Date.now(), void api.Active().catch(() => {}));
    };
    const all = ['keydown', 'pointerdown', 'pointermove', 'wheel'];
    all.forEach((e) => window.addEventListener(e, active, { capture: true, passive: true }));
    return () => (window.removeEventListener('contextmenu', own), window.removeEventListener('keydown', keys, true), all.forEach((e) => window.removeEventListener(e, active, { capture: true })));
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
    <div className={`app th-${from} ${mode}`} style={{ ...style, '--ui': windowFont(s.look.font), colorScheme: mode, height: '100%', padding: 'var(--gap)', display: 'flex', flexDirection: 'column', gap: 'var(--gap)', overflow: 'hidden', position: 'relative' } as React.CSSProperties}>
      <TopBar mode={mode} />
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        {s.panels.side ? <Sidebar /> : <button type="button" className="tile reveal" aria-label="Show the session list" title="Show the session list" onClick={() => panel({ side: true })} style={{ width: 16 }}><Ic n="chevr" s={11} /></button>}
        <main style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', position: 'relative' }}>
            <Tiles />
            <Toasts />
          </div>
          {s.panels.bar ? <Bar /> : <button type="button" className="tile reveal" onClick={() => panel({ bar: true })} style={{ height: 21 }}><Ic n="chevu" s={11} />Show the button bar</button>}
        </main>
        {s.panels.pane === 'eye' && <HighlightPane />}
        {s.panels.pane === 'history' && <HistoryPane />}
        {s.panels.pane === 'files' && <FilesPane />}
        {s.panels.pane === 'servers' && showTool('servers', s) && <ServersPane />}
        {s.panels.pane === 'tunnels' && <TunnelsPane />}
        <nav className="tile hide" aria-label="Tools" style={{ width: 40, flex: 'none', alignItems: 'center', padding: '6px 0', gap: 4 }}>
          {panes.filter(([k]) => showTool(k, s)).map(([k, icon, label]) => <IconBtn key={k} icon={icon} size={31} label={label} on={s.panels.pane === k} keys={paneKeys(k, s)} onClick={pane(k)} />)}
          {!isOff('scripts', s) && <IconBtn icon="script" size={31} label="Scripts" onClick={() => set({ dialog: { kind: 'scripts' } })} />}
          {showTool('automation', s) && <IconBtn icon="link" size={31} label="Automation" onClick={() => set({ dialog: { kind: 'automation' } })} />}
          <IconBtn icon="edit" size={31} label="Buttons and macros" onClick={() => set({ dialog: { kind: 'buttons', bar: barFor(get(), focused(get()))?.id ?? 'general' } })} />
          <span style={{ flex: 1 }} />
          <IconBtn icon="gear" size={31} label="Settings" onClick={() => set({ dialog: { kind: 'settings', page: 'terminal' } })} />
        </nav>
      </div>
      <Deliveries />
      <footer className="bar" style={{ display: 'flex', alignItems: 'center', gap: 16, height: 29, flex: 'none', padding: '0 8px', borderRadius: 'var(--r)', fontSize: 12.5, whiteSpace: 'nowrap', overflow: 'hidden' }}>
        <button type="button" className={s.panels.side ? '' : 'g'} aria-pressed={s.panels.side} title={`${s.panels.side ? 'Hide' : 'Show'} the session list`} onClick={() => panel({ side: !s.panels.side })} style={foot}><Ic n="folder" s={13} />Sessions</button>
        <button type="button" className={s.panels.bar ? '' : 'g'} aria-pressed={s.panels.bar} title={`${s.panels.bar ? 'Hide' : 'Show'} the button bar`} onClick={() => panel({ bar: !s.panels.bar })} style={foot}><Ic n="script" s={13} />Buttons</button>
        <button type="button" className={s.panels.pane === 'eye' ? '' : 'g'} aria-pressed={s.panels.pane === 'eye'} onClick={() => panel({ pane: s.panels.pane === 'eye' ? null : 'eye' })} style={foot}><Ic n="eye" s={13} />Highlighting</button>
        <span style={{ width: 1, height: 14, background: 'var(--line)' }} />
        <span className="g" style={foot}>{up > 0 && <Led c="up" s={7} />}{up} connected</span>
        {s.broadcast.length > 0 && <button type="button" onClick={broadcastHere} style={{ ...foot, fontWeight: 600, background: 'var(--bcast)', color: '#111', padding: '1px 9px', borderRadius: 'min(var(--r),4px)' }}>Typing into {s.broadcast.length} sessions. Stop</button>}
        {open.filter((t) => t.recording).map((t) => <button type="button" key={t.id} onClick={() => void stopRecording(t)} style={{ ...foot, fontWeight: 600 }}><Led c="alert" s={7} />Recording {t.session.name}. Stop</button>)}
        {logs > 0 && <span className="g hide">Logging {logs}</span>}
        {s.jobs.filter((j) => !s.deliveries.some((d) => d.key === j.operation)).map((j) => <span key={j.id} style={foot}><Led c="alert" s={7} />{j.kind === 'paste' && j.size ? `Pasting into ${s.tabs[j.tab]?.session.name ?? ''}, line ${(j.done ?? 0) + 1} of ${j.size}${j.file?.startsWith('waiting') ? `, ${j.file}` : ''}` : <>{j.name}{j.size ? ` ${Math.round(((j.done ?? 0) / j.size) * 100)} %` : ''}</>}<button type="button" onClick={() => void api.StopJob(j.id)} className="g">Stop</button></span>)}
        <span className="hints">{['open', 'palette', 'find', 'broadcast', 'fill'].map((id) => commands.find((c) => c.id === id)!).map((c) => <button type="button" key={c.id} className="g hide" onClick={() => void c.run(focused(s)!, s)} disabled={!!c.when && !c.when(focused(s), s)}>{keysOf(c, s)} {c.name.toLowerCase()}</button>)}</span>
      </footer>
      <Dialogs />
      <MenuHost />
    </div>
  );
}
/** Messages. They lie over the lower corner of the terminals, never over buttons. */
function Toasts() {
  const list = useApp((s) => s.toasts);
  return (
    <div aria-live="polite" className="toasts">
      {list.map((t) => (
        <button type="button" key={t.id} className="tile pop" onClick={() => set((s) => ({ toasts: s.toasts.filter((x) => x !== t) }))} style={{ flexDirection: 'row', gap: 10, alignItems: 'center', padding: '10px 13px', position: 'relative', textAlign: 'left', boxShadow: '0 12px 40px rgba(0,0,0,.5),var(--edge)', overflowWrap: 'anywhere' }}>
          <Led c={t.bad ? 'bad' : 'acc'} />{t.text}
        </button>
      ))}
    </div>
  );
}
const panes = [['eye', 'eye', 'Highlighting'], ['history', 'history', 'Command history'], ['files', 'files', 'Files'], ['tunnels', 'tunnel', 'SSH tunneling'], ['servers', 'server', 'Servers on this computer']] as const;
const paneKeys = (k: string, s: AppState) => keysFor(k === 'eye' ? 'highlighting' : k, s);
const foot = { display: 'flex', gap: 6, alignItems: 'center' } as const;

/** Shortcuts. They are looked at before the terminal gets the key. */
function keys(e: KeyboardEvent) {
  const s = get();
  if (!s.ready || s.dialog || s.popup || s.menu || s.asks.length) return;
  const b = barFor(s, focused(s))?.buttons?.find((x) => x.hotkey && x.hotkey === chord(e));
  const done = runKeys(e);
  if (!done && !b) return;
  e.preventDefault();
  e.stopPropagation();
  if (!done) void press(b!);
}
