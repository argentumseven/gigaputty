import { expect, test } from 'vitest';
import type { Session } from './api';
import { matches } from './filter';

const x = (name: string, criticality?: number) => ({ name, host: '10.0.0.1', folder: 'Campus', criticality }) as Session;
test('the filter knows the criticality', () => {
  const all = [x('a', 9), x('b', 7), x('crit-lab', 2), x('d')];
  const find = (q: string) => all.filter((s) => matches(s, q.split(' '))).map((s) => s.name);
  expect(find('crit:7')).toEqual(['a', 'b']);
  expect(find('crit>=8 campus')).toEqual(['a']);
  expect(find('crit:0')).toEqual(['d']);
  expect(find('crit')).toEqual(['crit-lab']);
});
