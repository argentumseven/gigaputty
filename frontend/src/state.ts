import { useSyncExternalStore } from 'react';
import { api, type AutomationView, type ButtonBar, type RuleSets, type Session, type Settings, type State, type TabInfo, type TerminalOptions } from './api';
import { connect, on, type Answered, type Ask, type Job, type Run } from './bridge';
import * as L from './layout';
import type { MenuState } from './menu';
import type { CustomTheme, Mode } from './themes';

export interface Workspace { id: string; name: string; root: L.Node | null; focus: string | null; full: boolean }

export interface Look {
  theme: string;
  term: 'follow' | Mode;
  custom: CustomTheme[];
  /** The font of the window. */
  font?: string;
}

export interface Panels { layout?: 'network' | 'admin' | 'full'; hideAutomation?: boolean; hideServers?: boolean; side: boolean; bar: boolean; pane: string | null; sideWidth: number; paneWidth: number; locked: boolean; /** How many lines of the button bar are there at once. */ lines: number; /** Folders that are folded. */ closed?: Record<string, boolean> }

export type Dialog =
  | { kind: 'connection'; tab: string }
  | { kind: 'session'; session: Session; folder?: string }
  | { kind: 'buttons'; bar: string; button?: string }
  | { kind: 'rules'; set: string }
  | { kind: 'paste'; tab: string; text: string; enter: boolean; destinations: Record<string, number>; retry?: string }
  | { kind: 'palette' }
  | { kind: 'quick' } | { kind: 'compare'; sides?: [Sample, Sample]; /** What is left out. */ pattern?: string }
  | { kind: 'import' }
  | { kind: 'appearance' }
  | { kind: 'scripts'; path?: string }
  | { kind: 'automation'; at?: string }
  | { kind: 'play'; path: string }
  | { kind: 'settings'; page: string };
/** Small questions of the window itself. They lie on top of an open editor. */
export type Popup =
  | { kind: 'confirm'; title: string; text: string; /** Shown below in a box, one item in each line. */ code?: string; ok: string; danger?: boolean; run: () => void }
  | { kind: 'criticality'; title: string; ids: string[]; value: number; note?: string }
  | { kind: 'unlock'; problem?: string }
  /** The commands of a tab. */
  | { kind: 'purge'; tab: string }
  /** A text that goes to these tabs. */
  | { kind: 'send'; title: string; text: string; literal?: boolean; tabs: string[]; danger?: boolean; ok?: string; run: () => void }
  /** Which of these tabs get the same keys. */
  | { kind: 'share'; tabs: string[] }
  /** Where the output of a tab is written to. */
  | { kind: 'log'; tab: string }
  /** The configuration of its device, to a file. */
  | { kind: 'config'; tab: string }
  | { kind: 'color'; title: string; value: string; run: (c: string) => void }
  | { kind: 'text'; title: string; label: string; value: string; run: (v: string) => void };

export interface Sample { id: string; name: string; text: string }
export interface Toast { id: string; text: string; bad: boolean }

export interface AppState {
  ready: boolean;
  failed: string;
  cfg: State;
  rules: RuleSets;
  rulesVersion: number;
  tabs: Record<string, TabInfo>;
  spaces: Workspace[];
  space: string;
  jobs: Job[];
  /** Transfers that ended, the latest first. */
  history: Job[];
  asks: Ask[];
  toasts: Toast[];
  look: Look;
  /** Connections whose files the user wants to see. */
  browsing: string[];
  panels: Panels;
  /** The button bar chosen by hand, by tab. Without a tab it is under ''. */
  barOf: Record<string, string>;
  /** Which page of a button bar is there, and how many the one on screen has. */
  barPage: Record<string, number>;
  barPages: number;
  /** Tabs that want attention: a trigger fired or a bell rang. */
  alert: Record<string, boolean>;
  /** Outputs that were kept to compare them, the last one first. */
  kept: Sample[];
  /** Tabs that say when their output stops. */
  quiet: string[];
  dialog: Dialog | null;
  popup: Popup | null;
  menu: MenuState | null;
  drag: string | null;
  /** Sessions that are dragged out of the list. */
  carry: string[] | null;
  /** A session that the list has to show. */
  reveal: string | null;
  /** The tab whose output is searched. */
  find: string | null;
  /** Tabs that get the same keys. */
  broadcast: string[];
  deliveries: Delivery[];
  /** What scripts printed. */
  prints: string[];
  automation: AutomationView | null;
  /** What other tools did for us, the latest first, with their output in add. */
  runs: Run[];
  /** The last answer to each web request. */
  answers: Record<string, Answered>;
}

