import { readdirSync, readFileSync } from 'node:fs';
import { expect, test } from 'vitest';

// A button without a type sends the form around it, so a click on a detail
// would answer the whole window.
test('every button says what it is', () => {
  const src = new URL('./', import.meta.url);
  const bad = readdirSync(src).filter((f) => f.endsWith('.tsx')).flatMap((f) => [...readFileSync(new URL(f, src), 'utf8').matchAll(/<button(?!\s+(?:key=\{[^}]*\}\s+)?type=)(?!\s*\n?\s*type=)[^>]{0,60}/g)].map((m) => `${f}: ${m[0]}`).filter((x) => !/\stype=/.test(x)));
  expect(bad).toEqual([]);
});
