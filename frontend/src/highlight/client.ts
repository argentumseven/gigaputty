import type { Rule, Span } from './engine';
import type { Reply, Request } from './worker';

const patience = 700; // ms for one batch
const cacheSize = 6000;

/** A resolved, ordered list of rules as used by some tiles. */
export class RuleList {
  readonly cache = new Map<string, Span[]>();
  /** Rules that took too long and are off until the program restarts. */
  readonly slow = new Set<number>();
  constructor(readonly id: number, public rules: Rule[]) {}

  get(line: string): Span[] | undefined {
    return this.cache.get(line);
  }
  put(line: string, spans: Span[]) {
    if (this.cache.size >= cacheSize) {
      let n = cacheSize / 4;
      for (const k of this.cache.keys()) {
        if (n-- <= 0) break;
        this.cache.delete(k);
      }
    }
    this.cache.set(line, spans);
  }
}

interface Job { id: number; list: RuleList; lines: string[]; done: () => void }

/** Runs the engine in a worker and survives patterns that never finish. */
export class Highlighter {
  private worker!: Worker;
  private nextId = 1;
  private jobs = new Map<number, Job>();
  private lists = new Map<number, RuleList>();
  private timer = 0;
  private probe: { id: number; list: RuleList; line: string; rule: number; rest: Job[] } | null = null;
  onSlow: (rule: Rule) => void = () => {};
  onBad: (rule: Rule, error: string) => void = () => {};

  constructor() {
    this.spawn();
  }

  private spawn() {
    this.worker = new Worker(new URL('./worker.ts', import.meta.url), { type: 'module' });
    this.worker.onmessage = (e: MessageEvent<Reply>) => this.reply(e.data);
    for (const l of this.lists.values()) this.upload(l);
  }

  private send(r: Request) {
    this.worker.postMessage(r);
  }

  private upload(l: RuleList) {
    // A slow rule is replaced by one that matches nothing, to keep the order.
    this.send({ kind: 'rules', set: l.id, rules: l.rules.map((r, i) => (l.slow.has(i) ? { ...r, literal: false, pattern: '(?!)' } : r)) });
  }

  add(rules: Rule[]): RuleList {
    const l = new RuleList(this.nextId++, rules);
    this.lists.set(l.id, l);
    this.upload(l);
    return l;
  }

  remove(l: RuleList) {
    this.lists.delete(l.id);
    this.send({ kind: 'drop', set: l.id });
  }

  /** Paints lines and puts them in the cache of the list. */
  paint(list: RuleList, lines: string[], done: () => void) {
    const job = { id: this.nextId++, list, lines, done };
    this.jobs.set(job.id, job);
    if (this.probe) return; // sent when the slow rule is found
    this.send({ kind: 'paint', id: job.id, set: list.id, lines });
    this.watch();
  }

  private watch() {
    if (!this.timer && this.jobs.size) this.timer = window.setTimeout(() => this.stuck(), patience);
  }

  private reply(r: Reply) {
    if (r.kind === 'bad') {
      const l = this.lists.get(r.set);
      for (const b of r.bad) if (l) this.onBad(l.rules[b.index], b.error);
    } else if (r.kind === 'painted') {
      const job = this.jobs.get(r.id);
      if (!job) return;
      this.jobs.delete(r.id);
      job.lines.forEach((l, i) => job.list.put(l, r.spans[i]));
      window.clearTimeout(this.timer);
      this.timer = 0;
      this.watch();
      job.done();
    } else if (this.probe?.id === r.id) {
      if (r.index < 0) this.resume(null);
      else this.probe.rule = r.index;
    }
  }

  /** A batch did not come back: restart the worker and find the rule. */
  private stuck() {
    this.worker.terminate();
    this.timer = 0;
    const [job] = this.jobs.values();
    this.spawn();
    if (!job) return;
    if (job.lines.length > 1) {
      // Try the lines one by one, so that only the bad one is affected.
      this.jobs.delete(job.id);
      const all = [...this.jobs.values()];
      this.jobs.clear();
      let left = job.lines.length;
      for (const l of job.lines) this.paint(job.list, [l], () => --left === 0 && job.done());
      for (const j of all) this.paint(j.list, j.lines, j.done);
      return;
    }
    this.probe = { id: this.nextId++, list: job.list, line: job.lines[0], rule: -1, rest: [...this.jobs.values()] };
    this.send({ kind: 'time', id: this.probe.id, set: job.list.id, line: job.lines[0] });
    window.setTimeout(() => {
      const p = this.probe;
      if (!p) return;
      this.worker.terminate();
      if (p.rule >= 0) {
        p.list.slow.add(p.rule);
        this.onSlow(p.list.rules[p.rule]);
      }
      this.spawn();
      this.resume(null);
    }, patience);
  }

  private resume(_: null) {
    const p = this.probe;
    this.probe = null;
    this.jobs.clear();
    for (const j of p?.rest ?? []) this.paint(j.list, j.lines, j.done);
  }
}
