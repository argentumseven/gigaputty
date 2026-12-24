import { expect, test } from 'vitest';
import { readFilter, sayFilter, writeFilter } from './filter';

test('filters', () => {
  const text = 'role=core-switch, site!=lab, name~core|dist, tag!~old';
  const list = readFilter(text);
  expect(list.map((c) => c.op)).toEqual(['=', '!=', '~', '!~']);
  expect(writeFilter(list)).toBe(text);
  expect(sayFilter(text, true)).toBe('Role is core-switch, site is not lab, name contains core or dist, tag does not contain old');
  expect(sayFilter('', false)).toBe('Everything that is left');
  expect(writeFilter([{ key: 'role', op: '=', value: '' }, { key: 'a', op: '=', value: 'x, y' }])).toBe('a=x  y');
});