const space = (n: number): Workspace => ({ id: L.newId(), name: `Workspace ${n}`, root: null, focus: null, full: false });
const first = space(1);

let state: AppState = {
  ready: false, failed: '', cfg: null as unknown as State, rules: { sets: [], palette: [], problems: [], dir: '' }, rulesVersion: 0,
  tabs: {}, spaces: [first], space: first.id, jobs: [], history: [], asks: [], toasts: [],
  look: { theme: 'faceplate', term: 'follow', custom: [] },
  browsing: [],
  panels: { side: true, bar: true, pane: null, sideWidth: 214, paneWidth: 300, locked: true, lines: 1 },
  barOf: {}, barPage: {}, barPages: 1, alert: {}, kept: [], quiet: [], dialog: null, popup: null, menu: null, drag: null, carry: null, reveal: null, find: null, broadcast: [], deliveries: [], prints: [], automation: null, runs: [], answers: {},
};
const subs = new Set<() => void>();

export const get = () => state;
export function set(p: Partial<AppState> | ((s: AppState) => Partial<AppState>)) {
  update(p, true);
}

export async function refreshThemes() {
  const window = (await api.UIState('window')) as { look?: Look } | null;
  update({ look: { ...state.look, custom: window?.look?.custom ?? [] } }, false);
}

function update(p: Partial<AppState> | ((s: AppState) => Partial<AppState>), persist: boolean) {
  const next = typeof p === 'function' ? p(state) : p;
  const saves = next.look || next.panels || next.barOf;
  state = { ...state, ...next };
  subs.forEach((f) => f());
  if (saves && state.ready && persist) later('window', () => saveUI('window', { look: state.look, panels: state.panels }));
}
export const subscribe = (f: () => void) => (subs.add(f), () => void subs.delete(f));
export function useApp<T>(pick: (s: AppState) => T): T {
  return useSyncExternalStore(subscribe, () => pick(state));
}

let savingUI = Promise.resolve();
function saveUI(key: string, value: unknown, failed?: () => void) {
  savingUI = savingUI.then(() => api.SetUIState(key, value)).catch((e) => {
    failed?.();
    toast(e.message, true);
  });
}

const timers = new Map<string, number>();
export function later(key: string, fn: () => unknown, ms = 400) {
  window.clearTimeout(timers.get(key));
  timers.set(key, window.setTimeout(fn, ms));
}

export function toast(text: string, bad = false) {
  const id = L.newId();
  // Errors start in lower case. Names stay as they are.
  if (/^(the|an?|this|that|these|no|only|port|choose|set|make|look|it|there|one|cannot|could|is|not|nothing|wrong|start)\b/.test(text)) text = text[0].toUpperCase() + text.slice(1);
  set((s) => ({ toasts: [...s.toasts.filter((t) => t.text !== text).slice(-3), { id, text, bad }] }));
  window.setTimeout(() => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })), bad ? 9000 : 4000);
}
/** Runs something and shows its error. */
export async function attempt<T>(p: Promise<T>): Promise<T | undefined> {
  try {
    return await p;
  } catch (e) {
    // Whoever says no to a question knows it.
    if ((e as Error).message !== 'canceled') toast((e as Error).message, true);
    return undefined;
  }
}

// ---- workspaces

export const spaceOf = (s: AppState) => s.spaces.find((w) => w.id === s.space) ?? s.spaces[0];
export const guarded = (t?: TabInfo) => !!(t?.session.production || t?.productionCheck);

