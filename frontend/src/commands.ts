// Everything that can be done from the command palette or with a shortcut.
import { api, type Session, type TabInfo } from './api';
import { barFor, stepBar } from './Buttons';
import { chord } from './chord';
import * as L from './layout';
import type { Icon } from './icons';
import { head, line, type MenuItem } from './menu';
import { addSpace, attempt, blank, closeSpace, closeTab, cut, focusTab, focused, get, modeOf, openSession, renameSpace, saveAndOpen, saveSettings, set, setSpace, showSpace, spaceOf, split, stepSpace, toast, type AppState } from './state';
import { copy } from './bridge';
import { termOf } from './term';

export interface Command { id: string; name: string; group: string; icon?: Icon; keys?: string; /** What a button shows as pressed. */ on?: (t: TabInfo | null, s: AppState) => unknown; when?: (t: TabInfo | null, s: AppState) => unknown; run: (t: TabInfo, s: AppState) => unknown }

const isOpen = (t: TabInfo | null) => t?.state === 'open';
const terminal = (t: TabInfo | null) => isOpen(t) && !['sftp', 'ftp', 'ftps'].includes(t!.session.protocol);
/** Whether a tab can take part in broadcasting. */
export const gets = (t: TabInfo) => !!terminal(t);
const pane = (k: string) => () => set((s) => ({ panels: { ...s.panels, pane: s.panels.pane === k ? null : k } }));
const step = (by: number) => {
  const w = spaceOf(get());
  const l = w.focus && L.leafOf(w.root, w.focus);
  if (l) focusTab(l.tabs[(l.tabs.indexOf(l.active) + by + l.tabs.length) % l.tabs.length]);
};
function go(side: Exclude<L.Side, 'center'>, carry: boolean) {
  const w = spaceOf(get());
  const here = w.focus ? L.leafOf(w.root, w.focus) : undefined;
  const to = here && L.neighbour(w.root, here.id, side);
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

/** The tabs that get the same keys: the terminals on screen, without production ones. */
export function broadcastHere() {
  const s = get();
  back();
  if (s.broadcast.length) return set({ broadcast: [] });
  const on = L.leaves(spaceOf(s).root).map((l) => l.active).filter((id) => terminal(s.tabs[id]));
  const tabs = on.filter((id) => !s.tabs[id].session.production);
  if (tabs.length < 2) return toast('Broadcasting needs at least two connected tiles.');
  set({ broadcast: tabs });
  if (tabs.length < on.length) toast('Production sessions are left out. Turn them on in their title bar.');
}

/** Adds a tab to those that share their keys, or takes it out. */
export function share(t: TabInfo) {
  back();
  if (get().broadcast.includes(t.id)) return set((s) => ({ broadcast: cut(s.broadcast, t.id) }));
  const add = () => set((s) => ({ broadcast: [...s.broadcast, t.id] }));
  if (!t.session.production) return add();
  set({ popup: { kind: 'confirm', title: `Type into ${t.session.name} as well?`, text: 'This is a production session. It gets every key you type into the other tiles.', ok: 'Include it', danger: true, run: add } });
}

/** The protocols, as they are offered. */
export const protocolNames: [string, string][] = [['ssh', 'SSH'], ['telnet', 'Telnet'], ['telnets', 'Telnet over TLS'], ['serial', 'Serial'], ['local', 'Local shell'], ['sftp', 'SFTP, files only'], ['ftps', 'FTP over TLS'], ['ftp', 'FTP'], ['ssh1', 'SSH-1'], ['rlogin', 'RLogin'], ['raw', 'Raw TCP']];
export const protocolPorts: Record<string, number> = { ssh: 22, ssh1: 22, sftp: 22, telnet: 23, telnets: 992, rlogin: 513, ftp: 21, ftps: 21 };

export const newSession = (folder?: string) => set({ dialog: { kind: 'session', session: { ...blank(), folder } } });

/** Shows an empty tile to open something in: the one there is, or a new one. */
export function openAnything() {
  const w = spaceOf(get());
  const spare = L.tabsOf(w.root).find((t) => L.isEmpty(t));
  if (!w.root) set({}); // the whole workspace is one
  else if (spare) focusTab(spare);
  else {
    const n = L.leaves(w.root).length;
    split(n >= 4 ? 'center' : n % 2 ? 'right' : 'down');
  }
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
  const recent = (s.cfg.recent ?? []).map((id) => s.cfg.sessions?.find((x) => x.id === id)).filter((x): x is Session => !!x).slice(0, 7);
  return [
    ...(where === 'tile' ? [cmd('new-tab'), cmd('split-right'), cmd('split-below')] : [cmd('open'), cmd('new-session')]),
    line, head('On this computer'), ...shells,
    ...(recent.length ? [line, head('Recent'), ...recent.map((x): MenuItem => ({ name: x.name || x.host || '', note: [x.username, x.host].filter(Boolean).join('@'), icon: 'server', run: () => openSession(x.id, side) }))] : []),
    line, ...(where === 'tile' ? [cmd('duplicate'), cmd('new-session')] : [cmd('new-space'), cmd('import')]),
  ];
}

export const startShell = (name?: string, side?: L.Side) => {
  const shells = get().cfg.shells ?? [];
  const x = shells.find((y) => y.name === name) ?? shells[0];
  if (x) return openSession({ ...blank(), name: x.name, protocol: 'local', local: { command: x.command, args: x.args } }, side);
};

/** Asks how critical devices are. */
export const askCriticality = (list: Session[], name: string) => {
  const all = [...new Set(list.map((x) => x.criticality ?? 0))];
  const saved = list.filter((x) => x.id);
  if (!saved.length) return toast('Save the session first.');
  set({ popup: { kind: 'criticality', title: `Criticality of ${name}`, ids: saved.map((x) => x.id), value: all.length === 1 ? all[0] : 0, note: all.length > 1 ? 'They have different levels now.' : undefined } });
};

const sides = ['Left', 'Right', 'Up', 'Down'] as const;
export const commands: Command[] = [
  { id: 'palette', name: 'Command palette', icon: 'search', group: 'Window', keys: 'Ctrl+Shift+P', run: () => set({ dialog: { kind: 'palette' } }) },
  { id: 'open', name: 'Connect to…', icon: 'link', group: 'Sessions', keys: 'Ctrl+Shift+O', run: openAnything },
  { id: 'new-session', name: 'New session…', icon: 'plus', group: 'Sessions', keys: 'Ctrl+Shift+N', run: () => newSession() },
  { id: 'local-shell', name: 'New local shell', icon: 'script', group: 'Sessions', when: (_, s) => s.cfg.shells?.length, keys: 'Ctrl+Shift+T', run: () => startShell() },
  { id: 'duplicate', name: 'Open the same session again', icon: 'copy', group: 'Sessions', keys: 'Ctrl+Shift+D', when: (t) => t, run: (t) => openSession(t.session.id || t.session) },
  { id: 'connect', name: 'Connect again', icon: 'again', group: 'Sessions', keys: 'Ctrl+Shift+K', when: (t) => t && !isOpen(t), run: (t) => termOf(t.id)?.start() },
  { id: 'disconnect', name: 'Disconnect', icon: 'x', group: 'Sessions', when: isOpen, run: (t) => attempt(api.Disconnect(t.id)) },
  { id: 'close', name: 'Close the tab', icon: 'x', group: 'Sessions', keys: 'Ctrl+Shift+W', when: (_, s) => spaceOf(s).focus, run: (_, s) => closeTab(spaceOf(s).focus!) },
  { id: 'close-others', name: 'Close all other tabs of the workspace…', group: 'Sessions', when: (_, s) => L.tabsOf(spaceOf(s).root).length > 1, run: closeOthers },
  { id: 'session-settings', name: 'Settings of this session…', icon: 'gear', group: 'Sessions', when: (t) => t, run: (t) => set({ dialog: { kind: 'session', session: t.session } }) },
  { id: 'criticality', name: 'Set the criticality of this device…', icon: 'gauge', group: 'Sessions', when: (t) => t?.session.id, run: (t) => askCriticality([t.session], t.session.name) },
  { id: 'import', name: 'Import sessions…', icon: 'folder', group: 'Sessions', run: () => set({ dialog: { kind: 'import' } }) },
  { id: 'export', name: 'Export all sessions as CSV…', group: 'Sessions', when: (_, s) => s.cfg.sessions?.length, run: async (_, s) => {
    const p = await attempt(api.PickSave('Export sessions, without passwords', 'sessions.csv'));
    if (p && (await attempt(api.ExportSessions(p, s.cfg.sessions!.map((x) => x.id)).then(() => true)))) toast(`Saved as ${p}`);
  } },
  { id: 'copy', name: 'Copy', icon: 'copy', group: 'Terminal', keys: 'Ctrl+Shift+C', when: (t) => t, run: (t) => termOf(t.id)?.copy() },
  { id: 'select-all', name: 'Select everything', group: 'Terminal', when: (t) => t, run: (t) => termOf(t.id)?.term.selectAll() },
  { id: 'copy-all', name: 'Copy all of the output', icon: 'copy', group: 'Terminal', when: (t) => t, run: (t) => { const x = termOf(t.id)?.everything(); if (x) void copy(x).then(() => toast('All of the output is in the clipboard')); } },
  { id: 'paste', name: 'Paste', icon: 'note', group: 'Terminal', keys: 'Ctrl+Shift+V', when: (t) => t, run: (t) => termOf(t.id)?.paste() },
  { id: 'find', name: 'Find in the output', icon: 'search', group: 'Terminal', keys: 'Ctrl+Shift+F', when: (t) => t, run: (t) => set({ find: t.id }) },
  { id: 'clear', name: 'Clear the screen and the history', icon: 'trash', group: 'Terminal', keys: 'Ctrl+Shift+X', when: (t) => t, run: (t) => termOf(t.id)?.term.clear() },
  { id: 'reset', name: 'Reset the terminal', icon: 'again', group: 'Terminal', when: (t) => t, run: (t) => termOf(t.id)?.term.reset() },
  { id: 'bigger', name: 'Larger text', group: 'Terminal', keys: 'Ctrl+=', run: () => zoom(1) },
  { id: 'smaller', name: 'Smaller text', group: 'Terminal', keys: 'Ctrl+-', run: () => zoom(-1) },
  { id: 'break', name: 'Send a break', icon: 'script', group: 'Terminal', keys: 'Ctrl+Pause', when: terminal, run: (t) => attempt(api.SendBreak(t.id)) },
  { id: 'log', name: 'Log to a file, on or off', icon: 'note', group: 'Terminal', keys: 'Ctrl+Shift+G', on: (t) => t?.logging, when: terminal, run: (t) => attempt(t.logging ? api.StopLog(t.id) : api.StartLog(t.id, '', '')) },
  { id: 'log-start', name: 'Start logging to a file', icon: 'note', group: 'Terminal', when: (t) => terminal(t) && !t!.logging, run: (t) => attempt(api.StartLog(t.id, '', '')) },
  { id: 'log-stop', name: 'Stop logging', icon: 'note', group: 'Terminal', when: (t) => t?.logging, run: (t) => attempt(api.StopLog(t.id)) },
  { id: 'record', name: 'Record what I type as a button', icon: 'edit', group: 'Terminal', on: (t) => t?.recording, when: terminal, run: (t) => (t.recording ? stopRecording(t) : attempt(api.Record(t.id, true))) },
  { id: 'record-stop', name: 'Stop recording', group: 'Terminal', when: (t) => t?.recording, run: stopRecording },
  { id: 'broadcast', name: 'Type into all tiles', icon: 'all', group: 'Terminal', on: (_, s) => s.broadcast.length, keys: 'Ctrl+Shift+B', when: (t, s) => t || s.broadcast.length, run: broadcastHere },
  ...sides.map((d): Command => ({ id: `focus-${d.toLowerCase()}`, name: `Go to the tile ${where(d)}`, group: 'Tiles', keys: `Alt+${d}`, run: () => go(d.toLowerCase() as 'left', false) })),
  ...sides.map((d): Command => ({ id: `move-${d.toLowerCase()}`, name: `Move the tile ${where(d)}`, group: 'Tiles', keys: `Alt+Shift+${d}`, run: () => go(d.toLowerCase() as 'left', true) })),
  { id: 'split-right', name: 'Split to the right', icon: 'right2', group: 'Tiles', keys: 'Alt+Shift+Plus', run: () => split('right') },
  { id: 'split-below', name: 'Split below', icon: 'below2', group: 'Tiles', keys: 'Alt+Shift+Minus', run: () => split('down') },
  { id: 'new-tab', name: 'New tab in this tile', icon: 'plus', group: 'Tiles', keys: 'Ctrl+Shift+Enter', run: () => split('center') },
  { id: 'fill', name: 'Fill the workspace, or show all tiles', icon: 'fill', group: 'Tiles', keys: 'Alt+Enter', on: (_, s) => spaceOf(s).full, when: (_, s) => L.leaves(spaceOf(s).root).length > 1, run: () => setSpace((x) => ({ ...x, full: !x.full })) },
  { id: 'next-tab', name: 'Next tab of the tile', group: 'Tiles', keys: 'Ctrl+Shift+PageDown', run: () => step(1) },
  { id: 'previous-tab', name: 'Previous tab of the tile', group: 'Tiles', keys: 'Ctrl+Shift+PageUp', run: () => step(-1) },
  { id: 'new-space', name: 'New workspace', icon: 'split', group: 'Tiles', keys: 'Alt+Shift+N', run: addSpace },
  { id: 'close-space', name: 'Close the workspace', icon: 'x', group: 'Tiles', keys: 'Alt+Shift+W', run: (_, s) => closeSpace(s.space) },
  { id: 'rename-space', name: 'Rename the workspace…', icon: 'edit', group: 'Tiles', run: (_, s) => renameSpace(s.space) },
  { id: 'next-space', name: 'Next workspace', group: 'Tiles', keys: 'Alt+PageDown', when: (_, s) => s.spaces.length > 1, run: () => stepSpace(1) },
  { id: 'previous-space', name: 'Previous workspace', group: 'Tiles', keys: 'Alt+PageUp', when: (_, s) => s.spaces.length > 1, run: () => stepSpace(-1) },
  { id: 'next-bar', name: 'Next button bar', group: 'Tiles', keys: 'Ctrl+Shift+.', run: () => stepBar(1) },
  { id: 'previous-bar', name: 'Previous button bar', group: 'Tiles', keys: 'Ctrl+Shift+,', run: () => stepBar(-1) },
  ...Array.from({ length: 9 }, (_, i): Command => ({ id: `space-${i + 1}`, name: `Workspace ${i + 1}`, group: 'Tiles', keys: `Alt+${i + 1}`, when: (_, s) => s.spaces[i], run: (_, s) => showSpace(s.spaces[i].id) })),
  { id: 'sidebar', name: 'Show or hide the session list', group: 'Window', keys: 'Ctrl+Shift+S', run: () => set((s) => ({ panels: { ...s.panels, side: !s.panels.side } })) },
  { id: 'bar', name: 'Show or hide the button bar', group: 'Window', run: () => set((s) => ({ panels: { ...s.panels, bar: !s.panels.bar } })) },
  { id: 'highlighting', name: 'Highlighting pane', icon: 'eye', on: (_, s) => s.panels.pane === 'eye', group: 'Window', keys: 'Ctrl+Shift+H', run: pane('eye') },
  { id: 'files', name: 'Files pane', icon: 'files', on: (_, s) => s.panels.pane === 'files', group: 'Window', keys: 'Ctrl+Shift+E', run: pane('files') },
  { id: 'tunnels', name: 'Tunnels pane', icon: 'tunnel', on: (_, s) => s.panels.pane === 'tunnels', group: 'Window', run: pane('tunnels') },
  { id: 'servers', name: 'Servers on this computer', icon: 'server', on: (_, s) => s.panels.pane === 'servers', group: 'Window', run: pane('servers') },
  { id: 'scripts', name: 'Scripts…', group: 'Window', run: () => set({ dialog: { kind: 'scripts' } }) },
  { id: 'automation', name: 'Automation…', group: 'Window', run: () => set({ dialog: { kind: 'automation' } }) },
  { id: 'play', name: 'Play a recorded session…', group: 'Window', run: async () => { const p = (await attempt(api.PickFiles('Recordings, .cast', false)))?.[0]; if (p) set({ dialog: { kind: 'play', path: p } }); } },
  { id: 'buttons', name: 'Edit buttons and macros…', group: 'Window', run: (t, s) => set({ dialog: { kind: 'buttons', bar: (t && s.barOf[t.id]) || 'general' } }) },
  { id: 'rules', name: 'Edit highlighting rules…', group: 'Window', run: (t) => set({ dialog: { kind: 'rules', set: t?.detected || 'cisco-ios' } }) },
  { id: 'mode', name: 'Switch between light and dark', group: 'Window', keys: 'Ctrl+Shift+L', run: (_, s) => saveSettings({ appearance: modeOf(s) === 'dark' ? 'light' : 'dark' }) },
  { id: 'appearance', name: 'Edit themes and colours…', group: 'Window', run: () => set({ dialog: { kind: 'appearance' } }) },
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

export const keysOf = (c: Command, s: AppState) => s.cfg.settings.keymap?.[c.id] ?? c.keys ?? '';
export const usable = (c: Command, s: AppState) => !c.when || !!c.when(focused(s), s);

/** Looks for a command with this shortcut and runs it. */
export function runKeys(e: KeyboardEvent): boolean {
  const s = get();
  const k = chord(e);
  if (!k) return false;
  const c = commands.find((x) => keysOf(x, s) === k);
  if (!c || !usable(c, s)) return false;
  void c.run(focused(s)!, s);
  return true;
}
