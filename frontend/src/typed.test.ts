import { expect, test } from 'vitest';
import type { Typed, Visit } from './api';
import { allowed, clock, fits, groups, once, pieces, span, withWay, words } from './typed';

const list: Typed[] = [
  { command: 'configure terminal', host: 'sw-01', level: 'enable' },
  { command: 'interface Gi1/0/3', host: 'sw-01', level: 'config' },
  { command: 'shutdown', host: 'sw-01', level: 'config', path: ['interface Gi1/0/3'], known: true },
  { command: 'description old', host: 'sw-01', level: 'config', path: ['interface Gi1/0/3'], known: true },
  { command: 'systemctl restart nginx', user: 'root', host: 'web-01', level: 'privileged', dir: '/etc' },
  { command: 'psql', user: 'ops', level: 'privileged' },
];

test('finds a command by the port it was given at, in any order', () => {
  expect(list.filter((e) => fits(e, words('shut gi1/0/3'))).map((e) => e.command)).toEqual(['shutdown']);
  expect(list.filter((e) => fits(e, words('GI1/0/3 sw-01'))).length).toBe(0);
  expect(list.filter((e) => fits(e, words('root nginx'))).length).toBe(0);
  expect(list.filter((e) => fits(e, words('  '))).length).toBe(6);
});
test('only the configuration, or only privileged commands', () => {
  expect(list.filter((e) => allowed(e, 'config')).length).toBe(3);
  expect(list.filter((e) => allowed(e, 'root')).map((e) => e.command)).toEqual(['configure terminal', 'systemctl restart nginx', 'psql']);
});
test('commands at one place are together', () => {
  const g = groups(list);
  expect(g.map((x) => [x.who, x.way.join('/'), x.list.length])).toEqual([['privileged', '', 1], ['configuration', '', 1], ['configuration', 'interface Gi1/0/3', 2], ['privileged', '', 2]]);
});
test('the latest first, each once, but not when it was elsewhere', () => {
  expect(once([{ command: 'a' }, { command: 'b' }, { command: 'a' }]).map((e) => e.command)).toEqual(['a', 'b']);
  expect(once([{ command: 'shutdown', path: ['interface 1'] }, { command: 'shutdown', path: ['interface 2'] }]).length).toBe(2);
});
test('hidden commands retain separate positions and cannot be copied with context', () => {
  const e = { command: 'COMMAND HIDDEN', hidden: true };
  expect(once([e, e])).toHaveLength(2);
  expect(withWay(e)).toBe('');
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

test('earlier sessions stay apart, and say when they were', () => {
  const at = (h: number, m: number, day = 24) => new Date(2025, 11, day, h, m).getTime();
  const a: Visit = { tab: '1', list: [{ command: 'conf t', host: 'sw-01', at: at(14, 2) }, { command: 'show clock', host: 'sw-01', at: at(14, 40) }] };
  const b: Visit = { tab: '2', list: [{ command: 'show clock', host: 'sw-01', at: at(9, 5) }] };
  const of = new Map([a, b].flatMap((v) => v.list!.map((e): [Typed, Visit] => [e, v])));
  const g = groups([...of.keys()].reverse(), (e) => of.get(e));
  expect(g.map((x) => [x.of?.tab, x.list.length])).toEqual([['2', 1], ['1', 2]]);
  expect(span(a)).toBe('Wed, Dec 24, 2025, 14:02 to 14:40');
  expect(span(b)).toBe('Wed, Dec 24, 2025, 09:05');
  expect(span({ tab: '3', list: [{ command: 'a', at: at(23, 50) }, { command: 'b', at: at(0, 10, 25) }] })).toBe('Wed, Dec 24, 2025, 23:50 to Thu, Dec 25, 2025, 00:10');
});