export const focused = (s: AppState): TabInfo | null => {
  const f = spaceOf(s).focus;
  return (f && s.tabs[f]) || null;
};
export function setSpace(fn: (w: Workspace) => Workspace, id = state.space) {
  set((s) => ({ spaces: s.spaces.map((w) => (w.id === id ? fn(w) : w)) }));
}
export function focusTab(tab: string) {
  const w = state.spaces.find((x) => L.leafOf(x.root, tab));
  if (!w) return;
  const { [tab]: _, ...alert } = state.alert;
  set((s) => ({ space: w.id, alert, spaces: s.spaces.map((x) => (x === w ? { ...x, focus: tab, root: L.activate(x.root!, tab) } : x)) }));
}
export function showSpace(id: string) {
  set((s) => {
    const alert = { ...s.alert };
    const f = s.spaces.find((w) => w.id === id)?.focus;
    if (f) delete alert[f];
    return { space: id, alert };
  });
}
const freeNumber = () => {
  for (let n = 1; ; n++) if (!state.spaces.some((w) => w.name === `Workspace ${n}`)) return n;
};
export function addSpace() {
  const w = space(freeNumber());
  set((s) => ({ spaces: [...s.spaces, w], space: w.id }));
  return w.id;
}
/** Closes a workspace with everything in it. The last one is replaced by an empty one. */
export function closeSpace(id: string) {
  const w = state.spaces.find((x) => x.id === id);
  if (!w) return;
  const tabs = L.tabsOf(w.root).filter((t) => state.tabs[t]);
  const go = () => {
    for (const t of tabs) (dropTab(t), void api.CloseTab(t));
    set((s) => {
      const i = s.spaces.findIndex((x) => x.id === id);
      const spaces = s.spaces.filter((x) => x.id !== id);
      if (!spaces.length) spaces.push(space(1));
      return { spaces, space: s.space === id ? spaces[Math.max(0, i - 1)].id : s.space };
    });
  };
  const busy = tabs.filter((t) => state.tabs[t].state === 'open').map((t) => state.tabs[t].session.name);
  if (!busy.length) return go();
  const names = busy.length > 6 ? `${busy.slice(0, 6).join(', ')} and ${busy.length - 6} more` : busy.join(', ');
  set({ popup: { kind: 'confirm', title: `Close ${w.name}?`, text: `${busy.length === 1 ? 'This connection is' : `These ${busy.length} connections are`} still open and will be closed: ${names}.`, ok: 'Close all of it', danger: true, run: go } });
}
/** Another workspace, by position. */
export function stepSpace(by: number) {
  const i = state.spaces.findIndex((w) => w.id === state.space);
  showSpace(state.spaces[(i + by + state.spaces.length) % state.spaces.length].id);
}
export function renameSpace(id: string) {
  const w = state.spaces.find((x) => x.id === id);
  if (w) set({ popup: { kind: 'text', title: 'Rename the workspace', label: 'Name', value: w.name, run: (v) => v.trim() && setSpace((y) => ({ ...y, name: v.trim() }), id) } });
}

/** Opens an empty tile, in which anything can be started. */
export function split(side: L.Side, at?: string) {
  const id = L.newEmpty();
  setSpace((w) => ({ ...w, full: false, root: L.add(w.root, id, at ?? (w.focus ? L.leafOf(w.root, w.focus)?.id ?? null : null), side), focus: id }));
}
/** Moves a tab to another workspace, or to a new one. */
export function sendTo(tab: string, to: string | null) {
  const from = state.spaces.find((x) => L.leafOf(x.root, tab));
  const back = state.space;
  const id = to ?? addSpace();
  if (!from || from.id === id) return set({ drag: null });
  set((s) => ({
    drag: null,
    space: to ? back : id,
    spaces: s.spaces.map((x) => {
      if (x.id === from.id) {
        const root = L.remove(x.root, tab);
        return { ...x, root, focus: x.focus === tab ? (L.leaves(root)[0]?.active ?? null) : x.focus, full: false };
      }
      return x.id === id ? { ...x, ...put(x, tab) } : x;
    }),
  }));
}
/** Where a new tab goes: into an empty tile if there is one, else beside the focused one. */
function put(w: Workspace, tab: string, side?: L.Side): Partial<Workspace> {
  const spare = side ? undefined : [w.focus ?? '', ...L.tabsOf(w.root)].find((t) => L.isEmpty(t) && L.leafOf(w.root, t));
  if (spare) return { root: L.replace(w.root!, spare, tab), focus: tab };
  const at = w.focus ? L.leafOf(w.root, w.focus)?.id ?? null : null;
  const n = L.leaves(w.root).length;
  const how = side ?? (n >= 4 ? 'center' : n % 2 ? 'right' : 'down');
  return { root: L.add(w.root, tab, at, how), focus: tab, full: w.full && how === 'center' };
}

