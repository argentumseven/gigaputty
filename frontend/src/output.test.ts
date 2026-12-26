import { Terminal } from '@xterm/headless';
import { expect, test } from 'vitest';
import { CompletedWrites } from './output';

test('a mixed batch of callbacks releases all completed bytes together', async () => {
  const done: (() => void)[] = [];
  const counts: number[] = [];
  const writer = new CompletedWrites((n) => counts.push(n));
  for (const n of [9, 9, 1, 32, 1024]) writer.write({ write: (_, cb) => done.push(cb) }, new Uint8Array(n), n);
  done.slice(0, 4).forEach((f) => f());
  expect(counts).toEqual([]);
  await Promise.resolve();
  expect(counts).toEqual([51]);
  done[4]();
  await Promise.resolve();
  expect(counts).toEqual([51, 1024]);
});

test('concurrent xterm parsers return all credit through repeated backpressure windows', async () => {
  await Promise.all([1, 3, 7].map(async (seed) => {
    const term = new Terminal({ scrollback: 1 });
    try {
      let sent = 0, returned = 0;
      const writer = new CompletedWrites((n) => { returned += n; });
      for (let i = 0; i < 170; i++) {
        const n = (seed * (i + 1) * 7919) % 64000 + 1;
        const bytes = new Uint8Array(n).fill(65);
        sent += n;
        writer.write(term, bytes, n);
        if (sent - returned > 1 << 20) await new Promise<void>((ok) => term.write(' ', ok));
      }
      await new Promise<void>((ok) => term.write('end', ok));
      expect(sent).toBeGreaterThan(4 << 20);
      expect(returned).toBe(sent);
    } finally { term.dispose(); }
  }));
}, 30000);
