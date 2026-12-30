import { Unicode11Addon } from '@xterm/addon-unicode11';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { WebglAddon } from '@xterm/addon-webgl';
import { Terminal, type IMarker } from '@xterm/xterm';
import { api, type RuleSet, type TabInfo } from './api';
import { clipboard, copy, on, openURL } from './bridge';
import { Highlighter, type RuleList } from './highlight/client';
import type { Rule } from './highlight/engine';
import { Painter, parseColor, type Look } from './highlight/painter';
import { guarded, get, set, subscribe, termModeOf, toast, type AppState, focused, targets, destinations, unchanged, startDeliveries, type Delivery } from './state';
import { fontStack, loadFont } from './fonts';
import { CompletedWrites } from './output';
import { clean, pastePayload } from './clean';
import { xtermTheme } from './themes';

export const engine = new Highlighter();
engine.onSlow = (r) => toast(`The rule "${r.name || r.id}" takes too long and is off for now.`, true);
engine.onBad = (r, e) => toast(`The rule "${r.name || r.id}" does not work: ${e}`, true);

// ---- which rules apply to a tab

export interface Active extends RuleSet { detected?: boolean }

/** The rule sets of a tab, the strongest first. */
export function stackOf(s: AppState, t: TabInfo): Active[] {
  const g = s.cfg.settings.highlight;
  const o = t.session.highlight;
  const mode = o.mode || g.mode || 'auto';
  if (mode === 'off') return [];
  const own = (o.sets ?? g.sets ?? []) as Active[];
  if (mode === 'sets' || !t.detected || own.some((x) => x.id === t.detected)) return own;
  return [{ id: t.detected, level: o.level || g.level || 3, detected: true }, ...own];
}

const lists = new Map<string, Promise<RuleList>>();
let version = -1;
function rulesFor(s: AppState, stack: Active[]): Promise<RuleList> {
  if (version !== s.rulesVersion) {
    version = s.rulesVersion;
    for (const l of lists.values()) void l.then((x) => engine.remove(x));
    lists.clear();
  }
  const refs = stack.filter((r) => !r.off).map((r) => ({ id: r.id, level: r.level || 3 }));
  const key = JSON.stringify(refs);
  let l = lists.get(key);
  if (!l) lists.set(key, (l = api.Rules(refs).then((rules) => engine.add((rules ?? []) as Rule[]))));
  return l;
}

function looksOf(s: AppState, rules: Rule[]): Look[] {
  const mode = termModeOf(s);
  const color = (c?: string) => (c ? parseColor(s.rules.palette?.find((p) => p.name === c)?.[mode] ?? c) : undefined);
  return rules.map((r) => ({ fg: color(r.color), bg: color(r.background), bold: !!r.style?.includes('bold'), underline: !!r.style?.includes('underline'), reverse: !!r.style?.includes('reverse') }));
}

// ---- terminals

const all = new Map<string, Term>();
export const termOf = (tab: string) => all.get(tab);

export class Term {
  readonly term: Terminal;
  readonly el = document.createElement('div');
  readonly search = new SearchAddon();
  readonly painter: Painter;
  private fitter = new FitAddon();
  private webgl: WebglAddon | null = null;
  private started = false;
  private queue = '';
  private queuedFor = 0;
  private busy = false;
  private completed = new CompletedWrites((n) => void api.Ack(this.tab, n).catch(() => {}));
  private lookKey = '';
  private rulesKey = '';
  /** Color counts of what is on screen, for the pane. */
  counts = new Map<string, number>();
  onCounts: (() => void) | null = null;
  private list: RuleList | null = null;

