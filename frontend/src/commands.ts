// Everything that can be done from the command palette or with a shortcut.
import { api, type Session, type TabInfo } from './api';
import { barFor } from './Buttons';
import { chord } from './chord';
import * as L from './layout';
import { addSpace, attempt, blank, closeTab, cut, focusTab, focused, get, modeOf, openSession, saveAndOpen, saveSettings, set, setSpace, showSpace, spaceOf, toast, type AppState } from './state';
import { termOf } from './term';

export interface Command { id: string; name: string; group: string; keys?: string; when?: (t: TabInfo | null, s: AppState) => unknown; run: (t: TabInfo, s: AppState) => unknown }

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

export const startShell = (name?: string, side: L.Side = 'center') => {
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
  { id: 'palette', name: 'Command palette', group: 'Window', keys: 'Ctrl+Shift+P', run: () => set({ dialog: { kind: 'palette' } }) },
  { id: 'new-session', name: 'New session…', group: 'Sessions', keys: 'Ctrl+Shift+N', run: () => set({ dialog: { kind: 'session', session: blank() } }) },
  { id: 'local-shell', name: 'New local shell', group: 'Sessions', keys: 'Ctrl+Shift+T', run: () => startShell() },
  { id: 'duplicate', name: 'Open the same session again', group: 'Sessions', keys: 'Ctrl+Shift+D', when: (t) => t, run: (t) => openSession(t.session.id || t.session, 'right') },
  { id: 'connect', name: 'Connect again', group: 'Sessions', when: (t) => t && !isOpen(t), run: (t) => termOf(t.id)?.start() },
  { id: 'disconnect', name: 'Disconnect', group: 'Sessions', when: isOpen, run: (t) => attempt(api.Disconnect(t.id)) },
  { id: 'close', name: 'Close the tab', group: 'Sessions', keys: 'Ctrl+Shift+W', when: (t) => t, run: (t) => closeTab(t.id) },
  { id: 'session-settings', name: 'Settings of this session…', group: 'Sessions', when: (t) => t, run: (t) => set({ dialog: { kind: 'session', session: t.session } }) },
  { id: 'criticality', name: 'Set the criticality of this device…', group: 'Sessions', when: (t) => t?.session.id, run: (t) => askCriticality([t.session], t.session.name) },
  { id: 'import', name: 'Import sessions…', group: 'Sessions', run: () => set({ dialog: { kind: 'import' } }) },
  { id: 'export', name: 'Export all sessions as CSV…', group: 'Sessions', when: (_, s) => s.cfg.sessions?.length, run: async (_, s) => {
    const p = await attempt(api.PickSave('Export sessions, without passwords', 'sessions.csv'));
    if (p && (await attempt(api.ExportSessions(p, s.cfg.sessions!.map((x) => x.id)).then(() => true)))) toast(`Saved as ${p}`);
  } },
  { id: 'copy', name: 'Copy', group: 'Terminal', keys: 'Ctrl+Shift+C', when: (t) => t, run: (t) => termOf(t.id)?.copy() },
  { id: 'paste', name: 'Paste', group: 'Terminal', keys: 'Ctrl+Shift+V', when: (t) => t, run: (t) => termOf(t.id)?.paste() },
  { id: 'find', name: 'Find in the output', group: 'Terminal', keys: 'Ctrl+Shift+F', when: (t) => t, run: (t) => set({ find: t.id }) },
  { id: 'clear', name: 'Clear the screen and the history', group: 'Terminal', when: (t) => t, run: (t) => termOf(t.id)?.term.clear() },
  { id: 'reset', name: 'Reset the terminal', group: 'Terminal', when: (t) => t, run: (t) => termOf(t.id)?.term.reset() },
  { id: 'bigger', name: 'Larger text', group: 'Terminal', keys: 'Ctrl+=', run: () => zoom(1) },
  { id: 'smaller', name: 'Smaller text', group: 'Terminal', keys: 'Ctrl+-', run: () => zoom(-1) },
  { id: 'break', name: 'Send a break', group: 'Terminal', when: terminal, run: (t) => attempt(api.SendBreak(t.id)) },
  { id: 'log-start', name: 'Start logging to a file', group: 'Terminal', when: (t) => terminal(t) && !t!.logging, run: (t) => attempt(api.StartLog(t.id, '', '')) },
  { id: 'log-stop', name: 'Stop logging', group: 'Terminal', when: (t) => t?.logging, run: (t) => attempt(api.StopLog(t.id)) },
  { id: 'record', name: 'Record what I type as a button', group: 'Terminal', when: (t) => terminal(t) && !t!.recording, run: (t) => attempt(api.Record(t.id, true)) },
  { id: 'record-stop', name: 'Stop recording', group: 'Terminal', when: (t) => t?.recording, run: stopRecording },
  { id: 'broadcast', name: 'Type into all tiles', group: 'Terminal', keys: 'Ctrl+Shift+B', when: (t, s) => t || s.broadcast.length, run: broadcastHere },
  ...sides.map((d): Command => ({ id: `focus-${d.toLowerCase()}`, name: `Go to the tile ${where(d)}`, group: 'Tiles', keys: `Alt+${d}`, run: () => go(d.toLowerCase() as 'left', false) })),
  ...sides.map((d): Command => ({ id: `move-${d.toLowerCase()}`, name: `Move the tile ${where(d)}`, group: 'Tiles', keys: `Alt+Shift+${d}`, run: () => go(d.toLowerCase() as 'left', true) })),
  { id: 'fill', name: 'Fill the workspace with this tile', group: 'Tiles', keys: 'Alt+Enter', run: () => setSpace((x) => ({ ...x, full: !x.full })) },
  { id: 'next-tab', name: 'Next tab of the tile', group: 'Tiles', keys: 'Ctrl+Shift+PageDown', run: () => step(1) },
  { id: 'previous-tab', name: 'Previous tab of the tile', group: 'Tiles', keys: 'Ctrl+Shift+PageUp', run: () => step(-1) },
  { id: 'new-space', name: 'New workspace', group: 'Tiles', run: addSpace },
  ...Array.from({ length: 9 }, (_, i): Command => ({ id: `space-${i + 1}`, name: `Workspace ${i + 1}`, group: 'Tiles', keys: `Alt+${i + 1}`, when: (_, s) => s.spaces[i], run: (_, s) => showSpace(s.spaces[i].id) })),
  { id: 'sidebar', name: 'Show or hide the session list', group: 'Window', keys: 'Ctrl+Shift+S', run: () => set((s) => ({ panels: { ...s.panels, side: !s.panels.side } })) },
  { id: 'bar', name: 'Show or hide the button bar', group: 'Window', run: () => set((s) => ({ panels: { ...s.panels, bar: !s.panels.bar } })) },
  { id: 'highlighting', name: 'Highlighting pane', group: 'Window', keys: 'Ctrl+Shift+H', run: pane('eye') },
  { id: 'files', name: 'Files pane', group: 'Window', keys: 'Ctrl+Shift+E', run: pane('files') },
  { id: 'tunnels', name: 'Tunnels pane', group: 'Window', run: pane('tunnels') },
  { id: 'servers', name: 'Servers on this computer', group: 'Window', run: pane('servers') },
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
