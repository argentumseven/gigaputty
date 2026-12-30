import { Fragment, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { TabInfo } from './api';
import { securityTitle } from './security';
import { askCriticality, commands, gets, keysOf, newMenu, share, usable } from './commands';
import { colorOf } from './colors';
import { Files, filesOnly } from './Files';
import * as L from './layout';
import { Launcher } from './Launcher';
import { line, openMenu, type MenuItem } from './menu';
import { attempt, closeTab, focusTab, focused, get, openSession, parseAddress, saveSettings, sendTo, set, setSpace, spaceOf, toast, useApp, type Workspace } from './state';
import { Term, termOf } from './term';
import { api } from './api';
import { Btn, Criticality, Ic, IconBtn, Led, Off, Production } from './ui';

export const stateLed = (t?: TabInfo) => (t?.state === 'open' ? <Led c="up" /> : t?.state === 'connecting' ? <Led c="alert" /> : t?.error ? <Led c="bad" /> : <Off />);

export function Tiles() {
  const w = useApp(spaceOf);
  const carry = useApp((s) => s.carry);
  if (!w.root) return (
    <div className="tile" style={{ flex: 1, position: 'relative' }}>
      <Launcher active />
      {carry && <div style={{ position: 'absolute', inset: 0, zIndex: 3 }} onDragOver={(e) => e.preventDefault()} onDrop={(e) => (e.preventDefault(), open(carry))}><div className="zone" style={{ inset: 8 }}><span>Open {carry.length === 1 ? 'it' : `${carry.length} sessions`} here</span></div></div>}
    </div>
  );
  const one = w.full && w.focus ? L.leafOf(w.root, w.focus) : null;
  if (!one) return <div style={{ flex: 1, minHeight: 0, display: 'flex' }}><View n={w.root} w={w} path={[]} /></div>;
  return (
    <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
      {L.leaves(w.root).length > 1 && <Hidden w={w} one={one} />}
      <div style={{ flex: 1, minHeight: 0, display: 'flex' }}><Tile l={one} w={w} /></div>
    </div>
  );
}

/** Opens sessions that were dropped from the list. */
async function open(ids: string[], side?: L.Side) {
  set({ carry: null });
  for (const [i, id] of ids.entries()) await openSession(id, i ? (side === 'center' ? 'center' : undefined) : side);
}
const nameOf = (t: TabInfo | undefined, id: string) => (L.isEmpty(id) ? 'Empty tile' : t?.session.name || t?.session.host || 'Session');

/** While one tile fills the workspace, the others are listed here. */
function Hidden({ w, one }: { w: Workspace; one: L.Leaf }) {
  const tabs = useApp((s) => s.tabs);
  const alert = useApp((s) => s.alert);
  const keys = useApp((s) => keysOf(commands.find((c) => c.id === 'fill')!, s));
  const all = L.leaves(w.root);
  return (
    <div className="bar" role="tablist" aria-label="Tiles of this workspace" style={{ display: 'flex', alignItems: 'center', gap: 5, height: 36, flex: 'none', padding: '0 5px', borderRadius: 'var(--r)' }}>
      <div className="strip" style={{ gap: 5 }}>
        {all.map((l) => {
          const on = l === one;
          return (
            <button type="button" key={l.id} role="tab" aria-selected={on} className="chip" onClick={() => focusTab(l.active)} title={l.tabs.map((t) => nameOf(tabs[t], t)).join(', ')}>
              {l.tabs.some((t) => alert[t]) ? <Led c="alert" /> : L.isEmpty(l.active) ? <Off /> : stateLed(tabs[l.active])}
              <span>{nameOf(tabs[l.active], l.active)}{l.tabs.length > 1 ? ` and ${l.tabs.length - 1} more` : ''}</span>
            </button>
          );
        })}
      </div>
      <span style={{ flex: 1 }} />
      <Btn pri icon="all" onClick={() => setSpace((x) => ({ ...x, full: false }))} label={`Show all tiles  ${keys}`} style={{ height: 26 }}>Show all {all.length} tiles</Btn>
    </div>
  );
}

function View({ n, w, path }: { n: L.Node; w: Workspace; path: number[] }) {
  const box = useRef<HTMLDivElement>(null);
  if (n.kind === 'leaf') return <Tile l={n} w={w} />;
  const row = n.dir === 'row';
  const start = (i: number) => (e: React.PointerEvent) => {
    e.preventDefault();
    const size = row ? box.current!.clientWidth : box.current!.clientHeight;
    let last = row ? e.clientX : e.clientY;
    const el = e.currentTarget as HTMLElement;
    el.setPointerCapture(e.pointerId);
    el.onpointermove = (m) => {
      const now = row ? m.clientX : m.clientY;
      const d = (now - last) / size;
      last = now;
      setSpace((x) => ({ ...x, root: L.resize(x.root!, path, i, d) }));
    };
    el.onpointerup = () => (el.onpointermove = null);
  };
  return (
    <div ref={box} style={{ flex: 1, minWidth: 0, minHeight: 0, display: 'flex', flexDirection: row ? 'row' : 'column' }}>
      {n.children.map((c, i) => (
        <Fragment key={L.leaves(c)[0]?.id ?? i}>
          {i > 0 && <div role="separator" aria-orientation={row ? 'vertical' : 'horizontal'} onPointerDown={start(i - 1)} style={{ flex: '0 0 max(var(--gap),5px)', cursor: row ? 'col-resize' : 'row-resize', touchAction: 'none' }} />}
          <div style={{ flex: `${n.sizes[i]} 1 0`, minWidth: 0, minHeight: 0, display: 'flex' }}>
            <View n={c} w={w} path={[...path, i]} />
          </div>
        </Fragment>
      ))}
    </div>
  );
}

type Zone = L.Side | 'swap';
const sides: Record<Zone, React.CSSProperties> = { left: { inset: '8px 50% 8px 8px' }, right: { inset: '8px 8px 8px 50%' }, up: { inset: '8px 8px 50% 8px' }, down: { inset: '50% 8px 8px 8px' }, center: { inset: '4px 8px auto 8px', height: 38 }, swap: { inset: 8 } };
const sideText: Record<Zone, string> = { left: 'Put it on the left', right: 'Put it on the right', up: 'Put it above', down: 'Put it below', center: 'Add it as a tab', swap: 'Swap the two tiles' };

const carryText: Record<Zone, string> = { left: 'Open it on the left', right: 'Open it on the right', up: 'Open it above', down: 'Open it below', center: 'Open it as a tab', swap: 'Open it as a tab' };

/** Everything that can be done with a tile, for its menus. */
function tileMenu(at: HTMLElement | { clientX: number; clientY: number }, id: string) {
  focusTab(id);
  const s = get();
  const w = spaceOf(s);
  const t = s.tabs[id];
  const l = L.leafOf(w.root, id);
  const others = L.tabsOf(w.root).filter((x) => x !== id);
  const cmd = (c: string, name?: string): MenuItem => {
    const x = commands.find((y) => y.id === c)!;
    return { name: name ?? x.name, icon: x.icon, keys: keysOf(x, s), off: !usable(x, s), run: () => x.run(t!, s) };
  };
  openMenu(at, 'Tile', [
    t && (t.state === 'open' ? cmd('disconnect') : cmd('connect')),
    t && cmd('connection'), t && cmd('duplicate'), t && cmd('session-settings'), t && cmd('config').off === false && cmd('config'), t && cmd('log-start').off === false && cmd('log-start'), t && cmd('log-to').off === false && cmd('log-to'), t && cmd('log-stop').off === false && cmd('log-stop'),
    line, cmd('split-right'), cmd('split-below'), cmd('new-tab'),
    line, L.leaves(w.root).length > 1 && cmd('fill', w.full ? 'Show all tiles' : 'Fill the workspace'),
    l && l.tabs.length > 1 && { name: 'Move into a tile of its own', icon: 'split', run: () => setSpace((x) => ({ ...x, full: false, root: L.move(x.root!, id, l.id, 'right'), focus: id })) },
    ...s.spaces.filter((x) => x !== w).slice(0, 9).map((x): MenuItem => ({ name: `Move to ${x.name}`, icon: 'right', run: () => sendTo(id, x.id) })),
    others.length > 0 && { name: 'Move to a new workspace', icon: 'plus', run: () => sendTo(id, null) },
    line, cmd('close', t ? 'Close' : 'Close this tile'), others.length > 0 && cmd('close-others'),
  ]);
}

function Tile({ l, w }: { l: L.Leaf; w: Workspace }) {
  const tabs = useApp((s) => s.tabs);
  const alert = useApp((s) => s.alert);
  const drag = useApp((s) => s.drag);
  const carry = useApp((s) => s.carry);
  const find = useApp((s) => s.find);
  const cast = useApp((s) => s.broadcast);
  const s = useApp((x) => x);
  const [over, setOver] = useState<Zone | null>(null);
  const t = tabs[l.active];
  const empty = L.isEmpty(l.active);
  const on = l.tabs.includes(w.focus ?? '');
  const several = l.tabs.length > 1;
  const keys = (id: string) => keysOf(commands.find((c) => c.id === id)!, s);
  const where = (e: React.DragEvent): Zone => {
    const r = e.currentTarget.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width;
    const y = (e.clientY - r.top) / r.height;
    if (e.clientY - r.top < 34) return 'center';
    const middle = x > 0.3 && x < 0.7 && y > 0.3 && y < 0.7;
    if (middle && carry) return 'center';
    if (middle && !l.tabs.includes(drag!)) return 'swap';
    return edge(x, y);
  };
  const drop = (side: Zone) => {
    if (carry) return (focusTab(l.active), void open(carry, empty ? undefined : (side as L.Side)));
    if (!drag) return;
    set({ drag: null });
    const from = L.leafOf(w.root, drag);
    setSpace((x) => ({ ...x, full: false, focus: drag, root: side !== 'swap' ? L.move(x.root!, drag, l.id, side) : L.swap(x.root!, from!.id, l.id) }));
  };
  const handle = (id: string) => ({
    draggable: true,
    onDragStart: (e: React.DragEvent) => (e.dataTransfer.setData('text/plain', tabs[id]?.session.name ?? ''), (e.dataTransfer.effectAllowed = 'move'), setTimeout(() => set({ drag: id }))),
    onDragEnd: () => set({ drag: null }),
  });
  const fill = () => (focusTab(l.active), setSpace((x) => ({ ...x, full: !x.full })));
  const add = (e: { currentTarget: HTMLElement }) => (focusTab(l.active), openMenu(e.currentTarget, 'New', newMenu('tile')));
  return (
    <section
      className={'tile' + (on ? ' on' : '')} aria-label={nameOf(t, l.active)} style={{ flex: 1, position: 'relative' }}
      onMouseDownCapture={() => l.active !== get().spaces.find((x) => x.id === w.id)?.focus && focusTab(l.active)}
    >
      <div className={'hd tilehd' + (several ? ' many' : '')} onDoubleClick={(e) => (e.target as HTMLElement).closest('.icon') || L.leaves(w.root).length < 2 || fill()} onContextMenu={(e) => (e.preventDefault(), tileMenu(e, ((e.target as HTMLElement).closest('[data-tab]') as HTMLElement | null)?.dataset.tab ?? l.active))}>
        {t?.session.color && !several && <i className="flag" style={{ background: colorOf(t.session.color) }} />}
        {several ? (
          <div role="tablist" className="strip">
            {l.tabs.map((id) => (
              <span key={id} data-tab={id} className={'tab' + (id === l.active ? ' y' : '')} {...handle(id)} onAuxClick={(e) => e.button === 1 && closeTab(id)}>
                {tabs[id]?.session.color && <i className="flag" style={{ background: colorOf(tabs[id].session.color!) }} />}
                <button type="button" role="tab" aria-selected={id === l.active} onClick={() => focusTab(id)}>
                  {alert[id] ? <Led c="alert" /> : L.isEmpty(id) ? <Off /> : stateLed(tabs[id])}
                  <span>{nameOf(tabs[id], id)}</span>
                </button>
                <IconBtn icon="x" size={18} label={`Close ${nameOf(tabs[id], id)}`} onClick={() => closeTab(id)} />
              </span>
            ))}
          </div>
        ) : (
          <span {...handle(l.active)} className="grip" title={[nameOf(t, l.active), t && [t.session.username, t.session.host].filter(Boolean).join('@')].filter(Boolean).join('\n')}>
            {alert[l.active] ? <Led c="alert" /> : empty ? <Off /> : stateLed(t)}
            <strong style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis' }}>{nameOf(t, l.active)}</strong>
          </span>
        )}
        {t?.private && <strong title="No recent connections, workspace restore, new saved credentials, logging or history">Private</strong>}
        {t?.logging && <span title={t.logging}>Logging</span>}
        {t?.recording && <strong className="bad">Recording</strong>}
        {t?.productionCheck ? <span className="prod" title={t.productionCheck}>PROD CHECK</span> : t?.session.production && <Production />}
        {!!t?.session.criticality && <Criticality full n={t.session.criticality} onClick={() => askCriticality([t.session], t.session.name)} />}
        {t?.pending && <button type="button" className="todo" title={`Next connection: ${t.pending.name} · ${t.pending.host || t.pending.serial.device || t.pending.protocol}. Review settings`} onClick={() => set({dialog:{kind:'session',session:t.pending!}})}>Reconnect to apply</button>}
        {t?.deleted && <span className="bad">Removed</span>}
        {t ? <button type="button" className="address g" aria-label={'Connection details for ' + nameOf(t, t.id)}
          onClick={() => set({ dialog: { kind: 'connection', tab: t.id } })}
          title={[t.info.protocol || t.session.protocol, t.endpoint, t.info.peer || t.info.remote, t.productionCheck || (t.session.production ? 'Production' : 'Not marked production')].filter(Boolean).join(' · ')}>
          {t.info.protocol || t.session.protocol} {[t.session.username, t.endpoint].filter(Boolean).join('@')}{t.info.peer && t.info.peer !== t.endpoint ? ` · ${t.info.peer}` : ''}
        </button> : <span className="address" />}
        {t && cast.length > 0 && gets(t) && (
          <button type="button" aria-pressed={cast.includes(t.id)} onClick={() => share(t)} title="Keys typed into one of these tiles go to all of them" style={{ fontSize: 12, fontWeight: 600, padding: '1px 8px', borderRadius: 'min(var(--r),4px)', flex: 'none', ...(cast.includes(t.id) ? { background: 'var(--bcast)', color: '#111' } : { border: '1px solid currentColor', opacity: 0.8 }) }}>{cast.includes(t.id) ? 'Shares keys' : 'Left out'}</button>
        )}
        {t && t.info.protocol && t.state === 'open' && <Security t={t} />}
        <span className="tools">
          <IconBtn icon="plus" size={22} label="Open something here" onClick={add} />
          {(L.leaves(w.root).length > 1 || w.full) && <IconBtn icon={w.full ? 'all' : 'fill'} size={22} label={w.full ? 'Show all tiles' : 'Fill the workspace'} keys={keys('fill')} onClick={fill} />}
          <IconBtn icon="x" size={22} label={several ? 'Close this tab' : empty ? 'Close this tile' : `Close ${t?.session.name}`} keys={keys('close')} onClick={() => closeTab(l.active)} />
        </span>
      </div>
      {empty ? <Launcher key={l.active} tab={l.active} active={l.active === w.focus} /> : <div className="scr" style={{ flex: 1, minHeight: 0, position: 'relative', padding: '7px 4px 5px 9px', display: 'flex' }}>
        {t && <TerminalBox key={l.active} tab={l.active} focus={l.active === w.focus} />}
        {t && find === t.id && <Find key={t.id} tab={t.id} />}
        {t && filesOnly(t) && t.state === 'open' && <div style={{ position: 'absolute', inset: 0, zIndex: 1, display: 'flex', background: 'var(--side)', backgroundColor: 'var(--bg)' }}><Files key={t.id} tab={t} /></div>}
        {t && t.state !== 'open' && t.state !== 'new' && <Status t={t} />}
      </div>}
      {(carry || (drag && L.leafOf(w.root, drag) && !(l.tabs.length === 1 && l.tabs[0] === drag))) && (
        <div
          onDragOver={(e) => (e.preventDefault(), setOver(where(e)))} onDragLeave={() => setOver(null)} onDrop={(e) => (e.preventDefault(), setOver(null), drop(where(e)))}
          style={{ position: 'absolute', inset: 0, zIndex: 3 }}
        >
          {over && <div className="zone" style={sides[carry && empty ? 'swap' : over]}><span>{carry ? (empty ? 'Open it here' : carryText[over]) : sideText[over]}</span></div>}
        </div>
      )}
    </section>
  );
}
function edge(x: number, y: number): L.Side {
  const d: [L.Side, number][] = [['left', x], ['right', 1 - x], ['up', y], ['down', 1 - y]];
  return d.sort((a, b) => a[1] - b[1])[0][0];
}

/** Searches the output, the newest match first. */
function Find({ tab }: { tab: string }) {
  const [q, setQ] = useState('');
  const [regex, setRegex] = useState(false);
  const [exact, setExact] = useState(false);
  const [hits, setHits] = useState<{ resultIndex: number; resultCount: number } | null>(null);
  const css = (n: string) => getComputedStyle(document.querySelector('.app')!).getPropertyValue(n).trim();
  let bad = false;
  try {
    if (regex) new RegExp(q);
  } catch {
    bad = true;
  }
  const go = (back: boolean, incremental = false) => {
    const s = termOf(tab)?.search;
    if (!s || !q || bad) return s?.clearDecorations(), setHits(null);
    const o = { regex, caseSensitive: exact, incremental, decorations: { matchBackground: css('--find'), activeMatchBackground: css('--acc'), matchOverviewRuler: css('--alert'), activeMatchColorOverviewRuler: css('--acc') } };
    if (back) s.findPrevious(q, o);
    else s.findNext(q, o);
  };
  useEffect(() => {
    const d = termOf(tab)?.search.onDidChangeResults(setHits);
    return () => (d?.dispose(), termOf(tab)?.search.clearDecorations());
  }, [tab]);
  useEffect(() => {
    termOf(tab)?.search.clearDecorations(); // it does not notice changed options by itself
    go(true, true);
  }, [q, regex, exact]);
  const close = () => (set({ find: null }), termOf(tab)?.term.focus());
  const flag = (on: boolean, text: string, label: string, f: () => void) => <button type="button" className={'btn m' + (on ? ' pri' : '')} aria-pressed={on} aria-label={label} title={label} onClick={f} style={{ height: 26, padding: '0 7px', fontSize: 12 }}>{text}</button>;
  return (
    <div role="search" className="tile pop" onKeyDown={(e) => (e.stopPropagation(), e.key === 'Escape' && close())} style={{ position: 'absolute', right: 14, top: 8, zIndex: 2, flexDirection: 'row', alignItems: 'center', gap: 6, padding: 6 }}>
      <input autoFocus className="f" aria-label="Find in the output" aria-invalid={bad} value={q} spellCheck={false} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), go(!e.shiftKey))} style={{ width: 210, height: 26 }} />
      {flag(exact, 'Aa', 'Match upper and lower case', () => setExact(!exact))}
      {flag(regex, '.*', 'Regular expression', () => setRegex(!regex))}
      <span className={bad ? 'warn' : 'g'} role="status" style={{ minWidth: 58, textAlign: 'center' }}>{bad ? 'Not valid' : !q ? '' : hits?.resultCount ? (hits.resultIndex < 0 ? `${hits.resultCount}+` : `${hits.resultIndex + 1} of ${hits.resultCount}`) : 'No match'}</span>
      <IconBtn icon="up" size={24} label="Earlier match" onClick={() => go(true)} />
      <IconBtn icon="down" size={24} label="Later match" onClick={() => go(false)} />
      <IconBtn icon="x" size={24} label="Close the search" onClick={close} />
    </div>
  );
}