  constructor(readonly tab: string) {
    const s = get();
    const o = s.tabs[tab].terminal;
    this.el.style.cssText = 'position:absolute;inset:0';
    this.term = new Terminal({
      allowProposedApi: true, scrollback: o.scrollback ?? 20000, fontFamily: fontStack(o.fontFamily), letterSpacing: o.letterSpacing ?? 0, fontSize: o.fontSize ?? 13,
      lineHeight: o.lineHeight ?? 1.15, cursorStyle: (o.cursorStyle as 'block') ?? 'block', cursorBlink: o.cursorBlink !== 'off', macOptionIsMeta: true, drawBoldTextInBrightColors: true,
      wordSeparator: s.cfg.settings.wordChars, convertEol: o.implicitCr === 'on', rightClickSelectsWord: false,
    });
    this.term.loadAddon(this.fitter);
    this.term.loadAddon(this.search);
    this.term.loadAddon(new Unicode11Addon());
    this.term.unicode.activeVersion = '11';
    this.term.loadAddon(new WebLinksAddon((e, url) => (e.ctrlKey || e.metaKey ? openURL(url) : toast('Hold Ctrl and click to open the link'))));
    this.painter = new Painter(this.term, engine);
    this.painter.onPainted = () => this.count();
    this.term.onData((d) => this.typed(d));
    this.term.onBinary((d) => this.input(d));
    this.term.onWriteParsed(() => this.painter.update());
    this.term.onRender(() => this.painter.schedule());
    this.term.onResize(({ cols, rows }) => void api.Resize(tab, cols, rows));
    this.term.onBell(() => this.bell());
    this.term.onSelectionChange(() => {
      if (get().cfg.settings.copyOnSelect && this.term.hasSelection()) void copy(this.term.getSelection());
    });
    all.set(tab, this);
  }

  /** Puts the terminal on screen and connects it the first time. */
  attach(box: HTMLElement) {
    box.append(this.el);
    if (!this.term.element) {
      this.term.open(this.el);
      this.apply(get());
    }
    if (!this.webgl) {
      try {
        const g = new WebglAddon();
        g.onContextLoss(() => {
          g.dispose();
          this.webgl = null;
        });
        this.term.loadAddon(g);
        this.webgl = g;
      } catch {
        this.webgl = null; // the slower renderer works everywhere
      }
    }
    this.fit();
  }

  detach() {
    this.webgl?.dispose();
    this.webgl = null;
    this.el.remove();
  }

  fit() {
    const box = this.el.parentElement;
    if (!box || box.clientWidth < 40 || box.clientHeight < 20) return;
    const d = this.fitter.proposeDimensions();
    if (!d || !d.cols || !d.rows) return;
    if (d.cols !== this.term.cols) this.painter.reset();
    this.fitter.fit();
    if (!this.started) {
      this.started = true;
      if (get().tabs[this.tab]?.state === 'new') this.start();
    }
    this.painter.schedule();
  }

  start() {
    void api.Start(this.tab, this.term.cols, this.term.rows).catch((e) => toast(e.message, true));
  }

  dispose() {
    all.delete(this.tab);
    this.webgl?.dispose();
    this.webgl = null;
    this.term.dispose();
    this.el.remove();
  }

