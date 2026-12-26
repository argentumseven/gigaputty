import { stateLed } from './Tiles';
import { useEffect, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { api, type Session, type TabInfo } from './api';
import { colorOf } from './colors';
import { askColor } from './ColorPick';
import { addressOf, askCriticality, calledBy, newSession, recents } from './commands';
import { copy } from './bridge';
import { level, matches } from './filter';
import * as L from './layout';
import { line, openMenu, type MenuItem } from './menu';
import { addSpace, attempt, closeTab, focusTab, get, openSession, parseAddress, set, spaceOf, toast, useApp, type AppState } from './state';
import { termOf } from './term';
import { Btn, Criticality, Ic, IconBtn } from './ui';

interface Folder { name: string; path: string; folders: Folder[]; sessions: Session[] }
export function treeOf(paths: string[], sessions: Session[]): Folder {
  const root: Folder = { name: '', path: '', folders: [], sessions: [] };
  const folders = new Map<string, Folder>();
  const at = (path: string): Folder => {
    let f = root;
    for (const name of path.split('/').filter(Boolean)) {
      const key = f.path ? f.path + '/' + name : name;
      let n = folders.get(key);
      if (!n) {
        n = { name, path: key, folders: [], sessions: [] };
        folders.set(key, n);
        f.folders.push(n);
      }
      f = n;
    }
    return f;
  };
  paths.forEach(at);
  sessions.forEach((s) => at(s.folder ?? '').sessions.push(s));
  const collator = new Intl.Collator(undefined, { numeric: true });
  const sort = (f: Folder) => {
    f.folders.sort((a, b) => collator.compare(a.name, b.name)).forEach(sort);
    f.sessions.sort((a, b) => collator.compare(a.name, b.name));
  };
  sort(root);
  return root;
}

export const inside = (f: Folder): Session[] => [...f.sessions, ...f.folders.flatMap(inside)];
type Row = { key: string; d: number; f: Folder; x?: undefined } | { key: string; d: number; x: Session; f?: undefined };

/** Opens several sessions. Many at once are worth a question. */
export function openAll(list: Session[], fresh = false) {
  const go = async () => {
    if (fresh) addSpace();
    const w = spaceOf(get());
    const alone = !L.withoutEmpty(w.root);
    const tabs: string[] = [];
    for (const x of list) {
      const t = await openSession(x.id);
      if (t) tabs.push(t.id);
    }
    // With nothing else there, they all get the same room.
    if (alone && tabs.length > 2) set((s) => ({ spaces: s.spaces.map((x) => (x.id === w.id && L.tabsOf(x.root).every((t) => tabs.includes(t)) && L.tabsOf(x.root).length === tabs.length ? { ...x, root: L.spread(tabs), focus: tabs[0], full: false } : x)) }));
  };
  if (list.length <= 6) return void go();
  set({ popup: { kind: 'confirm', title: `Open ${list.length} sessions?`, text: 'Each of them connects at once.', ok: `Open all ${list.length}`, run: () => void go() } });
}
const askText = (title: string, label: string, value: string, run: (v: string) => void) => set({ popup: { kind: 'text', title, label, value, run } });
const clean = (path: string) => path.split('/').map((x) => x.trim()).filter(Boolean).join('/');

function askDelete(list: Session[]) {
  const own = list.filter((x) => !x.source);
  if (!own.length) return toast('These come from a connection. Change them there.');
  const names = own.length > 8 ? `${own.slice(0, 8).map((x) => x.name).join(', ')} and ${own.length - 8} more` : own.map((x) => x.name).join(', ');
  set({ popup: { kind: 'confirm', title: own.length === 1 ? `Delete ${own[0].name}?` : `Delete ${own.length} sessions?`, text: `${own.length === 1 ? '' : names + '. '}Saved passwords are removed too. What is connected stays connected.`, ok: 'Delete', danger: true, run: () => void attempt(api.DeleteSessions(own.map((x) => x.id))) } });
}
const newFolder = (under = '') => askText('New folder', 'Name, with / for one inside another', under && `${under}/`, (v) => clean(v) && attempt(api.AddFolder(clean(v))));

/** The same connection for a shell. Names from an import could hold anything, so whatever is unusual gets quotes. */
export const sshCommand = (x: Pick<Session, 'host' | 'port' | 'username'>) => {
  const to = `${x.username ? `${x.username}@` : ''}${x.host}`;
  return `ssh ${x.port && x.port !== 22 ? `-p ${x.port} ` : ''}${/^[\w.@%+-]+$/.test(to) && !to.startsWith('-') ? to : `-- '${to.replace(/'/g, `'\\''`)}'`}`;
};

