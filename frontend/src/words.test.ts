import { readdirSync, readFileSync } from 'node:fs';
import { expect, test } from 'vitest';

// What people read is spelled the American way.
test('American spelling', () => {
  const src = new URL('./', import.meta.url);
  const old = /colours\?|\.colours|grey: 'gray'/; // names in files of the first versions
  const bad = (readdirSync(src, { recursive: true }) as string[])
    .filter((f) => /\.(tsx?|css)$/.test(f) && !/words\.test/.test(f))
    .flatMap((f) => readFileSync(new URL(f.replaceAll('\\', '/'), src), 'utf8').split('\n').filter((l) => !old.test(l)).flatMap((l) => [...l.matchAll(/\w*(colour|favourit|behaviour|neighbour|centre\b|grey\b|cancell|labell|licence|organis|recognis|authoris|customis|maximis|minimis|optimis|synchronis|analyse)\w*/gi)].map((m) => `${f}: ${m[0]}`)));
  expect(bad).toEqual([]);
});