  /** Keys can go to several tabs. What the terminal answers by itself, and the mouse, stays here. */
  private typed(d: string) {
    // Enter in a session that has ended connects it again.
    if (get().tabs[this.tab]?.state === 'closed') return d === '\r' ? this.start() : undefined;
    if (/^\x1b(\[[?>=]?[\d;]*\$?[cnRy]|\[[IO]|\[M|\[<|\]|P)/.test(d)) this.input(d);
    else for (const id of targets(this.tab)) {
      if (d.includes('\r')) all.get(id)?.mark();
      all.get(id)?.input(d);
    }
  }

  private marks: IMarker[] = [];
  /** Remembers the line in which something was sent. A pager that goes on is no new command. */
  mark() {
    const b = this.term.buffer.active;
    if (b.type !== 'normal' || /--\s*more\s*--/i.test(b.getLine(b.baseY + b.cursorY)?.translateToString(true) ?? '')) return;
    const m = this.term.registerMarker(0);
    if (m) this.marks = [...this.marks.filter((x) => !x.isDisposed && x.line !== m.line), m];
    if (this.marks.length > 40) this.marks.shift()!.dispose();
  }
  /** What came after the last line that was sent and had an answer, without the line that is typed in now. */
  lastOutput(): { title: string; text: string } | null {
    const b = this.term.buffer.normal;
    let end = b.baseY + b.cursorY;
    while (end > 0 && b.getLine(end)?.isWrapped) end--;
    const read = (from: number, to: number) => {
      let out = '';
      for (let y = from; y < to; y++) {
        const wraps = y + 1 < to && b.getLine(y + 1)?.isWrapped;
        out += (b.getLine(y)?.translateToString(!wraps) ?? '') + (wraps ? '' : '\n');
      }
      return out;
    };
    for (const m of this.marks.toReversed()) {
      if (m.isDisposed || m.line < 0 || m.line >= end) continue;
      let from = m.line;
      let first = m.line;
      while (first > 0 && b.getLine(first)?.isWrapped) first--;
      do from++; while (from < end && b.getLine(from)?.isWrapped);
      const text = read(from, end);
      if (text.trim()) return { title: read(first, from).trim().replace(/^\S*?[#>$%]\s*(?=\S)/, '').slice(0, 60) || 'the last output', text };
      end = first;
    }
    return null;
  }

  private shown: { dispose(): void }[] = [];
  /** Count completed logical lines, excluding the unfinished command. */
  showLine(rowsBack: number | null): boolean {
    for (const d of this.shown.splice(0)) d.dispose();
    const b = this.term.buffer.active;
    if (!rowsBack || b.type !== 'normal') return false;
    let cursor = b.baseY + b.cursorY;
    while (cursor > 0 && b.getLine(cursor)?.isWrapped) cursor--;
    for (let end = cursor - 1; end >= 0; end--) {
      let y = end;
      while (y > 0 && b.getLine(y)?.isWrapped) y--;
      if (--rowsBack === 0) {
        this.term.scrollToLine(Math.max(0, y - 3));
        for (let k = y; k <= end; k++) {
          const m = this.term.registerMarker(k - b.baseY - b.cursorY);
          const d = m && this.term.registerDecoration({ marker: m, width: this.term.cols, layer: 'bottom', backgroundColor: this.shade });
          if (m) this.shown.push(m);
          if (d) this.shown.push(d);
        }
        return true;
      }
      end = y;
    }
    return false;
  }
  /** A background for a line that is shown, between that of the terminal and the one of a selection. */
  private get shade() {
    const [r, g, b] = (this.term.options.theme?.background ?? '#000000').match(/[\da-f]{2}/gi)!.map((h) => parseInt(h, 16));
    const to = (r * 3 + g * 6 + b) / 10 > 128 ? 0 : 255;
    return '#' + [r, g, b].map((c) => Math.round(c + (to - c) * 0.2).toString(16).padStart(2, '0')).join('');
  }

  private still = 0;
  /** Looks whether anything still comes, for the ones that wait for the end of a long command. */
  private heard() {
    window.clearTimeout(this.still);
    if (get().quiet.includes(this.tab)) this.still = window.setTimeout(() => silence(this.tab), quietFor * 1000);
  }
  listen() {
    this.heard();
  }
  /** Keys go out one call at a time, so that they arrive in order. */
  input(data: string) {
    const generation = get().tabs[this.tab]?.generation;
    if (!generation) return;
    if (this.queuedFor !== generation) this.queue = '';
    this.queuedFor = generation;
    this.queue += data;
    if (!this.busy) void this.flush();
  }
  private async flush() {
    this.busy = true;
    while (this.queue) {
      const d = this.queue;
      this.queue = '';
      try {
        await api.InputAt(this.tab, this.queuedFor, d);
      } catch {
        // Typing into a closed connection is no error worth showing.
      }
    }
    this.busy = false;
  }

  write(n: number, data: string) {
    const bin = atob(data);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    this.heard();
    this.completed.write(this.term, bytes, n);
  }

  private bell() {
    const style = get().cfg.settings.bellStyle;
    if (style === 'visual') {
      this.el.animate([{ filter: 'brightness(1.6)' }, { filter: 'none' }], 160);
    } else if (style === 'sound') {
      const c = new AudioContext();
      const o = c.createOscillator();
      o.connect(c.destination);
      o.start();
      o.stop(c.currentTime + 0.08);
      o.onended = () => void c.close();
    }
  }

  /** Follows theme, font and rules. */
  apply(s: AppState) {
    const t = s.tabs[this.tab];
    if (!t) return;
    const mode = termModeOf(s);
    const look = JSON.stringify([s.look.theme, s.look.custom.find((c) => c.id === s.look.theme), mode, t.terminal]);
    if (look !== this.lookKey) {
      this.lookKey = look;
      this.term.options.theme = xtermTheme(s.look.theme, s.look.custom, mode);
      this.term.options.fontSize = t.terminal.fontSize || 13;
      this.term.options.lineHeight = t.terminal.lineHeight || 1.15;
      this.term.options.letterSpacing = t.terminal.letterSpacing || 0;
      this.term.options.cursorBlink = t.terminal.cursorBlink !== 'off';
      this.term.options.cursorStyle = (t.terminal.cursorStyle as 'block') || 'block';
      this.term.options.scrollback = t.terminal.scrollback || 20000;
      // A font is measured when it is set, so it has to be there by then.
      void loadFont(t.terminal.fontFamily).then(() => {
        if (this.lookKey !== look) return;
        this.term.options.fontFamily = fontStack(t.terminal.fontFamily);
        this.webgl?.clearTextureAtlas();
        if (this.term.element) requestAnimationFrame(() => this.fit());
      });
      if (this.term.element) requestAnimationFrame(() => this.fit());
    }
    const stack = stackOf(s, t);
    const key = JSON.stringify([stack, s.rulesVersion, mode, s.cfg.settings.overAnsi]);
    if (key !== this.rulesKey) {
      this.rulesKey = key;
      void rulesFor(s, stack).then((l) => {
        if (this.rulesKey !== key) return;
        this.list = l;
        this.painter.overAnsi = get().cfg.settings.overAnsi;
        this.painter.use(l, looksOf(get(), l.rules));
      });
    }
  }

  private count() {
    if (!this.onCounts) return;
    const b = this.term.buffer.active;
    const n = new Map<string, number>();
    for (let y = b.viewportY; y < b.viewportY + this.term.rows; y++) {
      const l = b.getLine(y);
      if (!l || l.isWrapped) continue;
      let text = l.translateToString(!b.getLine(y + 1)?.isWrapped);
      for (let k = y + 1; b.getLine(k)?.isWrapped; k++) text += b.getLine(k)!.translateToString(!b.getLine(k + 1)?.isWrapped);
      for (const [, , r] of this.list?.get(text) ?? []) {
        const c = this.list!.rules[r].color;
        if (c) n.set(c, (n.get(c) ?? 0) + 1);
      }
    }
    this.counts = n;
    this.onCounts();
  }
  watchCounts(fn: (() => void) | null) {
    this.onCounts = fn;
    if (fn) this.count();
  }

  /** The last lines on screen, as samples for the pattern editor. */
  lastLines(n: number): string[] {
    const b = this.term.buffer.active;
    const out: string[] = [];
    for (let y = b.baseY + b.cursorY; y >= 0 && out.length < n; y--) {
      const l = b.getLine(y);
      if (!l || l.isWrapped) continue;
      let text = l.translateToString(!b.getLine(y + 1)?.isWrapped);
      for (let k = y + 1; b.getLine(k)?.isWrapped; k++) text += b.getLine(k)!.translateToString(!b.getLine(k + 1)?.isWrapped);
      if (text.trim() || out.length) out.unshift(text);
    }
    return out;
  }

  copy() {
    if (this.term.hasSelection()) void copy(this.term.getSelection());
  }
  /** The whole output that is kept. */
  everything(): string {
    const b = this.term.buffer.active;
    let out = '';
    for (let y = 0; y < b.length; y++) {
      const wraps = b.getLine(y + 1)?.isWrapped;
      out += (b.getLine(y)?.translateToString(!wraps) ?? '') + (wraps ? '' : '\n');
    }
    return out.trimEnd() + '\n';
  }
  /** Pastes a text, or the clipboard. What deserves a look is shown first. */
  async paste(text?: string, { preview = false, insertOnly = false } = {}) {
    const to = insertOnly ? [this.tab] : targets(this.tab), snapshot = destinations(to);
    const t = text ?? (await clipboard().catch(() => ''));
    if (!t) return text === undefined && preview ? toast('The clipboard holds no text.') : undefined;
    if (!unchanged(snapshot)) return toast('A destination changed. Review the connections and try again.', true);
    const enter = !insertOnly && get().cfg.settings.pasteEnter;
    if (preview || to.length > 1 || needsLook(t, to, enter)) set({ dialog: { kind: 'paste', tab: this.tab, text: t, destinations: snapshot, enter } });
    else pasteTo(snapshot, t, enter);
  }
}

/** Whether a text is shown before it goes to these tabs. This goes by what can be known, never by what a text may mean. */
export function needsLook(t: string, to: string[], enter: boolean): boolean {
  const s = get();
  const guard = s.cfg.settings.pasteGuard;
  const c = clean(t);
  if (guard === 'always' || c.controls || c.hidden) return true;
  // A line break runs what is before it.
  const hasBreak = c.text.includes('\n');
  return (hasBreak && guard !== 'production') || ((enter || hasBreak) && to.some((x) => guarded(s.tabs[x])));
}

let nextOperation = 0;
function prepareTargets(to: Record<string, number>, t: string, track: boolean, retry?: string, macro?: string) {
  const rows: Delivery[] = Object.entries(to).map(([tab, generation]) => {
    const target = get().tabs[tab];
    return { tab, generation, macro, key: 'send-' + ++nextOperation, name: (target.session.name || tab) + ' · ' + target.endpoint, text: target.private ? undefined : t };
  });
  if (track) {
    startDeliveries(rows, retry);
    const keys = new Set(rows.map((r) => r.key));
    window.setTimeout(() => set((s) => ({ deliveries: s.deliveries.map((r) => keys.has(r.key) ? { ...r, text: undefined } : r) })), 300000);
  }
  return rows;
}

export function macroTo(to: Record<string, number>, name: string, text: string, selection: string, retry?: string) {
  if (!unchanged(to)) return toast('A connection changed. Review the targets before sending again.', true);
  const track = !!retry || Object.keys(to).length > 1;
  const rows = prepareTargets(to, text, track, retry, name || 'Macro');
  for (const { tab } of rows) all.get(tab)?.mark();
  const targets = rows.map(({ tab, generation, key }) => ({ tab, generation, guarded: guarded(get().tabs[tab]), operation: track ? key : '' }));
  void api.RunMacroAt(targets, name, text, selection).catch((e) => {
    const keys = new Set(rows.map((r) => r.key));
    if (track) set((s) => ({ deliveries: s.deliveries.map((d) => keys.has(d.key) ? { ...d, error: e.message } : d) }));
    else toast(e.message, true);
  });
}

/** Paste into the reviewed terminals, each in the way its program wants it. */
export function pasteTo(to: Record<string, number>, text: string, enter: boolean, pace = '', retry?: string) {
  if (!unchanged(to)) return toast('A connection changed. Review the targets before sending again.', true);
  const { body: t, submit } = pastePayload(text, enter);
  if (!t) return;
  const track = !!retry || Object.keys(to).length > 1;
  const rows = prepareTargets(to, t, track, retry);
  for (const r of rows) {
    if (submit || t.includes('\n')) all.get(r.tab)?.mark();
    void api.PasteInputAt(r.tab, r.generation, t, all.get(r.tab)?.term.modes.bracketedPasteMode ?? false, submit, pace, track ? r.key : '').catch((e) => {
      if (track) set((s) => ({ deliveries: s.deliveries.map((d) => d.key === r.key ? { ...d, error: e.message } : d) }));
      else toast(e.message, true);
    });
  }
}

const quietFor = 10;
/** Says once when a session has sent nothing for a while. It cannot know whether the command has ended. */
export function tellWhenQuiet(tab: string) {
  const on = !get().quiet.includes(tab);
  set((s) => ({ quiet: on ? [...s.quiet, tab] : s.quiet.filter((x) => x !== tab) }));
  if (on) toast(`You are told when nothing has come for ${quietFor} s.`);
  all.get(tab)?.listen();
}
function silence(tab: string) {
  const s = get();
  const t = s.tabs[tab];
  if (!t || !s.quiet.includes(tab)) return;
  set({ quiet: s.quiet.filter((x) => x !== tab), alert: focused(s)?.id === tab ? s.alert : { ...s.alert, [tab]: true } });
  toast(`${t.session.name || t.session.host} has been silent for ${quietFor} s.`);
}

on('purged', (id) => { const term = all.get(id)?.term; term?.reset(); term?.clear(); });
on('out', (o) => all.get(o.tab)?.write(o.n, o.data));

// Every change of the state can matter to any terminal.
subscribe(() => {
  const s = get();
  for (const [id, t] of all) {
    if (s.tabs[id]) t.apply(s);
    else t.dispose();
  }
});
