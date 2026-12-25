import { expect, test } from 'vitest';
import type { Typed } from './api';
import { allowed, clock, fits, groups, once, pieces, withWay, words } from './history';

const list: Typed[] = [
  { command: 'configure terminal', host: 'sw-01', level: 'enable' },
  { command: 'interface Gi1/0/3', host: 'sw-01', level: 'config' },
  { command: 'shutdown', host: 'sw-01', level: 'config', path: ['interface Gi1/0/3'], known: true },
  { command: 'description old', host: 'sw-01', level: 'config', path: ['interface Gi1/0/3'], known: true },
  { command: 'systemctl restart nginx', user: 'root', host: 'web-01', level: 'root', dir: '/etc' },
  { command: 'psql', user: 'ops', level: 'as postgres' },
];

test('finds a command by the port it was given at, in any order', () => {
  expect(list.filter((e) => fits(e, words('shut gi1/0/3'))).map((e) => e.command)).toEqual(['shutdown']);
  expect(list.filter((e) => fits(e, words('GI1/0/3 sw-01'))).length).toBe(3);
  expect(list.filter((e) => fits(e, words('root nginx'))).length).toBe(1);
  expect(list.filter((e) => fits(e, words('  '))).length).toBe(6);
});
test('only the configuration, or only as somebody else', () => {
  expect(list.filter((e) => allowed(e, 'config')).length).toBe(3);
  expect(list.filter((e) => allowed(e, 'root')).map((e) => e.command)).toEqual(['systemctl restart nginx', 'psql']);
});
test('commands at one place are together', () => {
  const g = groups(list);
  expect(g.map((x) => [x.who, x.way.join('/'), x.list.length])).toEqual([['sw-01, enabled', '', 1], ['sw-01, configuration', '', 1], ['sw-01, configuration', 'interface Gi1/0/3', 2], ['root@web-01', '/etc', 1], ['ops, as postgres', '', 1]]);
});
test('the latest first, each once, but not when it was elsewhere', () => {
  expect(once([{ command: 'a' }, { command: 'b' }, { command: 'a' }]).map((e) => e.command)).toEqual(['a', 'b']);
  expect(once([{ command: 'shutdown', path: ['interface 1'] }, { command: 'shutdown', path: ['interface 2'] }]).length).toBe(2);
});
test('a command with the way to it', () => expect(withWay(list[2])).toBe('interface Gi1/0/3\n shutdown\n'));
test('what was searched is marked', () => {
  expect(pieces('show ip route', ['ip', 'rou'])).toEqual([['show ', false], ['ip', true], [' ', false], ['rou', true], ['te', false]]);
  expect(pieces('aaa', ['aa'])).toEqual([['aaa', true]]);
});
test('times', () => {
  const at = new Date(2026, 11, 25, 9, 5, 7).getTime();
  expect(clock(at, at + 1000)).toBe('09:05:07');
  expect(clock(at, at + 86400000)).toBe('12-25 09:05:07');
});