/** Shows a tab, by default in an empty tile or in a new one beside the focused one. */
export function place(info: TabInfo, side?: L.Side) {
  set((s) => ({ tabs: { ...s.tabs, [info.id]: info } }));
  setSpace((w) => ({ ...w, ...put(w, info.id, side) }));
}

export async function openSession(s: Session | string, side?: L.Side, mode?: 'private' | 'once') {
  if (mode) {
    const profile = typeof s === 'string' ? state.cfg.sessions?.find((x) => x.id === s) : s;
    if (!profile) { toast('The selected session is no longer available.', true); return; }
    const info = await attempt(api.ConnectOnce(profile, {}, mode === 'private'));
    if (info) place(info, side);
    return info;
  }
  const info = await attempt(typeof s === 'string' ? api.NewTab(s, null) : api.NewTab('', s));
  if (info) place(info, side);
  return info;
}

export interface Delivery {
  key: string; tab: string; generation: number; name: string; text?: string; macro?: string; job?: Job; error?: string;
}
export const destinations = (ids: string[]) => Object.fromEntries(ids.map((id) => [id, state.tabs[id]?.generation ?? 0]));
export const unchanged = (to: Record<string, number>, tabs = state.tabs) =>
  Object.entries(to).every(([id, g]) => tabs[id]?.state === 'open' && tabs[id].generation === g);

// A retry replaces just one attempt, even when several batches used the same tab.
export function startDeliveries(rows: Delivery[], retry?: string) {
  set((s) => ({ deliveries: [...rows, ...s.deliveries.filter((d) =>
    retry ? d.key !== retry : !d.error && (!d.job || d.job.state === 'running'))] }));
}

export function recordJob(j: Job) {
  if (j.operation) set((s) => ({ deliveries: s.deliveries.map((d) => d.key === j.operation ? {
    ...d, job: j, text: j.state === 'done' && j.delivery !== 'rejected' ? undefined : d.text,
  } : d) }));
}

/** Broadcasting to a single tab is no broadcast. */
export const cut = (list: string[], tab: string) => {
  const l = list.filter((x) => x !== tab);
  return l.length > 1 ? l : [];
};
/** Where text typed into this tab goes. */
export const targets = (tab: string) => (state.broadcast.includes(tab) ? state.broadcast.filter((x) => state.tabs[x]?.state === 'open') : [tab]);

export function dropTab(tab: string) {
  set((s) => {
    const { [tab]: _, ...tabs } = s.tabs;
    const { [tab]: _bar, ...barOf } = s.barOf;
    const { [tab]: _alert, ...alert } = s.alert;
    return {
      tabs, barOf, alert,
      deliveries: s.deliveries.filter((d) => d.tab !== tab),
      dialog: s.dialog?.kind === 'paste' && tab in s.dialog.destinations ? null : s.dialog,
      asks: s.asks.filter((a) => a.tab !== tab),
      find: s.find === tab ? null : s.find,
      broadcast: cut(s.broadcast, tab),
      quiet: s.quiet.filter((x) => x !== tab),
      spaces: s.spaces.map((w) => {
        const l = L.leafOf(w.root, tab);
        if (!l) return w;
        const root = L.remove(w.root, tab);
        const next = L.leaves(root).find((x) => x.id === l.id) ?? L.leaves(root)[0];
        return { ...w, root, focus: w.focus === tab ? next?.active ?? null : w.focus, full: w.full && !!root };
      }),
    };
  });
}

