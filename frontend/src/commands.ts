// Everything that can be done from the command palette or with a shortcut.
import { toggleHistory } from './History';
import { api, type LogStart, type Session, type TabInfo } from './api';
import { barFor, stepBar, stepPage } from './Buttons';
import { chord, mac } from './chord';
import * as L from './layout';
import type { Icon } from './icons';
import { head, line, type MenuItem } from './menu';
import { addSpace, attempt, blank, closeSpace, closeTab, cut, focusTab, focused, get, isOff, showTool, modeOf, openSession, renameSpace, saveAndOpen, saveSettings, set, setSpace, showSpace, spaceOf, split, stepSpace, toast, type AppState } from './state';
import { copy } from './bridge';
import { browse } from './Files';
import { keepOutput } from './Compare';
import { tellWhenQuiet, termOf } from './term';

export interface Command { id: string; name: string; group: string; icon?: Icon; keys?: string; /** Usual shortcuts of other terminals that work too, until the shortcut is changed. */ also?: string[]; /** What a button shows as pressed. */ on?: (t: TabInfo | null, s: AppState) => unknown; when?: (t: TabInfo | null, s: AppState) => unknown; run: (t: TabInfo, s: AppState) => unknown }

const isOpen = (t: TabInfo | null) => t?.state === 'open';
const terminal = (t: TabInfo | null) => isOpen(t) && !['sftp', 'ftp', 'ftps'].includes(t!.session.protocol);
/** Whether a tab can take part in broadcasting. */
export const gets = (t: TabInfo) => !!terminal(t);
export const pane = (k: string) => () => {
  const open = get().panels.pane !== k;
  set((s) => ({ panels: { ...s.panels, pane: open ? k : null } }));
  if (open && k === 'files') browse(focused(get())); // of this session, not of those that come later
};
/** Goes round the tiles in the order they are on screen. */
const nextTile = () => {
  const w = spaceOf(get());
  const all = L.leaves(w.root);
  if (all.length) focusTab(all[(all.findIndex((l) => w.focus && l.tabs.includes(w.focus)) + 1) % all.length].active);
};
const step = (by: number) => {
  const w = spaceOf(get());
  const l = w.focus && L.leafOf(w.root, w.focus);
  if (l) focusTab(l.tabs[(l.tabs.indexOf(l.active) + by + l.tabs.length) % l.tabs.length]);
};
function go(side: Exclude<L.Side, 'center'>, carry: boolean) {
  const w = spaceOf(get());
  const here = w.focus ? L.leafOf(w.root, w.focus) : undefined;
  const to = here && L.neighbor(w.root, here.id, side);
  if (!here || !to) return;
  const l = L.leaves(w.root).find((x) => x.id === to)!;
  if (!carry) return focusTab(l.active);
  const swap = (n: L.Node): L.Node => (n.kind === 'split' ? { ...n, children: n.children.map(swap) } : n.id === here.id ? l : n.id === l.id ? here : n);
  setSpace((x) => ({ ...x, root: swap(x.root!) }));
}

/** Makes a button of what was typed and opens it. */
export async function stopRecording(t: TabInfo) {
  const value = await attempt(api.Record(t.id, false));
  const bar = barFor(get(), t);
  if (!value || !bar) return value === '' && toast('Nothing was typed.');
  await saveAndOpen({ ...bar, buttons: [...(bar.buttons ?? []), { id: '', label: 'Recorded', action: 'send', value }] }, -1);
}

/** Gives the keyboard back to the terminal after a click on a button. */
const back = () => {
  const t = focused(get());
  if (t) termOf(t.id)?.term.focus();
};

/** Asks which of the terminals on screen get the same keys. Production ones are never chosen beforehand. */
export function broadcastHere() {
  const s = get();
  back();
  if (s.broadcast.length) return set({ broadcast: [] });
  const on = L.leaves(spaceOf(s).root).map((l) => l.active).filter((id) => terminal(s.tabs[id]));
  if (on.length < 2) return toast(`Only ${on.length ? 'one tile' : 'no tile'} of this workspace has a connected terminal. Open another one first.`);
  set({ popup: { kind: 'share', tabs: on } });
}