export function sessionMenu(at: HTMLElement | { clientX: number; clientY: number }, list: Session[]) {
  const s = get();
  const [x] = list;
  const one = list.length === 1;
  const ids = list.map((y) => y.id);
  const tabs = Object.values(s.tabs).filter((t) => ids.includes(t.session.id));
  const fixed = list.every((y) => y.source);
  openMenu(at, one ? x.name : `${list.length} sessions`, [
    { name: one ? 'Open' : `Open ${list.length} sessions`, icon: 'chevr', keys: 'Enter', run: () => openAll(list) },
    one && { name: 'Open beside', icon: 'right2', run: () => openSession(x.id, 'right') },
    one && { name: 'Open as a tab of the focused tile', icon: 'plus', run: () => openSession(x.id, 'center') },
    { name: 'Open in a new workspace', icon: 'split', run: () => openAll(list, true) },
    tabs.length > 0 && one && { name: 'Go to it', icon: 'right', run: () => focusTab(tabs[0].id) },
    ...tabItems(tabs),
    line,
    one && { name: 'Settings…', icon: 'gear', run: () => set({ dialog: { kind: 'session', session: x } }) },
    one && { name: 'Copy as a new session…', icon: 'copy', run: () => set({ dialog: { kind: 'session', session: { ...x, id: '', source: undefined, name: `${x.name} copy` } } }) },
    { name: 'Color…', mark: <i className="mark" style={{ background: x.color ? colorOf(x.color) : 'var(--line)' }} />, run: () => askColor(one ? `Color of ${x.name}` : `Color of ${list.length} sessions`, x.color ?? '', (color) => void attempt(api.EditSessions(ids, { color }))) },
    { name: 'Criticality…', icon: 'gauge', run: () => askCriticality(list, one ? x.name : `${list.length} sessions`) },
    { name: 'Login…', icon: 'key', run: () => loginMenu(at, list) },
    !fixed && { name: 'Move to a folder…', icon: 'folder', run: () => askText('Move to a folder', 'Folder, empty for none', x.folder ?? '', (v) => attempt(api.EditSessions(ids, { folder: clean(v) }))) },
    line,
    one && x.host && { name: 'Copy the address', run: () => copy(x.host!) },
    one && x.host && { name: 'Copy as an SSH command', off: !['ssh', 'sftp'].includes(x.protocol), run: () => copy(sshCommand(x)) },
    line,
    !fixed && { name: 'Delete…', icon: 'trash', keys: 'Delete', danger: true, run: () => askDelete(list) },
  ]);
}

/** What can be done with the open tabs of an entry. Disconnecting keeps the tab and its output. */
function tabItems(tabs: TabInfo[]): (MenuItem | false)[] {
  const up = tabs.filter((t) => t.state !== 'closed' && t.state !== 'new');
  const down = tabs.filter((t) => !up.includes(t));
  return [
    up.length > 0 && { name: up.length > 1 ? `Disconnect ${up.length}` : up[0].state === 'open' ? 'Disconnect' : 'Stop connecting', icon: 'x', run: () => up.forEach((t) => void attempt(api.Disconnect(t.id))) },
    down.length > 0 && { name: down.length > 1 ? `Reconnect ${down.length}` : 'Reconnect', icon: 'again', run: () => down.forEach((t) => termOf(t.id)?.start()) },
    tabs.length > 0 && { name: tabs.length > 1 ? `Close its ${tabs.length} tabs` : 'Close its tab', run: () => (tabs.length > 1 ? tabs.forEach((t) => closeTab(t.id, true)) : closeTab(tabs[0].id)) },
  ];
}

/** Shows the tab of an entry, if it has one. */
function look(tabs: TabInfo[]) {
  const t = tabs.find((x) => x.state === 'open') ?? tabs.at(-1);
  if (t) (focusTab(t.id), termOf(t.id)?.term.focus());
}
/** Goes to the tab of an entry that is connected, or else connects its latest one again. */
function goOn(tabs: TabInfo[]) {
  const t = tabs.find((x) => x.state === 'open') ?? tabs.find((x) => x.state !== 'closed') ?? tabs.at(-1)!;
  focusTab(t.id);
  if (t.state === 'closed') termOf(t.id)?.start();
  termOf(t.id)?.term.focus();
}

