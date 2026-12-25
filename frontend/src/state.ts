import { useSyncExternalStore } from 'react';
import { api, type AutomationView, type ButtonBar, type RuleSets, type Session, type Settings, type State, type TabInfo, type TerminalOptions } from './api';
import { connect, on, type Answered, type Ask, type Job, type Run } from './bridge';
import * as L from './layout';
import type { CustomTheme, Mode } from './themes';

export interface Workspace { id: string; name: string; root: L.Node | null; focus: string | null; full: boolean }

export interface Look {
  theme: string;
  term: 'follow' | Mode;
  custom: CustomTheme[];
}

export interface Panels { side: boolean; bar: boolean; pane: string | null; sideWidth: number; paneWidth: number; locked: boolean }

export type Dialog =
  | { kind: 'session'; session: Session; folder?: string }
  | { kind: 'buttons'; bar: string; button?: string }
  | { kind: 'rules'; set: string }
  | { kind: 'paste'; tab: string; text: string }
  | { kind: 'palette' }
  | { kind: 'import' }
  | { kind: 'appearance' }
  | { kind: 'scripts'; path?: string }
  | { kind: 'automation'; at?: string }
  | { kind: 'play'; path: string }
  | { kind: 'settings'; page: string };
/** Small questions of the window itself. They lie on top of an open editor. */
export type Popup =
  | { kind: 'confirm'; title: string; text: string; ok: string; danger?: boolean; run: () => void }
  | { kind: 'criticality'; title: string; ids: string[]; value: number; note?: string }
  | { kind: 'unlock'; problem?: string }
  | { kind: 'text'; title: string; label: string; value: string; run: (v: string) => void };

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
  panels: Panels;
  /** The button bar chosen by hand, by tab. */
  barOf: Record<string, string>;
  /** Tabs that want attention: a trigger fired or a bell rang. */
  alert: Record<string, boolean>;
  dialog: Dialog | null;
  popup: Popup | null;
  drag: string | null;
  /** The tab whose output is searched. */
  find: string | null;
  /** Tabs that get the same keys. */
  broadcast: string[];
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
  panels: { side: true, bar: true, pane: null, sideWidth: 214, paneWidth: 300, locked: true },
  barOf: {}, alert: {}, dialog: null, popup: null, drag: null, find: null, broadcast: [], prints: [], automation: null, runs: [], answers: {},
};
const subs = new Set<() => void>();

export const get = () => state;
export function set(p: Partial<AppState> | ((s: AppState) => Partial<AppState>)) {
  const next = typeof p === 'function' ? p(state) : p;
  const saves = next.look || next.panels || next.barOf;
  state = { ...state, ...next };
  subs.forEach((f) => f());
  if (saves && state.ready) later('window', () => api.SetUIState('window', { look: state.look, panels: state.panels }));
}
export const subscribe = (f: () => void) => (subs.add(f), () => void subs.delete(f));
export function useApp<T>(pick: (s: AppState) => T): T {
  return useSyncExternalStore(subscribe, () => pick(state));
}

const timers = new Map<string, number>();
export function later(key: string, fn: () => unknown, ms = 400) {
  window.clearTimeout(timers.get(key));
  timers.set(key, window.setTimeout(fn, ms));
}

export function toast(text: string, bad = false) {
  const id = L.newId();
  set((s) => ({ toasts: [...s.toasts.filter((t) => t.text !== text).slice(-3), { id, text, bad }] }));
  window.setTimeout(() => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })), bad ? 9000 : 4000);
}
/** Runs something and shows its error. */
export async function attempt<T>(p: Promise<T>): Promise<T | undefined> {
  try {
    return await p;
  } catch (e) {
    // Whoever says no to a question knows it.
    if ((e as Error).message !== 'cancelled') toast((e as Error).message, true);
    return undefined;
  }
}

// ---- workspaces

export const spaceOf = (s: AppState) => s.spaces.find((w) => w.id === s.space) ?? s.spaces[0];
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
export function addSpace() {
  const w = space(state.spaces.length + 1);
  set((s) => ({ spaces: [...s.spaces, w], space: w.id }));
}
export function closeSpace(id: string) {
  set((s) => {
    const spaces = s.spaces.filter((w) => w.id !== id);
    if (!spaces.length) spaces.push(space(1));
    return { spaces, space: s.space === id ? spaces[0].id : s.space };
  });
}

/** Shows a tab, by default in a new tile beside the focused one. */
export function place(info: TabInfo, side?: L.Side) {
  set((s) => ({ tabs: { ...s.tabs, [info.id]: info } }));
  setSpace((w) => {
    const at = w.focus ? L.leafOf(w.root, w.focus)?.id ?? null : null;
    const n = L.leaves(w.root).length;
    const how = side ?? (n >= 4 ? 'center' : n % 2 ? 'right' : 'down');
    return { ...w, root: L.add(w.root, info.id, at, how), focus: info.id, full: w.full && how === 'center' };
  });
}