/** Adds a tab to those that share their keys, or takes it out. */
export function share(t: TabInfo) {
  back();
  if (get().broadcast.includes(t.id)) return set((s) => ({ broadcast: cut(s.broadcast, t.id) }));
  const add = () => {
    if (get().tabs[t.id]?.generation !== t.generation || get().tabs[t.id]?.state !== 'open') return toast('Connection changed. Select the target again.', true);
    set((s) => ({ broadcast: [...new Set([...s.broadcast, t.id])] }));
  };
  if (!t.session.production) return add();
  set({ popup: { kind: 'confirm', title: `Type into ${t.session.name} as well?`, text: 'This is a production session. It gets every key you type into the other tiles.', ok: 'Include it', danger: true, run: add } });
}

/** The protocols, as they are offered. */
export const protocolNames: [string, string][] = [['ssh', 'SSH'], ['telnet', 'Telnet'], ['telnets', 'Telnet over TLS'], ['serial', 'Serial'], ['local', 'Local shell'], ['sftp', 'SFTP, files only'], ['ftps', 'FTP over TLS'], ['ftp', 'FTP'], ['ssh1', 'SSH-1'], ['rlogin', 'RLogin'], ['raw', 'Raw TCP']];
const insecure = ['telnet', 'ftp', 'ssh1', 'rlogin', 'raw'];
/** The ones to choose from: what the administrator has turned off is only there when it is chosen already. */
export const protocolsFor = (now: string) => protocolNames.filter(([k]) => k === now || !(k === 'local' ? isOff('localShells') : insecure.includes(k) && isOff('insecureProtocols')));
export const protocolPorts: Record<string, number> = { ssh: 22, ssh1: 22, sftp: 22, telnet: 23, telnets: 992, rlogin: 513, ftp: 21, ftps: 21 };

/** Tells connections apart that are not saved. */
export const addressOf = (x: Session) => (x.protocol === 'serial' ? `serial ${x.serial.device}` : x.protocol === 'local' ? `local ${x.name}` : `${x.protocol} ${x.username ?? ''}@${(x.host ?? '').toLowerCase()} ${x.port || protocolPorts[x.protocol] || ''}`);
/** What a connection is called that was opened by its address. */
export const calledBy = (x: Session) => (x.name && x.name !== x.host ? x.name : x.host ? `${x.username ? `${x.username}@` : ''}${x.host}${x.port && x.port !== protocolPorts[x.protocol] ? `:${x.port}` : ''}` : x.serial.device || 'Shell');
/** What was connected to, the latest first. Those that are not saved have no ID. */
export const recents = (s: AppState = get()): Session[] => (s.cfg.recent ?? []).map((r) => r.session ?? s.cfg.sessions?.find((x) => x.id === r.id)).filter((x): x is Session => !!x);

export const newSession = (folder?: string) => set({ dialog: { kind: 'session', session: { ...blank(), folder } } });

/** Quick connect. An empty tile in front has the address field already, everywhere else a small window has it. */
export function openAnything() {
  const w = spaceOf(get());
  if (w.root && !(w.focus && L.isEmpty(w.focus))) return set({ dialog: { kind: 'quick' } });
  setTimeout(() => (document.querySelector('.on .launch input, .launch input') as HTMLElement | null)?.focus());
}

