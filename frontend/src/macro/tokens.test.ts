import { execFileSync } from 'node:child_process';
import { expect, test } from 'vitest';
import { parse } from '../regex/pieces';
import { readAsk, readFor, readIf, readWait, tokenise, tokenLabel, writeAsk, writeFor, writeIf, writeWait } from './tokens';

const root = new URL('../../../', import.meta.url).pathname;
const list: string[] = JSON.parse(execFileSync('go', ['run', './internal/keywords/dump', 'macros'], { cwd: root }).toString());
const words = (s: string) => tokenise(s).map((t) => (t.kind === 'text' ? t.src : `[${tokenLabel(t, (p) => p)}]`)).join('');

test('built-in buttons and help examples survive unchanged', () => {
  expect(list.length).toBeGreaterThan(100);
  for (const m of list) {
    const tokens = tokenise(m);
    expect(tokens.map((t) => t.src).join('')).toBe(m);
    for (const t of tokens) {
      expect(tokenLabel(t, (p) => p), m).toBeTruthy();
      if (t.kind === 'wait') {
        const w = readWait(t.src);
        expect(readWait(writeWait(w))).toEqual(w);
        expect(() => parse(w.pattern), m).not.toThrow();
      }
      if (t.kind === 'ask') expect(readAsk(writeAsk(readAsk(t.src)))).toEqual(readAsk(t.src));
      if (t.kind === 'if') expect(readIf(writeIf(readIf(t.src)))).toEqual(readIf(t.src));
      if (t.kind === 'for') expect(writeFor(readFor(t.src))).toBe(t.src);
    }
  }
});

test('reads tags', () => {
  expect(words('show run\\r{{wait 5 or continue:a{2}}}\\x03\\p{{sleep:250}}\\.x{{docker}}')).toBe('show run[Enter][Wait 5 s for a{2}][Ctrl+C][Pause 1 s][Pause 250 ms]\\.x{{docker}}');
  expect(words('{{if $port:.}}{{$port}}{{else}}{{end}}{{for p:{{?Ports|1-4}}}}')).toBe('[If port was found][port][Else][End][For each p in Ports]');
  expect(readAsk('{{?!VLAN /\\d+\\/x/|10}}')).toEqual({ label: 'VLAN', pattern: '\\d+/x', secret: true, default: '10', choices: [] });
  expect(writeAsk({ label: 'Mode', pattern: '', secret: false, default: '', choices: ['a', 'b'] })).toBe('{{?Mode|a|b}}');
});