export function closeTab(tab: string, sure = false) {
  if (L.isEmpty(tab)) return dropTab(tab);
  const t = state.tabs[tab];
  const go = () => {
    dropTab(tab);
    void api.CloseTab(tab);
  };
  if (!sure && t && t.state === 'open' && state.cfg.settings.confirmClose) {
    set({ popup: { kind: 'confirm', title: `Close ${t.session.name || 'this session'}?`, text: 'The connection is still open.', ok: 'Close', run: go } });
  } else go();
}

/** Saves a button bar and opens one of its buttons. */
export async function saveAndOpen(bar: ButtonBar, at: number) {
  const b = await attempt(api.SaveBar(bar));
  if (b) set((s) => ({ cfg: { ...s.cfg, bars: (s.cfg.bars ?? []).some((x) => x.id === b.id) ? s.cfg.bars!.map((x) => (x.id === b.id ? b : x)) : [...(s.cfg.bars ?? []), b] }, dialog: { kind: 'buttons', bar: b.id, button: b.buttons?.at(at)?.id } }));
}

// ---- appearance

export const modeOf = (s: AppState): Mode => {
  const a = s.cfg?.settings.appearance ?? 'dark';
  return a === 'system' ? (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark') : a === 'light' ? 'light' : 'dark';
};
export const termModeOf = (s: AppState): Mode => (s.look.term === 'follow' ? modeOf(s) : s.look.term);
// Keep pending patches apart from the last acknowledged snapshot. On a
// failed write later edits are replayed without the failed patch.
const edits: Partial<Settings>[] = [];
let committed: Settings;
let saving = Promise.resolve();
function displaySettings() {
  set((s) => ({ cfg: { ...s.cfg, settings: Object.assign({}, committed, ...edits) } }));
}
export function saveSettings(p: Partial<Settings>): Promise<void> {
  if (!edits.length) committed = state.cfg.settings;
  edits.push(p);
  displaySettings();
  return saving = saving.then(async () => {
    const next = { ...committed, ...p };
    try {
      await api.ChangeSettings(committed, next);
      committed = next;
      refresh('settings');
    } catch (e) {
      toast((e as Error).message, true);
      refresh('settings');
    } finally {
      edits.shift();
      displaySettings();
    }
  });
}

export const blank = (protocol = 'ssh'): Session => ({ id: '', name: '', protocol, ssh: { custom: {} }, telnet: {}, serial: {}, local: {}, proxy: {}, terminal: {} as TerminalOptions, highlight: {}, logging: {}, keepAlive: {} });

/** Understands host, user@host:port and protocol://user@host:port. */
export function parseAddress(text: string): Session | null {
  const m = /^(?:(ssh1?|telnets?|rlogin|raw|sftp|ftps?):\/\/)?(?:([^@\s]+)@)?(\[[^\]\s]+\]|[^\s:/@]+|[0-9a-fA-F:]*:[0-9a-fA-F:]*:[0-9a-fA-F:]*)(?::(\d{1,5}))?\/?$/.exec(text.trim());
  if (!m || m[2]?.includes(':') || (m[4] && (+m[4] < 1 || +m[4] > 65535)) || /[?#\\]/.test(m[3])) return null;
  if (/[:\[\]]/.test(m[3])) {
    const ip = m[3].replace(/^\[|\]$/g, '').split('%')[0];
    try { new URL('http://[' + ip + ']'); } catch { return null; }
  }
  const s = blank(m[1] ?? 'ssh');
  return { ...s, name: m[3].replace(/^\[|\]$/g, ''), host: m[3].replace(/^\[|\]$/g, ''), username: m[2], port: m[4] ? +m[4] : undefined };
}

/** Whether the administrator of this computer has turned a feature off. */
export function showTool(what: string, s: AppState) {
  if (isOff(what, s)) return false;
  if (what === 'automation') return !s.panels.hideAutomation;
  if (what === 'servers') return !s.panels.hideServers;
  return !(s.panels.layout === 'network' && what === 'tunnels' || s.panels.layout === 'admin' && what === 'history');
}
export const isOff = (what: string, s: AppState = get()) => !!s.cfg.policy.off?.includes(what);

// ---- what was open

interface Memory { at: number; spaces: Pick<Workspace, 'name' | 'root' | 'focus' | 'full'>[]; /** The saved session of a tab, or the session itself when it is not saved. */ tabs: Record<string, string | Session> }
/** Keeps what is open, for the next start, if the user wants that. */
export function workspaceSession(x: Session): Session | null {
  if (x.protocol === 'local' || x.proxy?.kind || x.ssh?.jump?.length) return null;
  const { protocol, host, port, username, production, criticality } = x;
  return { ...blank(protocol), name: host || x.serial?.device || protocol, host, port, username, production, criticality, serial: protocol === 'serial' ? x.serial : {} };
}
function remember(s: AppState): Memory | null {
  if (!s.cfg.settings.restoreTabs) return null;
  return { at: Math.max(0, s.spaces.findIndex((w) => w.id === s.space)), spaces: s.spaces.map(({ name, root, focus, full }) => ({ name, root, focus, full })), tabs: Object.fromEntries(Object.values(s.tabs).filter((t) => !t.temporary && !t.private && !t.deleted).map((t) => [t.id, t.session.id || workspaceSession(t.session)]).filter(([, value]) => value)) };
}
async function restore(m: Memory) {
  if (!m.spaces?.length) return;
  const ids: Record<string, string> = {};
  const tabs: Record<string, TabInfo> = {};
  for (const [old, what] of Object.entries(m.tabs ?? {})) {
    const safe = typeof what === 'string' ? what : workspaceSession(what);
    if (!safe) continue;
    const t = await (typeof safe === 'string' ? api.RestoreTab(safe, null) : api.RestoreTab('', safe)).catch(() => null); // deleted meanwhile
    if (t) (ids[old] = t.id, tabs[t.id] = t);
  }
  const spaces = m.spaces.map((w, i): Workspace => {
    let root = w.root;
    for (const t of L.tabsOf(root)) root = ids[t] ? L.replace(root!, t, ids[t]) : L.isEmpty(t) ? root : L.remove(root, t);
    const focus = w.focus && L.leafOf(root, ids[w.focus] ?? w.focus) ? ids[w.focus] ?? w.focus : L.leaves(root)[0]?.active ?? null;
    return { id: L.newId(), name: w.name || `Workspace ${i + 1}`, root, focus, full: !!w.full && !!root };
  });
  set((s) => ({ tabs: { ...s.tabs, ...tabs }, spaces, space: (spaces[m.at] ?? spaces[0]).id }));
}

// ---- start

const asked: Record<string, number> = {};
/** Loads something again. An answer that a later question has overtaken is dropped. */
async function reload<T>(what: string, load: () => Promise<T>, use: (v: T) => void) {
  const n = (asked[what] = (asked[what] ?? 0) + 1);
  const v = await load().catch(() => undefined);
  if (v !== undefined && n === asked[what]) use(v);
}
const refreshers: Record<string, () => void> = {
  commands: () => window.dispatchEvent(new Event('commands')),
  automation: () => void reload('automation', api.Automation, (automation) => set({ automation })),
  rules: () => void reload('rules', api.RuleSets, (rules) => set((s) => ({ rules, rulesVersion: s.rulesVersion + 1 }))),
};
function refresh(what: string) {
  if (refreshers[what]) refreshers[what]();
  else if (!['servers', 'scripts', 'hosts'].includes(what)) later('state', () => reload('state', api.State, (cfg) => {
    if (cfg.vault.locked && !state.cfg.vault.locked) set({ answers: {}, runs: [], prints: [], deliveries: [], popup: null, dialog: null, broadcast: [] });
    set({ cfg: edits.length ? { ...cfg, settings: state.cfg.settings } : cfg });
  }), 30);
}

export async function boot() {
  try {
    await connect();
    const [cfg, rules, saved, open] = await Promise.all([api.State(), api.RuleSets(), api.UIState('window'), api.UIState('open')]);
    const w = (saved ?? {}) as { look?: Look; panels?: Panels };
    for (const c of (w.look?.custom ?? []) as (CustomTheme & { colours?: CustomTheme['colors'] })[]) c.colors ??= c.colours ?? {}; // the name in the first versions
    on('tab', (t) => {
      if (!state.tabs[t.id]) return;
      const over = t.state === 'closed' && t.ended && state.tabs[t.id].state !== 'closed';
      set((s) => ({ tabs: { ...s.tabs, [t.id]: t }, broadcast: t.state !== 'open' || s.tabs[t.id].generation !== t.generation || (guarded(t) && !guarded(s.tabs[t.id])) ? cut(s.broadcast, t.id) : s.broadcast }));
      // A shell that was left with "exit" has nothing more to show.
      const how = state.cfg.settings.onEnd;
      if (over && (how === 'close' || (how !== 'stay' && t.session.protocol === 'local'))) closeTab(t.id, true);
    });
    on('opened', (t) => place(t));
    on('closed', dropTab);
    on('ask', (a) => set((s) => ({ asks: [...s.asks, a] })));
    on('answered', (id) => set((s) => ({ asks: s.asks.filter((a) => a.id !== id) })));
    on('changed', refresh);
    on('notice', (n) => toast((n.tab && n.tab !== focused(state)?.id && state.tabs[n.tab] ? `${state.tabs[n.tab].session.name}: ` : '') + n.text));
    on('run', (r) => set((s) => {
      const old = s.runs.find((x) => x.id === r.id);
      if (!old) return { runs: [r, ...s.runs].slice(0, 40) };
      return { runs: s.runs.map((x) => (x === old ? { ...r, add: (old.add + r.add).slice(-4e6) } : x)) };
    }));
    on('answer', (a) => set((s) => ({ answers: { ...s.answers, [a.request]: a } })));
    on('print', (x) => printed(x.script, x.text));
    on('trigger', (t) => {
      if (focused(state)?.id !== t.tab) set((s) => ({ alert: { ...s.alert, [t.tab]: true } }));
      if (t.action === 'notify') toast(`${state.tabs[t.tab]?.session.name ?? ''}: ${t.text || t.line}`);
    });
    on('job', (j) => {
      recordJob(j);
      set((s) => ({ jobs: j.state === 'running' ? [...s.jobs.filter((x) => x.id !== j.id), j] : s.jobs.filter((x) => x.id !== j.id) }));
      if (j.state !== 'running' && j.kind === 'transfer') set((s) => ({ history: [j, ...s.history].slice(0, 50) }));
      if (j.state === 'failed' && j.kind !== 'config') // its dialog says so
        toast(`${j.name}: ${j.error}`, true);
      if (j.state === 'done' && j.kind === 'transfer') toast(j.result || `${j.name}: done`);
    });
    set((s) => ({ ready: true, cfg, rules, look: { ...s.look, ...w.look }, panels: { ...s.panels, ...w.panels, locked: true } }));
    refresh('automation');
    if (cfg.tabs?.length) for (const t of cfg.tabs) place(t);
    else if (open && cfg.settings.restoreTabs) await restore(open as Memory).catch((e) => toast(`Could not open what was open last time: ${e.message}`, true));
    let was = JSON.stringify(open ?? null);
    subscribe(() => later('open', () => {
      const now = JSON.stringify(remember(state));
      if (now !== was) {
        was = now;
        saveUI('open', JSON.parse(now), () => { if (was === now) was = ''; });
      }
    }));
    for (const p of cfg.problems ?? []) toast(p, true);
    matchMedia('(prefers-color-scheme: light)').addEventListener('change', () => set({}));
  } catch (e) {
    set({ failed: (e as Error).message });
  }
}

/** Keeps what scripts print, and says so while the script window is closed. */
function printed(script: string, text: string) {
  const had = state.prints.length;
  set((s) => ({ prints: [...s.prints, ...text.replace(/\n$/, '').split('\n')].slice(-2000) }));
  if (!had && state.dialog?.kind !== 'scripts') toast(`${script} printed something. It is in the script window.`);
}