function Security({ t }: { t: TabInfo }) {
  const i = t.info;
  const text = securityTitle(i);
  if (!text) return null;
  const tip = [text, i.kex, 'Open connection details'].filter(Boolean).join('\n');
  return (
    <button type="button" className="secure" title={tip} aria-label={text + ', open connection details'}
      onClick={() => set({ dialog: { kind: 'connection', tab: t.id } })}
      style={{ display: 'flex', gap: 6, alignItems: 'center', fontSize: 12.5, flex: 'none' }}>
      <Ic n={i.encrypted ? 'lock' : 'unlock'} s={12} />
      <span>{text}</span>
    </button>
  );
}

function Status({ t }: { t: TabInfo }) {
  const busy = t.state === 'connecting';
  if (t.hint) return (
    <div style={{ position: 'absolute', inset: 0, zIndex: 2, display: 'grid', placeItems: 'center', padding: 12 }}>
      <div className="tile pop" role="status" style={{ position: 'relative', alignItems: 'center', gap: 14, padding: '22px 30px', maxWidth: '100%', textAlign: 'center' }}>
        <span className="todo"><Ic n="key" s={24} /></span>
        <strong style={{ fontSize: 15 }}>{t.status}</strong>
        <Btn onClick={() => void api.Disconnect(t.id)}>Stop</Btn>
      </div>
    </div>
  );
  return (
    <div className="tile pop" role="status" style={{ position: 'absolute', right: 12, bottom: 12, zIndex: 2, maxWidth: 'min(460px,90%)', padding: '10px 12px', gap: 9 }}>
      <span className={t.error ? 'bad' : ''} style={{ overflowWrap: 'anywhere' }}>{t.error || t.status || (busy ? 'Connecting…' : t.ended ? 'The session has ended' : 'Not connected')}</span>
      <div style={{ display: 'flex', gap: 7, justifyContent: 'flex-end' }}>
        {busy ? <Btn onClick={() => void api.Disconnect(t.id)}>Stop</Btn> : <>
          <Btn onClick={() => set({ dialog: { kind: 'session', session: t.pending ?? t.session } })}>Settings</Btn>
          <Btn onClick={() => closeTab(t.id)}>Close</Btn>
          <Btn pri icon="again" label="Enter connects again as well" onClick={() => termOf(t.id)?.start()}>Connect</Btn>
        </>}
      </div>
    </div>
  );
}