/** What can be opened. In a tile it goes there, else where there is room. */
export function newMenu(where: 'tile' | 'window'): MenuItem[] {
  const s = get();
  const cmd = (id: string, name?: string): MenuItem => {
    const c = commands.find((x) => x.id === id)!;
    return { name: name ?? c.name, icon: c.icon, keys: keysOf(c, s), off: !usable(c, s), run: () => c.run(focused(s)!, s) };
  };
  const side = where === 'tile' ? 'center' : undefined;
  const shells = (s.cfg.shells ?? []).map((x, i): MenuItem => ({ name: x.name, icon: 'script', keys: i ? '' : keysOf(commands.find((c) => c.id === 'local-shell')!, s), run: () => startShell(x.name, side) }));
  const recent = recents(s).slice(0, 7);
  return [
    ...(where === 'tile' ? [cmd('new-tab'), cmd('split-right'), cmd('split-below')] : [cmd('open'), cmd('new-session')]),
    line, head('On this computer'), ...shells,
    ...(recent.length ? [line, head('Recent'), ...recent.map((x): MenuItem => (x.id ? { name: x.name || x.host || '', note: [x.username, x.host].filter(Boolean).join('@'), icon: 'server', run: () => openSession(x.id, side) } : { name: calledBy(x), icon: 'server', run: () => openSession(x, side) }))] : []),
    line, ...(where === 'tile' ? [cmd('duplicate'), cmd('new-session')] : [cmd('new-space'), cmd('import')]),
  ];
}

export const startShell = (name?: string, side?: L.Side, privateTab = false) => {
  const shells = get().cfg.shells ?? [];
  const x = shells.find((y) => y.name === name) ?? shells[0];
  if (x) return openSession({ ...blank(), name: x.name, protocol: 'local', local: { command: x.command, args: x.args } }, side, privateTab ? 'private' : undefined);
};

/** Says where the output goes, because nobody sees it otherwise. */
export const startLog = async (t: TabInfo, c: Partial<LogStart> = {}) => {
  const path = await attempt(api.StartLog(t.id, { path: '', format: '', timestamps: '', exists: '', ...c }));
  if (path) toast(`The output of ${t.session.name || t.session.host} goes to ${path}`);
  return path;
};
const stopLog = async (t: TabInfo) => (await attempt(api.StopLog(t.id).then(() => true))) && toast(`Logging stopped. The file is ${t.logging}`);

/** Asks how critical devices are. */
export const askCriticality = (list: Session[], name: string) => {
  const all = [...new Set(list.map((x) => x.criticality ?? 0))];
  const saved = list.filter((x) => x.id);
  if (!saved.length) return toast('Save the session first.');
  set({ popup: { kind: 'criticality', title: `Criticality of ${name}`, ids: saved.map((x) => x.id), value: all.length === 1 ? all[0] : 0, note: all.length > 1 ? 'They have different levels now.' : undefined } });
};