/** A connection that is not saved: open, or made some time ago. */
interface Loose { key: string; x: Session; tabs: TabInfo[] }
function looseOf(s: AppState): Loose[] {
  const saved = new Set((s.cfg.sessions ?? []).map((x) => x.id));
  const out = new Map<string, Loose>();
  for (const t of Object.values(s.tabs)) {
    if (t.private || t.temporary || t.deleted || saved.has(t.session.id)) continue;
    const key = t.session.protocol === 'local' ? t.id : addressOf(t.session);
    const l = out.get(key);
    if (l) l.tabs.push(t);
    else out.set(key, { key, x: t.session, tabs: [t] });
  }
  for (const x of recents(s)) if (!x.id && !out.has(addressOf(x))) out.set(addressOf(x), { key: addressOf(x), x, tabs: [] });
  return [...out.values()];
}
const loosely = ({ x, tabs }: Loose) => (x.protocol === 'local' ? (tabs[0]?.session.name ?? x.name) : calledBy(x));
const goTo = (l: Loose) => (l.tabs.length ? goOn(l.tabs) : void openSession(l.x));
function forget(l: Loose) {
  const up = l.tabs.filter((t) => t.state === 'open').length;
  const go = () => {
    l.tabs.forEach((t) => closeTab(t.id, true));
    if (l.x.protocol !== 'local') void attempt(api.ForgetRecent([l.x]));
  };
  if (!up) return go();
  set({ popup: { kind: 'confirm', title: `Remove ${loosely(l)}?`, text: up > 1 ? `Its ${up} open connections are closed.` : 'Its open connection is closed.', ok: 'Remove', danger: true, run: go } });
}
function looseMenu(at: HTMLElement | { clientX: number; clientY: number }, l: Loose) {
  const local = l.x.protocol === 'local';
  openMenu(at, loosely(l), [
    l.tabs.length > 0 ? { name: 'Go to it', icon: 'right', keys: 'Enter', run: () => goTo(l) } : { name: 'Connect', icon: 'chevr', keys: 'Enter', run: () => goTo(l) },
    l.tabs.length > 0 && { name: local ? 'Open another one' : 'Connect a second time', icon: 'copy', run: () => openSession(l.x) },
    ...tabItems(l.tabs),
    line,
    { name: 'Save as a session…', icon: 'plus', run: () => set({ dialog: { kind: 'session', session: { ...l.x, id: '' } } }) },
    !local && l.x.host && { name: 'Copy the address', run: () => copy(l.x.host!) },
    !local && l.x.host && { name: 'Copy as an SSH command', off: !['ssh', 'sftp'].includes(l.x.protocol), run: () => copy(sshCommand(l.x)) },
    line,
    !local && { name: 'Remove from the list', icon: 'trash', keys: 'Delete', danger: true, run: () => forget(l) },
  ]);
}

/** Gives sessions a login that they share. */
function loginMenu(at: HTMLElement | { clientX: number; clientY: number }, list: Session[]) {
  const all = get().cfg.credentials ?? [];
  const now = list.every((x) => x.credentialId === list[0].credentialId) ? (list[0].credentialId ?? '') : null;
  const use = (credentialId: string, name: string) => void attempt(api.EditSessions(list.map((x) => x.id), { credentialId }).then(() => true)).then((ok) => ok && toast(`${list.length === 1 ? list[0].name : `${list.length} sessions`} ${list.length === 1 ? 'uses' : 'use'} ${name}. This counts from the next connection on.`));
  openMenu(at, 'Login', [
    ...all.map((c): MenuItem => ({ name: c.name, note: c.username, on: now === c.id, run: () => use(c.id, c.name) })),
    { name: 'Their own user name and password', on: now === '', run: () => use('', list.length === 1 ? 'its own user name and password' : 'their own user names and passwords') },
    line, { name: 'Edit logins…', icon: 'edit', run: () => set({ dialog: { kind: 'settings', page: 'logins' } }) },
  ]);
}

