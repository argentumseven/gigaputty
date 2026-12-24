import { execFileSync } from 'node:child_process';
import { readFileSync, readdirSync } from 'node:fs';
import { expect, test } from 'vitest';
import { compile, paint, type Rule } from './engine';

// Every sample shipped with the rule sets must look the same here as in the
// engine of the back end.
const root = new URL('../../../', import.meta.url).pathname;
const all: Record<string, Record<string, Rule[]>> = JSON.parse(
  execFileSync('go', ['run', './internal/keywords/dump'], { cwd: root, maxBuffer: 1 << 28 }).toString(),
);
const dir = root + 'internal/keywords/testdata/';

test('all rules compile', () => {
  for (const [id, levels] of Object.entries(all)) expect(compile(levels[5]).bad.map((b) => [levels[5][b.index].id, b.error]), id).toEqual([]);
});

test.each(readdirSync(dir).filter((f) => f.endsWith('.json')))('%s', (file) => {
  const id = file.replace('.json', '');
  const samples: [string, Record<string, string | null>][] = JSON.parse(readFileSync(dir + file, 'utf8'));
  const rules = all[id][5];
  const { ok } = compile(rules);
  const low = [1, 2, 3, 4].map((l) => compile(all[id][l]).ok);
  const wrong: string[] = [];
  const colour = (spans: [number, number, number][], i: number) => {
    const s = spans.find((x) => x[0] <= i && i < x[1]);
    return s ? rules[s[2]].color : undefined;
  };
  for (const [line, want] of samples) {
    const spans = paint(ok, line);
    for (const [part, c] of Object.entries(want)) {
      const at = line.indexOf(part);
      for (let i = at; i < at + part.length; i++) {
        const got = colour(spans, i);
        // null means neither good nor bad.
        if (c !== null ? got !== c : (got === 'bad' || got === 'good') && part[0] !== ' ') {
          wrong.push(`${line} | ${part}: ${got}, not ${c}`);
          break;
        }
      }
    }
    // A lower thoroughness hides colours but never changes one.
    for (const l of low) for (const [s, e, r] of paint(l, line)) for (let i = s; i < e; i++) if (colour(spans, i) !== rules[r].color) wrong.push(`${line} | step changes ${line.slice(s, e)}`);
  }
  expect(wrong).toEqual([]);
});