const sides = ['Left', 'Right', 'Up', 'Down'] as const;
export const commands: Command[] = [
  { id: 'palette', name: 'Command palette', icon: 'search', group: 'Window', keys: 'Alt+X', run: () => set({ dialog: { kind: 'palette' } }) },
  { id: 'open', name: 'Quick connect…', icon: 'link', group: 'Sessions', keys: 'Alt+Q', run: openAnything },
  { id: 'new-session', name: 'New session…', icon: 'plus', group: 'Sessions', run: () => newSession() },
  { id: 'local-shell', name: 'New local shell', icon: 'script', group: 'Sessions', when: (_, s) => s.cfg.shells?.length, keys: 'Alt+T', run: () => startShell() },
  { id: 'connection', name: 'Connection details…', icon: 'link', group: 'Sessions', when: (t) => t, run: (t) => set({ dialog: { kind: 'connection', tab: t.id } }) },
  { id: 'duplicate', name: 'Open the same session again', icon: 'copy', group: 'Sessions', keys: 'Alt+A', when: (t) => t, run: (t) => openSession(t.session.id || t.session, undefined, t.private ? 'private' : t.temporary ? 'once' : undefined) },
  { id: 'connect', name: 'Connect again', icon: 'again', group: 'Sessions', keys: 'Alt+R', when: (t) => t && !isOpen(t), run: (t) => termOf(t.id)?.start() },
  { id: 'disconnect', name: 'Disconnect', icon: 'x', group: 'Sessions', when: isOpen, run: (t) => attempt(api.Disconnect(t.id)) },
  { id: 'close', name: 'Close the tab', icon: 'x', group: 'Sessions', keys: 'Alt+W', when: (_, s) => spaceOf(s).focus, run: (_, s) => closeTab(spaceOf(s).focus!) },
  { id: 'close-others', name: 'Close all other tabs of the workspace…', group: 'Sessions', when: (_, s) => L.tabsOf(spaceOf(s).root).length > 1, run: closeOthers },
  { id: 'session-settings', name: 'Settings of this session…', icon: 'gear', group: 'Sessions', when: (t) => t, run: (t) => set({ dialog: { kind: 'session', session: t.pending ?? t.session } }) },
  { id: 'criticality', name: 'Set the criticality of this device…', icon: 'gauge', group: 'Sessions', when: (t) => t?.session.id, run: (t) => askCriticality([t.session], t.session.name) },
  { id: 'import', name: 'Import sessions…', icon: 'folder', group: 'Sessions', run: () => set({ dialog: { kind: 'import' } }) },
  { id: 'export', name: 'Export all sessions as CSV…', group: 'Sessions', when: (_, s) => s.cfg.sessions?.length, run: async (_, s) => {
    const p = await attempt(api.PickSave('Export sessions without passwords or notes', 'sessions.csv'));
    if (p && (await attempt(api.ExportSessions(p, s.cfg.sessions!.map((x) => x.id)).then(() => true)))) toast(`Saved as ${p}`);
  } },
  { id: 'export-notes', name: 'Export CSV with notes…', group: 'Sessions', when: (_, s) => s.cfg.sessions?.some((x) => x.notes), run: (_, s) => set({ popup: {
    kind: 'confirm', title: 'Include notes in a plain-text CSV?', text: 'Check notes for credentials, customer information and other sensitive details first.', danger: true, ok: 'Include notes',
    run: async () => {
      const path = await attempt(api.PickSave('Export sessions with notes', 'sessions.csv'));
      if (path && await attempt(api.ExportCSV(path, s.cfg.sessions!.map((x) => x.id), true).then(() => true))) toast('CSV saved');
    },
  } }) },
  { id: 'copy', name: 'Copy', icon: 'copy', group: 'Terminal', keys: 'Alt+C', also: ['Ctrl+Shift+C', 'Ctrl+Insert'], when: (t) => t && termOf(t.id)?.term.hasSelection(), run: (t) => termOf(t.id)?.copy() },
  { id: 'select-all', name: 'Select everything', group: 'Terminal', when: (t) => t, run: (t) => termOf(t.id)?.term.selectAll() },
  { id: 'copy-all', name: 'Copy all of the output', icon: 'copy', group: 'Terminal', when: (t) => t, run: (t) => { const x = termOf(t.id)?.everything(); if (x) void copy(x).then(() => toast('All of the output is in the clipboard')); } },
  { id: 'keep', name: 'Keep the last output to compare', icon: 'plus', group: 'Terminal', when: (t) => t, run: (t) => keepOutput(t.id) },
  { id: 'compare', name: 'Compare outputs…', icon: 'split', group: 'Terminal', run: () => set({ dialog: { kind: 'compare' } }) },
  { id: 'quiet', name: 'Tell me when the output stops', icon: 'bell', group: 'Terminal', on: (t, s) => t && s.quiet.includes(t.id), when: (t) => terminal(t), run: (t) => tellWhenQuiet(t.id) },
  { id: 'paste', name: 'Paste', icon: 'note', group: 'Terminal', keys: 'Alt+V', also: ['Ctrl+Shift+V', 'Shift+Insert'], when: (t) => t, run: (t) => termOf(t.id)?.paste() },
  { id: 'find', name: 'Find in the output', icon: 'search', group: 'Terminal', keys: 'Alt+E', when: (t) => t, run: (t) => set({ find: t.id }) },
  { id: 'clear', name: 'Clear the output', icon: 'trash', group: 'Terminal', when: (t) => t, run: (t) => (termOf(t.id)?.term.clear(), void api.ClearOutput(t.id).catch(() => {})) },
  { id: 'purge', name: 'Purge the commands of this session', icon: 'trash', group: 'Terminal', when: (t) => t, run: (t) => set({ popup: { kind: 'purge', tab: t.id } }) },
  { id: 'reset', name: 'Reset the terminal', icon: 'again', group: 'Terminal', when: (t) => t, run: (t) => termOf(t.id)?.term.reset() },
  { id: 'bigger', name: 'Larger text', group: 'Terminal', keys: 'Ctrl+=', run: () => zoom(1) },
  { id: 'smaller', name: 'Smaller text', group: 'Terminal', keys: 'Ctrl+-', run: () => zoom(-1) },
  { id: 'break', name: 'Send a break', icon: 'script', group: 'Terminal', keys: 'Ctrl+Pause', when: terminal, run: (t) => attempt(api.SendBreakAt(t.id, t.generation)) },
  { id: 'history', name: 'Command history', icon: 'history', group: 'Terminal', keys: 'Ctrl+F5', on: (_, s) => s.panels.pane === 'history', when: (t) => t, run: () => toggleHistory() },
  { id: 'config', name: 'Save the configuration…', icon: 'copy', group: 'Terminal', when: (t) => terminal(t) && t!.state === 'open', run: (t) => set({ popup: { kind: 'config', tab: t.id } }) },
  { id: 'log', name: 'Log to a file, on or off', icon: 'note', group: 'Terminal', keys: 'Ctrl+F3', on: (t) => t?.logging, when: terminal, run: (t) => t.logging ? stopLog(t) : startLog(t) },
  { id: 'log-start', name: 'Start logging to a file', icon: 'note', group: 'Terminal', when: (t) => terminal(t) && !t!.private && !t!.logging, run: (t) => startLog(t) },
  { id: 'log-stop', name: 'Stop logging', icon: 'note', group: 'Terminal', when: (t) => t?.logging, run: (t) => stopLog(t) },
  { id: 'log-to', name: 'Log to a file of your choice…', icon: 'note', group: 'Terminal', when: (t) => terminal(t) && !t!.private && !t!.logging, run: (t) => set({ popup: { kind: 'log', tab: t.id } }) },
  { id: 'record', name: 'Record what I type as a button', icon: 'edit', group: 'Terminal', on: (t) => t?.recording, when: (t) => terminal(t) && !t?.private, run: (t) => (t.recording ? stopRecording(t) : attempt(api.Record(t.id, true))) },
  { id: 'record-stop', name: 'Stop recording', group: 'Terminal', when: (t) => t?.recording, run: stopRecording },
  { id: 'broadcast', name: 'Type into all tiles', icon: 'all', group: 'Terminal', on: (_, s) => s.broadcast.length, keys: 'Alt+G', when: (t, s) => t || s.broadcast.length, run: broadcastHere },
  ...sides.map((d): Command => ({ id: `focus-${d.toLowerCase()}`, name: `Go to the tile ${where(d)}`, group: 'Tiles', keys: `Alt+${d}`, run: () => go(d.toLowerCase() as 'left', false) })),
  ...sides.map((d): Command => ({ id: `move-${d.toLowerCase()}`, name: `Move the tile ${where(d)}`, group: 'Tiles', run: () => go(d.toLowerCase() as 'left', true) })),
  { id: 'next-tile', name: 'Next tile', group: 'Tiles', keys: 'Alt+`', when: (_, s) => L.leaves(spaceOf(s).root).length > 1, run: nextTile },
  { id: 'split-right', name: 'Split to the right', icon: 'right2', group: 'Tiles', keys: 'Ctrl+1', run: () => split('right') },
  { id: 'split-below', name: 'Split below', icon: 'below2', group: 'Tiles', keys: 'Ctrl+2', run: () => split('down') },
  { id: 'new-tab', name: 'New tab in this tile', icon: 'plus', group: 'Tiles', keys: 'Ctrl+3', run: () => split('center') },
  { id: 'fill', name: 'Fill the workspace, or show all tiles', icon: 'fill', group: 'Tiles', keys: 'Alt+Z', on: (_, s) => spaceOf(s).full, when: (_, s) => L.leaves(spaceOf(s).root).length > 1, run: () => setSpace((x) => ({ ...x, full: !x.full })) },
  { id: 'next-tab', name: 'Next tab of the tile', group: 'Tiles', keys: 'Ctrl+Tab', run: () => step(1) },
  { id: 'previous-tab', name: 'Previous tab of the tile', group: 'Tiles', also: ['Ctrl+Shift+Tab'], run: () => step(-1) },
  { id: 'new-space', name: 'New workspace', icon: 'split', group: 'Tiles', keys: 'Ctrl+4', run: addSpace },
  { id: 'close-space', name: 'Close the workspace', icon: 'x', group: 'Tiles', run: (_, s) => closeSpace(s.space) },
  { id: 'rename-space', name: 'Rename the workspace…', icon: 'edit', group: 'Tiles', run: (_, s) => renameSpace(s.space) },
  { id: 'next-space', name: 'Next workspace', group: 'Tiles', keys: 'Ctrl+`', when: (_, s) => s.spaces.length > 1, run: () => stepSpace(1) },
  { id: 'previous-space', name: 'Previous workspace', group: 'Tiles', when: (_, s) => s.spaces.length > 1, run: () => stepSpace(-1) },
  { id: 'next-page', name: 'Next page of the button bar', group: 'Tiles', keys: 'Ctrl+5', when: (_, s) => s.panels.bar && s.barPages > 1, run: () => stepPage(1, true) },
  { id: 'previous-page', name: 'Previous page of the button bar', group: 'Tiles', when: (_, s) => s.panels.bar && s.barPages > 1, run: () => stepPage(-1, true) },
  { id: 'bar-lines', name: 'Button bar with one, two or three lines', group: 'Window', when: (_, s) => s.panels.bar, run: () => set((s) => ({ panels: { ...s.panels, lines: (s.panels.lines % 3) + 1 } })) },
  { id: 'next-bar', name: 'Next button bar', group: 'Tiles', run: () => stepBar(1) },
  { id: 'previous-bar', name: 'Previous button bar', group: 'Tiles', run: () => stepBar(-1) },
  ...Array.from({ length: 9 }, (_, i): Command => ({ id: `space-${i + 1}`, name: `Workspace ${i + 1}`, group: 'Tiles', keys: `Alt+${i + 1}`, when: (_, s) => s.spaces[i], run: (_, s) => showSpace(s.spaces[i].id) })),
  { id: 'sidebar', name: 'Show or hide the session list', group: 'Window', keys: 'Alt+S', run: () => set((s) => ({ panels: { ...s.panels, side: !s.panels.side } })) },
  { id: 'bar', name: 'Show or hide the button bar', group: 'Window', run: () => set((s) => ({ panels: { ...s.panels, bar: !s.panels.bar } })) },
  { id: 'highlighting', name: 'Highlighting pane', icon: 'eye', on: (_, s) => s.panels.pane === 'eye', group: 'Window', keys: 'Ctrl+F2', run: pane('eye') },
  { id: 'files', name: 'Files pane', icon: 'files', on: (_, s) => s.panels.pane === 'files', group: 'Window', keys: 'Ctrl+F1', run: pane('files') },
  { id: 'tunnels', name: 'Tunnels pane', icon: 'tunnel', on: (_, s) => s.panels.pane === 'tunnels', group: 'Window', run: pane('tunnels') },
  { id: 'servers', name: 'Servers on this computer', icon: 'server', on: (_, s) => s.panels.pane === 'servers', group: 'Window', when: (_, s) => showTool('servers', s), run: pane('servers') },
  { id: 'scripts', name: 'Scripts…', group: 'Window', when: (_, s) => !isOff('scripts', s), run: () => set({ dialog: { kind: 'scripts' } }) },
  { id: 'automation', name: 'Automation…', group: 'Window', when: (_, s) => showTool('automation', s), run: () => set({ dialog: { kind: 'automation' } }) },
  { id: 'play', name: 'Play a recorded session…', group: 'Window', run: async () => { const p = (await attempt(api.PickFiles('Recordings, .cast', false)))?.[0]; if (p) set({ dialog: { kind: 'play', path: p } }); } },
  { id: 'buttons', name: 'Edit buttons and macros…', group: 'Window', run: (t, s) => set({ dialog: { kind: 'buttons', bar: (t && s.barOf[t.id]) || 'general' } }) },
  { id: 'rules', name: 'Edit highlighting rules…', group: 'Window', run: (t) => set({ dialog: { kind: 'rules', set: t?.detected || 'cisco-ios' } }) },
  { id: 'mode', name: 'Switch between light and dark', group: 'Window', run: (_, s) => saveSettings({ appearance: modeOf(s) === 'dark' ? 'light' : 'dark' }) },
  { id: 'appearance', name: 'Edit themes and colors…', group: 'Window', run: () => set({ dialog: { kind: 'appearance' } }) },
  { id: 'layout', name: 'Workspace layout and tools…', group: 'Window', run: () => set({ dialog: { kind: 'settings', page: 'layout' } }) },
  { id: 'exchange', name: 'Encrypted sync…', group: 'Sessions', run: () => set({ dialog: { kind: 'settings', page: 'exchange' } }) },
  { id: 'guide', name: 'Connection and privacy guide…', group: 'Window', run: () => set({ dialog: { kind: 'settings', page: 'guide' } }) },
  { id: 'settings', name: 'Settings…', group: 'Window', keys: 'Ctrl+,', run: () => set({ dialog: { kind: 'settings', page: 'terminal' } }) },
  { id: 'vault-lock', name: 'Lock the vault', group: 'Window', when: (_, s) => s.cfg.vault.mode === 'passphrase' && !s.cfg.vault.locked, run: () => attempt(api.VaultLock()) },
];
/** Closes everything in the workspace but the focused tab. */
function closeOthers() {
  const w = spaceOf(get());
  const others = L.tabsOf(w.root).filter((t) => t !== w.focus);
  const open = others.filter((t) => isOpen(get().tabs[t])).map((t) => get().tabs[t].session.name);
  const go = () => others.forEach((t) => closeTab(t, true));
  if (!open.length) return go();
  set({ popup: { kind: 'confirm', title: 'Close all other tabs?', text: `Still connected: ${open.join(', ')}.`, ok: 'Close them', danger: true, run: go } });
}
function where(d: string) {
  return { Left: 'to the left', Right: 'to the right', Up: 'above', Down: 'below' }[d]!;
}
function zoom(by: number) {
  const t = get().cfg.settings.terminal;
  saveSettings({ terminal: { ...t, fontSize: Math.min(40, Math.max(7, (t.fontSize ?? 13) + by)) } });
}

/** On a Mac, Option types characters, so Command takes the place of Alt. Command+Q quits there and stays free. */
const here = (k: string) => (mac ? k.replace(/^Alt\+(?!Q$)/, 'Cmd+') : k);
/** The shortcut of a command as it is shown. */
export const keysOf = (c: Command, s: AppState) => s.cfg.settings.keymap?.[c.id] ?? here(c.keys ?? '');
export const keysFor = (id: string, s: AppState) => keysOf(commands.find((c) => c.id === id)!, s);
export const usable = (c: Command, s: AppState) => !c.when || !!c.when(focused(s), s);

/** Looks for a command with this shortcut and runs it. */
export function runKeys(e: KeyboardEvent): boolean {
  const s = get();
  const k = chord(e);
  if (!k) return false;
  const c = commands.find((x) => keysOf(x, s) === k) ?? commands.find((x) => x.also?.includes(k) && !(x.id in (s.cfg.settings.keymap ?? {})));
  if (!c || !usable(c, s)) return false;
  // A key that is held down must not close one tab after the other.
  if (!e.repeat || ['bigger', 'smaller', 'next-tab', 'next-tile'].includes(c.id)) void c.run(focused(s)!, s);
  return true;
}
