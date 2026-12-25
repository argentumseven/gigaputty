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

test('the shortcuts are two keys, for the left hand', () => {
  const left = /^(?:[QWERTASDFGZXCVB`1-5]|Tab|F[1-5])$/;
  const other = ['bigger', 'smaller', 'break', 'settings'].map((id) => new RegExp(`id: '${id}'.*?keys: '([^']+)'`).exec(source('./commands.ts'))![1]);
  for (const k of keys.filter((x) => !other.includes(x))) {
    expect(k.split('+')).toHaveLength(2);
    expect(k.split('+')[1]).toMatch(left);
    // Moving by words and deleting one belong to the shell. Alt+F4 and Ctrl+F4 close windows.
    expect(['Alt+B', 'Alt+F', 'Alt+D', 'Alt+F4', 'Ctrl+F4', 'Alt+Tab']).not.toContain(k);
  }
  expect(new RegExp("id: 'open'.*?keys: 'Alt\\+Q'").test(source('./commands.ts'))).toBe(true);
});

test('names the pressed keys', () => {
  const press = (key: string, code: string, mods: string) => chord({ key, code, ctrlKey: mods.includes('c'), altKey: mods.includes('a'), shiftKey: mods.includes('s'), metaKey: false } as KeyboardEvent);
  expect(press('T', 'KeyT', 'cs')).toBe('Ctrl+Shift+T');
  expect(press('q', 'KeyQ', 'a')).toBe('Alt+Q');
  expect(press('œ', 'KeyQ', 'a')).toBe('Alt+Q');
  expect(press('q', 'KeyA', 'a')).toBe('Alt+Q'); // French
  expect(press('&', 'Digit1', 'c')).toBe('Ctrl+1');
  expect(press('-', 'Digit6', 'c')).toBe('Ctrl+-');
  expect(press('Dead', 'Backquote', 'a')).toBe('Alt+`'); // German
  expect(press('!', 'Digit1', 'as')).toBe('Alt+Shift+1');
  expect(press('+', 'Equal', 'as')).toBe('Alt+Shift+Plus');
  expect(press('PageDown', 'PageDown', 'a')).toBe('Alt+PageDown');
  expect(press('ArrowLeft', 'ArrowLeft', 'a')).toBe('Alt+Left');
  expect(press('>', 'Period', 'cs')).toBe('Ctrl+Shift+.');
  expect(press('Insert', 'Insert', 's')).toBe('Shift+Insert');
  expect(press('Tab', 'Tab', 'c')).toBe('Ctrl+Tab');
  expect(press('t', 'KeyT', '')).toBe('');
  expect(press('A', 'KeyA', 's')).toBe('');
  expect(press('F5', 'F5', '')).toBe('F5');
});