function terminalMenu(e: React.MouseEvent, tab: string, t: Term) {
  const s = get();
  const info = s.tabs[tab];
  const picked = t.term.getSelection().trim();
  const address = picked.length < 80 && /[.:]/.test(picked) ? parseAddress(picked) : null;
  const cmd = (id: string, name?: string): MenuItem => {
    const c = commands.find((x) => x.id === id)!;
    return { name: name ?? c.name, icon: c.icon, keys: keysOf(c, s), off: !usable(c, s), run: () => c.run(info, s) };
  };
  const mode = s.cfg.settings.rightClick;
  const pastes = mode === 'paste' || mode === 'paste-only';
  openMenu(e, 'Terminal', [
    { ...cmd('copy'), off: !picked }, cmd('paste'), { name: 'Paste with preview…', run: () => t.paste(undefined, { preview: true }) }, cmd('select-all'), cmd('copy-all'),
    line, cmd('keep', picked ? 'Keep the selection to compare' : undefined), cmd('compare'), { ...cmd('quiet'), on: s.quiet.includes(tab) || undefined },
    line, cmd('find'), address && { name: `Connect to ${picked}`, icon: 'plus', run: () => openSession({ ...address, username: address.username || info.session.username }) }, cmd('clear'), cmd('reset'),
    line, cmd('history'), cmd('config'), info.logging ? cmd('log-stop') : cmd('log-start'), !info.logging && cmd('log-to'), cmd('break'), info.state === 'open' ? cmd('disconnect') : cmd('connect'), cmd('session-settings'),
    line, cmd('split-right'), cmd('split-below'),
    line, { name: mode === 'paste' ? 'Copy or paste on right-click' : 'Paste on right-click', note: pastes ? 'Ctrl for menu' : '', on: pastes, run: () => (saveSettings({ rightClick: pastes ? 'menu' : 'paste-only' }), pastes || toast('Right-click pastes. Ctrl + right-click opens the menu.')) },
    { name: 'Mouse and paste settings…', run: () => set({ dialog: { kind: 'settings', page: 'mouse' } }) },
  ]);
}

