// The way to the back end: Wails in the real window, HTTP and a web socket
// when the development server shows the window in a browser.
import type { Rule } from './api';

interface Wails {
  go?: { app: { App: Record<string, (...args: unknown[]) => Promise<unknown>> } };
  runtime?: {
    EventsOn(name: string, fn: (data: unknown) => void): () => void;
    ClipboardSetText(text: string): Promise<boolean>;
    ClipboardGetText(): Promise<string>;
    BrowserOpenURL(url: string): void;
  };
}
const wails = window as unknown as Wails;
const token = new URLSearchParams(location.hash.slice(1)).get('token') ?? '';

export interface Ask { id: string; tab: string; kind: string; question: any }
export interface Job { operation?: string; submitted?: number; delivery?: string; id: string; tab: string; name: string; kind: string; state: 'running' | 'done' | 'failed' | 'stopped'; error?: string; result?: string; file?: string; done?: number; size?: number; start: string }
/** Something that another tool does. The events carry new output, the state all of it. */
export interface Run { id: string; link: string; key: string; name: string; state: string; note: string; add: string; start: string; end?: string; /** Its number on the server. */ remote?: string }
export interface Answered { request: string; name: string; answer: import('./api').Answer | null; error?: string }
export interface Events {
  run: Run;
  answer: Answered;
  activity: import('./api').Activity;
  out: { tab: string; n: number; data: string };
  tab: import('./api').TabInfo;
  opened: import('./api').TabInfo;
  closed: string;
  purged: string;
  ask: Ask;
  answered: string;
  job: Job;
  changed: string;
  notice: { tab: string; text: string };
  /** What to do with the security key while one makes a new key. */
  hint: string;
  trigger: { tab: string; name: string; action: string; text: string; line: string };
  print: { tab: string; script: string; text: string };
  server: import('./api').ServeEvent;
  dialog: { id: string; kind: string; title: string; name: string };
  url: string;
}
export type { Rule };

const listeners = new Map<string, Set<(data: any) => void>>();
const emit = (event: string, data: unknown) => listeners.get(event)?.forEach((f) => f(data));

export function on<K extends keyof Events>(event: K, fn: (data: Events[K]) => void): () => void {
  let set = listeners.get(event);
  if (!set) {
    listeners.set(event, (set = new Set()));
    wails.runtime?.EventsOn(event, (d) => emit(event, d));
  }
  set.add(fn);
  return () => void set.delete(fn);
}

export async function call<T>(method: string, args: unknown[]): Promise<T> {
  if (wails.go) {
    try {
      return (await wails.go.app.App[method](...args)) as T;
    } catch (e) {
      throw new Error(String((e as Error)?.message ?? e));
    }
  }
  const r = await fetch('/rpc', { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: JSON.stringify({ method, args }) });
  if (!r.ok) throw new Error((await r.text()).trim());
  const { result, error } = (await r.json()) as { result: T; error?: string };
  if (error) throw new Error(error);
  return result;
}

/** Resolves when events can be received. */
export function connect(): Promise<void> {
  if (wails.go) return Promise.resolve();
  return new Promise((ok, fail) => {
    const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/events?token=${token}`);
    ws.onopen = () => ok();
    ws.onerror = () => fail(new Error('The development server does not answer.'));
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data);
      emit(m.event, m.data);
    };
    ws.onclose = () => emit('notice', { tab: '', text: 'Connection to the development server lost. Reload the page.' });
    // The system's file dialogs do not exist here.
    on('dialog', async (d) => {
      const answer = d.kind === 'clipboard' ? await navigator.clipboard.readText().catch(() => '') : window.prompt(d.title || d.kind, d.name);
      void call('dialog', [d.id, answer ? answer.split(',').map((s) => s.trim()) : []]);
    });
    on('url', (u) => window.open(u, '_blank', 'noopener'));
  });
}

export const copy = (text: string) => (wails.runtime ? wails.runtime.ClipboardSetText(text).then(() => {}) : navigator.clipboard.writeText(text));
export const clipboard = () => (wails.runtime ? wails.runtime.ClipboardGetText() : navigator.clipboard.readText());
export const openURL = (url: string) => {
  if (!/^https?:\/\//i.test(url)) return;
  if (wails.runtime) wails.runtime.BrowserOpenURL(url);
  else window.open(url, '_blank', 'noopener');
};

/** A size, as people read it. */
export const bytes = (n: number) => (n < 1024 ? `${n} B` : n < 1024 ** 2 ? `${(n / 1024).toFixed(0)} KB` : n < 1024 ** 3 ? `${(n / 1024 ** 2).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(1)} GB`);

/** A day and a time, short enough for a column. */
export const when = (ms: number) => {
  if (!ms) return '';
  const d = new Date(ms);
  const day = d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', ...(d.getFullYear() !== new Date().getFullYear() && { year: 'numeric' }) });
  return `${day} ${d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', hour12: false })}`;
};