function folderMenu(at: { clientX: number; clientY: number }, f: Folder) {
  const all = inside(f);
  openMenu(at, f.path, [
    all.length > 0 && { name: `Open everything in it, ${all.length}`, icon: 'chevr', run: () => openAll(all) },
    all.length > 0 && { name: 'Open in a new workspace', icon: 'split', run: () => openAll(all, true) },
    line, { name: 'New session here…', icon: 'plus', run: () => newSession(f.path) }, { name: 'New folder here…', icon: 'folder', run: () => newFolder(f.path) },
    line, { name: 'Rename or move…', icon: 'edit', keys: 'F2', run: () => rename(f) },
    all.length > 0 && { name: 'Criticality of everything in it…', icon: 'gauge', run: () => askCriticality(all, f.path) },
    all.length > 0 && { name: 'Login of everything in it…', icon: 'key', run: () => loginMenu(at, all) },
    all.length > 0 && { name: 'Color of everything in it…', run: () => askColor(`Color of ${f.path}`, '', (color) => void attempt(api.EditSessions(all.map((x) => x.id), { color }))) },
    line, { name: 'Delete…', icon: 'trash', danger: true, run: () => dropFolder(f) },
  ]);
}
const rename = (f: Folder) => askText('Rename or move the folder', 'Name, with / for one inside another', f.path, (v) => clean(v) && attempt(api.RenameFolder(f.path, clean(v))));
function dropFolder(f: Folder) {
  const n = inside(f).length;
  if (!n && !f.folders.length) return void attempt(api.DeleteFolder(f.path));
  set({ popup: { kind: 'confirm', title: `Delete ${f.path}?`, text: n ? `The ${n === 1 ? 'session' : `${n} sessions`} in it and the saved passwords are deleted too.` : 'The folders in it are deleted too.', ok: 'Delete', danger: true, run: () => void attempt(api.DeleteFolder(f.path)) } });
}