function TerminalBox({ tab, focus }: { tab: string; focus: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const t = termOf(tab) ?? new Term(tab);
    t.attach(box.current!);
    const o = new ResizeObserver(() => requestAnimationFrame(() => t.fit()));
    o.observe(box.current!);
    return () => (o.disconnect(), t.detach());
  }, [tab]);
  useEffect(() => {
    if (focus && !document.querySelector('[role=dialog]')) termOf(tab)?.term.focus();
  }, [tab, focus]);
  return (
    <div
      ref={box} style={{ flex: 1, minWidth: 0, position: 'relative' }}
      onContextMenu={(e) => {
        e.preventDefault();
        const t = termOf(tab);
        if (!t) return;
        const mode = get().cfg.settings.rightClick;
        // Programs that use the mouse get the click, unless Shift or Ctrl is held.
        if (t.term.modes.mouseTrackingMode !== 'none' && !e.shiftKey && !e.ctrlKey) return;
        if ((mode === 'paste' || mode === 'paste-only') === e.ctrlKey) return terminalMenu(e, tab, t);
        if (mode !== 'paste-only' && t.term.hasSelection()) (t.copy(), t.term.clearSelection());
        else void t.paste();
      }}
      onAuxClick={(e) => {
        if (e.button !== 1) return;
        e.preventDefault();
        const t = termOf(tab);
        if (!t || (t.term.modes.mouseTrackingMode !== 'none' && !e.shiftKey && !e.ctrlKey)) return;
        const mode = get().cfg.settings.middleClick;
        if (mode === 'menu') terminalMenu(e, tab, t);
        else if (mode === 'paste') void t.paste();
      }}
      onPasteCapture={(e) => (e.preventDefault(), e.stopPropagation(), void termOf(tab)?.paste(e.clipboardData.getData('text/plain')))}
    />
  );
}
export { attempt, focused };