export async function openSession(s: Session | string, side?: L.Side) {
  const info = await attempt(typeof s === 'string' ? api.NewTab(s, null) : api.NewTab('', s));
  if (info) place(info, side);
  return info;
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
    return {
      tabs,
      find: s.find === tab ? null : s.find,
      broadcast: cut(s.broadcast, tab),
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

export function closeTab(tab: string) {
  const t = state.tabs[tab];
  const go = () => {
    dropTab(tab);
    void api.CloseTab(tab);
  };
  if (t && t.state === 'open' && state.cfg.settings.confirmClose) {
    set({ popup: { kind: 'confirm', title: `Close ${t.session.name || 'this session'}?`, text: 'The connection is still open.', ok: 'Close', run: go } });
  } else go();
}

/** Saves a button bar and opens one of its buttons. */
export async function saveAndOpen(bar: ButtonBar, at: number) {
  const b = await attempt(api.SaveBar(bar));
  if (b) set((s) => ({ cfg: { ...s.cfg, bars: (s.cfg.bars ?? []).map((x) => (x.id === b.id ? b : x)) }, dialog: { kind: 'buttons', bar: b.id, button: b.buttons?.at(at)?.id } }));
}

// ---- appearance

export const modeOf = (s: AppState): Mode => {
  const a = s.cfg?.settings.appearance ?? 'dark';
  return a === 'system' ? (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark') : a === 'light' ? 'light' : 'dark';
};
export const termModeOf = (s: AppState): Mode => (s.look.term === 'follow' ? modeOf(s) : s.look.term);
export function saveSettings(p: Partial<Settings>) {
  const settings = { ...state.cfg.settings, ...p };
  set((s) => ({ cfg: { ...s.cfg, settings } }));
  void attempt(api.SaveSettings(settings));
}

export const blank = (protocol = 'ssh'): Session => ({ id: '', name: '', protocol, ssh: { custom: {} }, telnet: {}, serial: {}, local: {}, proxy: {}, terminal: {} as TerminalOptions, highlight: {}, logging: {}, keepAlive: {} });

/** Understands host, user@host:port and protocol://user@host:port. */
export function parseAddress(text: string): Session | null {
  const m = /^(?:(ssh1?|telnets?|rlogin|raw|sftp|ftps?):\/\/)?(?:([^@\s]+)@)?(\[[^\]\s]+\]|[^\s:/@]+|[0-9a-fA-F:]*:[0-9a-fA-F:]*:[0-9a-fA-F:]*)(?::(\d{1,5}))?\/?$/.exec(text.trim());
  if (!m) return null;
  const s = blank(m[1] ?? 'ssh');
  return { ...s, name: m[3].replace(/^\[|\]$/g, ''), host: m[3].replace(/^\[|\]$/g, ''), username: m[2], port: m[4] ? +m[4] : undefined };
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
  automation: () => void reload('automation', api.Automation, (automation) => set({ automation })),
  rules: () => void reload('rules', api.RuleSets, (rules) => set((s) => ({ rules, rulesVersion: s.rulesVersion + 1 }))),
};
function refresh(what: string) {
  if (refreshers[what]) refreshers[what]();
  else if (!['servers', 'scripts', 'hosts'].includes(what)) later('state', () => reload('state', api.State, (cfg) => set({ cfg })), 30);
}

export async function boot() {
  try {
    await connect();
    const [cfg, rules, saved] = await Promise.all([api.State(), api.RuleSets(), api.UIState('window')]);
    const w = (saved ?? {}) as { look?: Look; panels?: Panels };
    on('tab', (t) => set((s) => (s.tabs[t.id] ? { tabs: { ...s.tabs, [t.id]: t } } : {})));
    on('opened', (t) => place(t));
    on('closed', dropTab);
    on('ask', (a) => set((s) => ({ asks: [...s.asks, a] })));
    on('answered', (id) => set((s) => ({ asks: s.asks.filter((a) => a.id !== id) })));
    on('changed', refresh);
    on('notice', (n) => toast(n.text));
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
      set((s) => ({ jobs: j.state === 'running' ? [...s.jobs.filter((x) => x.id !== j.id), j] : s.jobs.filter((x) => x.id !== j.id) }));
      if (j.state !== 'running' && j.kind === 'transfer') set((s) => ({ history: [j, ...s.history].slice(0, 50) }));
      if (j.state === 'failed') toast(`${j.name}: ${j.error}`, true);
      if (j.state === 'done' && j.kind === 'transfer') toast(`${j.name}: done`);
    });
    set((s) => ({ ready: true, cfg, rules, look: { ...s.look, ...w.look }, panels: { ...s.panels, ...w.panels, locked: true } }));
    refresh('automation');
    for (const t of cfg.tabs ?? []) place(t);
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
