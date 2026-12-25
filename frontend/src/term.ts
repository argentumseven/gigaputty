import { Unicode11Addon } from '@xterm/addon-unicode11';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { WebglAddon } from '@xterm/addon-webgl';
import { Terminal } from '@xterm/xterm';
import { api, type RuleSet, type TabInfo } from './api';
import { clipboard, copy, on, openURL } from './bridge';
import { Highlighter, type RuleList } from './highlight/client';
import type { Rule } from './highlight/engine';
import { Painter, parseColour, type Look } from './highlight/painter';
import { get, set, subscribe, termModeOf, toast, type AppState, targets } from './state';
import { fontStack, loadFont } from './fonts';
import { clean, risksOf } from './risk';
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
  const colour = (c?: string) => (c ? parseColour(s.rules.palette?.find((p) => p.name === c)?.[mode] ?? c) : undefined);
  return rules.map((r) => ({ fg: colour(r.color), bg: colour(r.background), bold: !!r.style?.includes('bold'), underline: !!r.style?.includes('underline'), reverse: !!r.style?.includes('reverse') }));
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
  private busy = false;
  private ackN = 0;
  private lookKey = '';
  private rulesKey = '';
  /** Colour counts of what is on screen, for the pane. */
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
    else for (const id of targets(this.tab)) all.get(id)?.input(d);
  }
  /** Keys go out one call at a time, so that they arrive in order. */
  input(data: string) {
    this.queue += data;
    if (!this.busy) void this.flush();
  }
  private async flush() {
    this.busy = true;
    while (this.queue) {
      const d = this.queue;
      this.queue = '';
      try {
        await api.Input(this.tab, d);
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
    this.term.write(bytes, () => {
      this.ackN = n;
      queueMicrotask(() => {
        if (this.ackN === n) void api.Ack(this.tab, n).catch(() => {});
      });
    });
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
  async paste(text?: string, look = false) {
    const t = text ?? (await clipboard().catch(() => ''));
    if (!t) return text === undefined && look ? toast('The clipboard holds no text.') : undefined;
    const to = targets(this.tab);
    if (look || needsLook(t, to)) set({ dialog: { kind: 'paste', tab: this.tab, text: t } });
    else pasteTo(to, t);
  }
}

/** Whether a text is shown before it goes to these tabs. */
export function needsLook(t: string, to: string[]): boolean {
  const s = get();
  const guard = s.cfg.settings.pasteGuard;
  const c = clean(t);
  if (guard === 'always' || c.controls || c.hidden) return true;
  const enters = /\n/.test(c.text);
  if (enters && to.some((x) => s.tabs[x]?.session.production)) return true;
  return guard !== 'never' && (/\n./.test(c.text.trimEnd()) || (enters && risksOf(c.text).length > 0));
}

/** Pastes into several terminals, each in the way its program wants it. */
export function pasteTo(tabs: string[], text: string) {
  const t = clean(text).text;
  for (const id of tabs) void api.Paste(id, t, all.get(id)?.term.modes.bracketedPasteMode ?? false).catch((e) => toast(e.message, true));
}

on('out', (o) => all.get(o.tab)?.write(o.n, o.data));

// Every change of the state can matter to any terminal.
subscribe(() => {
  const s = get();
  for (const [id, t] of all) {
    if (s.tabs[id]) t.apply(s);
    else t.dispose();
  }
});
