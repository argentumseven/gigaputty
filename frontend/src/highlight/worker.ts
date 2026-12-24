import { compile, paint, type Compiled, type Rule, type Span } from './engine';

export type Request =
  | { kind: 'rules'; set: number; rules: Rule[] }
  | { kind: 'drop'; set: number }
  | { kind: 'paint'; id: number; set: number; lines: string[] }
  | { kind: 'time'; id: number; set: number; line: string };

export type Reply =
  | { kind: 'bad'; set: number; bad: { index: number; error: string }[] }
  | { kind: 'painted'; id: number; spans: Span[][] }
  | { kind: 'rule'; id: number; index: number };

const sets = new Map<number, Compiled[]>();
const send = (r: Reply) => postMessage(r);

onmessage = (e: MessageEvent<Request>) => {
  const m = e.data;
  switch (m.kind) {
    case 'rules': {
      const { ok, bad } = compile(m.rules);
      sets.set(m.set, ok);
      if (bad.length) send({ kind: 'bad', set: m.set, bad });
      break;
    }
    case 'drop':
      sets.delete(m.set);
      break;
    case 'paint':
      send({ kind: 'painted', id: m.id, spans: m.lines.map((l) => paint(sets.get(m.set) ?? [], l)) });
      break;
    case 'time':
      // Announces each rule before running it. The one that never gets past
      // its announcement is too slow.
      for (const r of sets.get(m.set) ?? []) {
        send({ kind: 'rule', id: m.id, index: r.index });
        paint([r], m.line);
      }
      send({ kind: 'rule', id: m.id, index: -1 });
  }
};