export function Sidebar() {
  const s = useApp((x) => x);
  const [find, setFind] = useState('');
  const [picked, setPicked] = useState<string[]>([]);
  const [over, setOver] = useState<string | null>(null);
  const list = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);
  const closed = useMemo(() => s.panels.closed ?? {}, [s.panels.closed]);
  const selected = useMemo(() => new Set(picked), [picked]);
  const sessions = s.cfg.sessions ?? [];
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const hits = useMemo(() => words.length ? sessions.filter((x) => matches(x, words)) : sessions, [s.cfg.sessions, find]);
  const address = words.some((w) => level.test(w)) ? null : parseAddress(find);
  const rows = useMemo(() => {
    const out: Row[] = [];
    const walk = (f: Folder, d: number) => {
      for (const g of f.folders) {
        out.push({ key: 'f' + g.path, d, f: g });
        if (words.length || !closed[g.path]) walk(g, d + 1);
      }
      for (const x of f.sessions) out.push({ key: x.id, d, x });
    };
    walk(treeOf(words.length ? [] : (s.cfg.folders ?? []), hits), 0);
    return out;
  }, [s.cfg.sessions, s.cfg.folders, closed, find]);
  const bySession = useMemo(() => {
    const index: Record<string, typeof s.tabs[string][]> = Object.create(null);
    for (const t of Object.values(s.tabs)) (index[t.session.id] ??= []).push(t);
    return index;
  }, [s.tabs]);
  // Connections that are not saved lie below the sessions. A long history is cut, not the open ones.
  const all = useMemo(() => looseOf(s), [s.tabs, s.cfg.recent, s.cfg.sessions]);
  const loose = words.length ? all.filter((l) => matches(l.x, words)) : all.filter((l, i) => l.tabs.length || i < 12);
  const shut = !!closed[' recent'] && !words.length;
  // What Enter in the field opens. It is marked in the list.
  const first = words.length && !(address && /[@:]/.test(find)) ? rows.find((r) => r.x)?.x : undefined;
  const fold = (path: string, shut: boolean) => set({ panels: { ...s.panels, closed: { ...closed, [path]: shut } } });
  const go = () => {
    if (first) return void openSession(first.id).then(() => setFind(''));
    if (address) void openSession(address).then(() => setFind(''));
    else toast(`"${find}" is no address and no saved session.`);
  };
  const chosen = (x: Session) => (selected.has(x.id) ? sessions.filter((y) => selected.has(y.id)) : [x]);
  const pick = (e: React.MouseEvent, x: Session) => {
    if (e.ctrlKey || e.metaKey) return setPicked(selected.has(x.id) ? picked.filter((y) => y !== x.id) : [...picked, x.id]);
    if (e.shiftKey && picked.length) {
      const ids = rows.filter((r) => r.x).map((r) => r.key);
      const [a, b] = [ids.indexOf(picked[0]), ids.indexOf(x.id)].sort((m, n) => m - n);
      return setPicked([picked[0], ...ids.slice(a, b + 1).filter((y) => y !== picked[0])]);
    }
    setPicked([x.id]);
    look(bySession[x.id] ?? []);
  };
  const enter = (x: Session) => {
    const l = chosen(x);
    const tabs = l.length === 1 ? bySession[x.id] ?? [] : [];
    if (tabs.length) goOn(tabs);
    else openAll(l);
  };
  // Of a long list only the rows near what is seen are drawn, all of them while one is dragged.
  const [near, setNear] = useState(0);
  const long = rows.length > 400 && !s.carry;
  const from = long ? Math.min(near, rows.length - 200) : 0;
  const till = long ? from + 200 : rows.length;
  const toRow = (n: number) => {
    const m = Math.max(0, Math.min(rows.length - 1, n));
    if (m < from || m >= till) flushSync(() => setNear(Math.max(0, m - 80)));
    list.current?.querySelector<HTMLElement>(`[data-row="${m}"]`)?.focus();
  };
  // A new session is shown and has the keyboard, so that Enter connects to it.
  useEffect(() => {
    const x = s.reveal && sessions.find((y) => y.id === s.reveal);
    if (!x) return;
    const parts = (x.folder ?? '').split('/').filter(Boolean);
    const shut = parts.map((_, i) => parts.slice(0, i + 1).join('/')).filter((path) => closed[path]);
    if (find) setFind('');
    else if (shut.length) set({ panels: { ...s.panels, closed: { ...closed, ...Object.fromEntries(shut.map((path) => [path, false])) } } });
    else {
      setPicked([x.id]);
      toRow(rows.findIndex((r) => r.key === x.id));
      set({ reveal: null });
    }
  }, [s.reveal, rows]);
  /** The arrow keys go on from the sessions to what is below them. */
  const beside = (e: React.KeyboardEvent) => {
    const el = e.currentTarget;
    const next = e.key === 'ArrowDown' ? el.nextElementSibling : e.key === 'ArrowUp' ? el.previousElementSibling : null;
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    e.preventDefault();
    if (next?.matches('.row:not([data-row])')) (next as HTMLElement).focus();
    else if (e.key === 'ArrowUp' && rows.length) toRow(rows.length - 1);
  };
  const keys = (e: React.KeyboardEvent, i: number) => {
    const r = rows[i];
    const to = (n: number) => (toRow(n), e.preventDefault());
    if (e.key === 'ArrowDown' && i === rows.length - 1) (e.preventDefault(), list.current?.querySelector<HTMLElement>('.row:not([data-row])')?.focus());
    else if (e.key === 'ArrowDown') to(i + 1);
    else if (e.key === 'ArrowUp') to(i - 1);
    else if (e.key === 'Home') to(0);
    else if (e.key === 'End') to(rows.length - 1);
    else if (e.key === 'ArrowRight' && r.f) (fold(r.f.path, false), e.preventDefault());
    else if (e.key === 'ArrowLeft') r.f && !closed[r.f.path] ? (fold(r.f.path, true), e.preventDefault()) : to(rows.findLastIndex((y, k) => k < i && y.d < r.d));
    else if (e.key === 'Enter' && r.x) (e.preventDefault(), enter(r.x));
    else if (e.key === 'Delete') r.x ? askDelete(chosen(r.x)) : dropFolder(r.f!);
    else if (e.key === 'F2') r.x ? set({ dialog: { kind: 'session', session: r.x } }) : rename(r.f!);
    else if (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) {
      const b = e.currentTarget.getBoundingClientRect();
      e.preventDefault();
      if (r.x) sessionMenu(e.currentTarget as HTMLElement, chosen(r.x));
      else folderMenu({ clientX: b.left + 20, clientY: b.bottom }, r.f!);
    } else if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey && e.key !== ' ') (field.current?.focus());
  };
  const drop = (path: string | null) => ({
    onDragOver: (e: React.DragEvent) => s.carry && (e.preventDefault(), setOver(path ?? '')),
    onDragLeave: () => setOver(null),
    onDrop: (e: React.DragEvent) => {
      e.stopPropagation();
      setOver(null);
      if (s.carry) void attempt(api.EditSessions(s.carry.filter((id) => !sessions.find((x) => x.id === id)?.source), { folder: path ?? '' }));
      set({ carry: null });
    },
  });
  const add = (e: React.MouseEvent<HTMLButtonElement>) => openMenu(e.currentTarget, 'New', [
    { name: 'New session…', icon: 'plus', run: () => newSession() }, { name: 'New folder…', icon: 'folder', run: () => newFolder() }, line, { name: 'Import sessions…', icon: 'files', run: () => set({ dialog: { kind: 'import' } }) },
  ] satisfies MenuItem[]);
  const wide = (w: number) => set((x) => ({ panels: { ...x.panels, sideWidth: Math.round(Math.max(170, Math.min(520, window.innerWidth / 2, w))) } }));
  return (
    <aside className="tile" aria-label="Sessions" style={{ width: s.panels.sideWidth, flex: 'none', position: 'relative', overflow: 'visible' }}>
      <div
        role="separator" aria-orientation="vertical" aria-label="Width of the session list" aria-valuenow={s.panels.sideWidth} title="Drag to change the width, double click for the usual one" className="grab"
        onDoubleClick={() => wide(214)} onPointerDown={(e) => {
          e.preventDefault();
          const el = e.currentTarget;
          const from = s.panels.sideWidth - e.clientX;
          el.setPointerCapture(e.pointerId);
          el.onpointermove = (m) => wide(from + m.clientX);
          el.onpointerup = () => (el.onpointermove = null);
        }}
      />
      <form onSubmit={(e) => (e.preventDefault(), find && go())} style={{ display: 'flex', gap: 5, padding: 9, alignItems: 'center' }}>
        <input
          ref={field} className="f" aria-label="Filter sessions or connect to an address" placeholder="Filter or address" value={find} spellCheck={false} autoComplete="off" style={{ height: 29, flex: 1 }} onChange={(e) => setFind(e.target.value)}
          onKeyDown={(e) => (e.key === 'ArrowDown' ? (e.preventDefault(), rows.length ? toRow(0) : list.current?.querySelector<HTMLElement>('.row')?.focus()) : e.key === 'Escape' && find && (e.stopPropagation(), setFind('')))}
        />
        <Btn icon="plus" label="New session or folder" style={{ padding: 0, width: 29, justifyContent: 'center', flex: 'none' }} onClick={add} />
        <IconBtn icon="left" label="Hide the session list" onClick={() => set({ panels: { ...s.panels, side: false } })} />
      </form>
      <div
        ref={list} className="tree" onScroll={(e) => setNear(Math.max(0, Math.floor(e.currentTarget.scrollTop / 27 / 20) * 20 - 80))} style={{ flex: 1, overflow: 'auto', padding: '0 6px 8px' }} {...drop(null)} onClick={(e) => e.target === e.currentTarget && setPicked([])}
        onContextMenu={(e) => e.target === e.currentTarget && (e.preventDefault(), openMenu(e, 'Sessions', [{ name: 'New session…', icon: 'plus', run: () => newSession() }, { name: 'New folder…', icon: 'folder', run: () => newFolder() }, { name: 'Import sessions…', icon: 'files', run: () => set({ dialog: { kind: 'import' } }) }]))}
      >
        {from > 0 && <div style={{ height: from * 27 }} />}
        {rows.slice(from, till).map((r, k) => [r, from + k] as const).map(([r, i]) => r.f ? (
          <button type="button" key={r.key} data-row={i} className={'row' + (over === r.f.path ? ' over' : '')} aria-expanded={!!words.length || !closed[r.f.path]} style={{ paddingLeft: 6 + r.d * 14, color: 'var(--sub)' }} onKeyDown={(e) => keys(e, i)} onClick={() => fold(r.f.path, !closed[r.f.path])} onContextMenu={(e) => (e.preventDefault(), folderMenu(e, r.f))} {...drop(r.f.path)}>
            <Ic n={closed[r.f.path] && !words.length ? 'chevr' : 'chev'} s={11} />
            <Ic n="folder" s={14} />
            <span>{r.f.name}</span>
          </button>
        ) : (() => {
          const x = r.x!;
          const tabs = bySession[x.id] ?? [];
          return (
            <button type="button"
              key={r.key} data-row={i} draggable className={'row' + (selected.has(x.id) || x === first ? ' picked' : tabs.length ? ' used' : '')} title={[x.name, [x.username, x.host].filter(Boolean).join('@'), x.notes].filter(Boolean).join('\n')} style={{ paddingLeft: 9 + r.d * 14 }}
              onClick={(e) => pick(e, x)} onDoubleClick={() => enter(x)} onKeyDown={(e) => keys(e, i)}
              onContextMenu={(e) => (e.preventDefault(), selected.has(x.id) || setPicked([x.id]), sessionMenu(e, chosen(x)))}
              onDragStart={(e) => (e.dataTransfer.setData('text/plain', x.name), (e.dataTransfer.effectAllowed = 'copyMove'), setTimeout(() => set({ carry: chosen(x).map((y) => y.id) })))} onDragEnd={() => (set({ carry: null }), setOver(null))}
            >
              {stateLed(tabs.find((t) => t.state === 'open') ?? tabs.at(-1))}
              {x.color && <i className="mark" style={{ background: colorOf(x.color) }} />}
              <span>{x.name || x.host}</span>
              {!!x.criticality && <Criticality n={x.criticality} />}
            </button>
          );
        })())}
        {till < rows.length && <div style={{ height: (rows.length - till) * 27 }} />}
        {!sessions.length && <p className="g" style={{ padding: '4px 8px' }}>Saved sessions appear here. Type an address above and press Enter to connect right away.</p>}
        {!sessions.length && <div style={{ padding: '0 8px' }}><Btn icon="folder" onClick={() => set({ dialog: { kind: 'import' } })}>Import sessions…</Btn></div>}
        {words.length > 0 && !hits.length && !loose.length && <p className="g" style={{ padding: '4px 8px' }}>{address ? `Enter connects to ${find}.` : 'Nothing found.'}</p>}
        {loose.length > 0 && (
          <button type="button" className="row" aria-expanded={!shut} style={{ paddingLeft: 6, marginTop: 8, color: 'var(--sub)' }} onKeyDown={beside} onClick={() => fold(' recent', !shut)} onContextMenu={(e) => (e.preventDefault(), openMenu(e, 'Recent, not saved', [
            { name: 'Remove all that are not open', icon: 'trash', danger: true, off: !all.some((l) => !l.tabs.length), run: () => attempt(api.ForgetRecent(all.filter((l) => !l.tabs.length).map((l) => l.x))) },
          ]))}>
            <Ic n={shut ? 'chevr' : 'chev'} s={11} /><Ic n="clock" s={14} /><span>Recent, not saved</span>
          </button>
        )}
        {!shut && loose.map((l) => (
          <button type="button"
            key={l.key} className={'row' + (picked[0] === l.key ? ' picked' : l.tabs.length ? ' used' : '')} title={[loosely(l), 'Not saved'].join('\n')} style={{ paddingLeft: 23 }}
            onClick={() => (setPicked([l.key]), look(l.tabs))} onDoubleClick={() => goTo(l)}
            onContextMenu={(e) => (e.preventDefault(), setPicked([l.key]), looseMenu(e, l))}
            onKeyDown={(e) => {
              if (e.key === 'Enter') (e.preventDefault(), goTo(l));
              else if (e.key === 'Delete') l.x.protocol === 'local' ? closeTab(l.tabs[0].id) : forget(l);
              else if (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) (e.preventDefault(), looseMenu(e.currentTarget, l));
              else beside(e);
            }}
          >
            {stateLed(l.tabs.find((t) => t.state === 'open') ?? l.tabs.at(-1))}<span>{loosely(l)}</span>
          </button>
        ))}
      </div>
      <Vault />
    </aside>
  );
}

function Vault() {
  const v = useApp((s) => s.cfg.vault);
  const own = v.mode === 'passphrase';
  const text = v.error ? 'Vault has a problem' : !v.mode ? 'No saved passwords' : v.locked ? 'Vault locked' : own ? 'Vault unlocked' : 'Vault open on this computer';
  const click = () => {
    if (v.error || !own) set({ dialog: { kind: 'settings', page: 'vault' } });
    else if (v.locked) set({ popup: { kind: 'unlock' } });
    else void attempt(api.VaultLock());
  };
  return (
    <button type="button" className="g" title={v.error || (v.locked ? 'Unlock it' : own ? `${v.items} saved passwords. Click to lock` : 'Settings of the vault')} onClick={click} style={{ borderTop: '1px solid var(--line)', padding: '9px 13px', display: 'flex', gap: 8, alignItems: 'center' }}>
      <Ic n={v.locked || !v.mode ? 'lock' : 'unlock'} s={14} />
      {text}
      {v.weak && <span className="warn">weak passphrase</span>}
    </button>
  );
}
