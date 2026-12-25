import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { chord } from './chord';

const source = (f: string) => readFileSync(new URL(f, import.meta.url), 'utf8');
const ids = [...source('./commands.ts').matchAll(/\bid: '([\w-]+)'/g)].map((m) => m[1]);
const keys = [...source('./commands.ts').matchAll(/\bkeys: '([^']+)'/g)].map((m) => m[1]);

test('the buttons for commands do something that exists', () => {
  const used = [...source('../../internal/store/buttons.go').matchAll(/\bc\("[^"]+", "([\w-]+)"/g)].map((m) => m[1]);
  expect(used.length).toBeGreaterThan(8);
  for (const u of used) expect(ids).toContain(u);
});

test('no shortcut is taken twice', () => {
  expect(ids.filter((x, i) => ids.indexOf(x) !== i)).toEqual([]);
  expect(keys.filter((x, i) => keys.indexOf(x) !== i)).toEqual([]);
});

test('names the pressed keys', () => {
  const press = (key: string, code: string, mods: string) => chord({ key, code, ctrlKey: mods.includes('c'), altKey: mods.includes('a'), shiftKey: mods.includes('s'), metaKey: false } as KeyboardEvent);
  expect(press('T', 'KeyT', 'cs')).toBe('Ctrl+Shift+T');
  expect(press('_', 'Minus', 'as')).toBe('Alt+Shift+Minus');
  expect(press('+', 'Equal', 'as')).toBe('Alt+Shift+Plus');
  expect(press('PageDown', 'PageDown', 'a')).toBe('Alt+PageDown');
  expect(press('>', 'Period', 'cs')).toBe('Ctrl+Shift+.');
  expect(press('N', 'KeyN', 'as')).toBe('Alt+Shift+N');
  expect(press('t', 'KeyT', '')).toBe('');
  expect(press('F5', 'F5', '')).toBe('F5');
});
