// @vitest-environment jsdom
import { beforeEach, expect, test, vi } from 'vitest';
import type { Button, State, TabInfo } from './api';
import { barFor, press } from './Buttons';
import { get, set } from './state';

const { input, macroTo, focus } = vi.hoisted(() => ({ input: vi.fn(), macroTo: vi.fn(), focus: vi.fn() }));
vi.mock('./term', () => ({ macroTo, stackOf: () => [], termOf: () => ({ input, term: { focus, getSelection: () => '' } }) }));
vi.mock('./commands', () => ({ gets: (t: TabInfo) => t.state === 'open' }));

const button: Button = { id: 'load', label: 'Load', action: 'insert', value: '/load ' };
const makeTab = (id: string, generation = 1) => ({ id, generation, state: 'open', session: { protocol: 'ssh' } } as TabInfo);

beforeEach(() => {
  vi.clearAllMocks();
  set({
    tabs: { a: makeTab('a'), b: makeTab('b') },
    spaces: [{ ...get().spaces[0], focus: 'a' }], broadcast: [], popup: null, barOf: {},
    cfg: { bars: ['general', 'hermes-agent', 'cisco-ios', 'juniper'].map((id) => ({ id, name: id, buttons: [] })) } as unknown as State,
  });
});

test('choosing a harness in one terminal leaves device bars in other terminals alone', () => {
  const { a, b } = get().tabs;
  set({ barOf: { a: 'hermes-agent' } });
  expect(barFor(get(), a)?.id).toBe('hermes-agent');
  expect(barFor(get(), { ...b, detected: 'cisco-ios' })?.id).toBe('cisco-ios');
  expect(barFor(get(), { ...b, detected: 'juniper' })?.id).toBe('juniper');
  expect(barFor(get(), { ...b, session: { ...b.session, buttonBar: 'hermes-agent' } })?.id).toBe('hermes-agent');
});

test('literal buttons type exactly one line through the keyboard queue', async () => {
  for (const value of ['', ' ', '\n', '\t', 'a\rb', 'a\x03', '\x1b[D', '\u2028', 'a\u202eb']) await press({ ...button, value });
  expect(input).not.toHaveBeenCalled();
  await press({ ...button, target: 'all', value: '/read {{name}} \\r ' });
  expect(input.mock.calls).toEqual([['/read {{name}} \\r ']]);
  expect(focus).toHaveBeenCalledOnce();
  expect(macroTo).not.toHaveBeenCalled();
});

test('a production confirmation never carries across a reconnect, focus change or broadcast', async () => {
  for (const change of [{ tabs: { a: makeTab('a', 2) } }, { spaces: [{ ...get().spaces[0], focus: 'b' }] }, { broadcast: ['a', 'b'] }]) {
    const a = makeTab('a');
    a.session.production = true;
    set({ tabs: { a, b: makeTab('b') }, spaces: [{ ...get().spaces[0], focus: 'a' }], popup: null, broadcast: [] });
    await press(button);
    const ask = get().popup;
    if (ask?.kind !== 'send') throw Error('No review');
    expect(ask.tabs).toEqual(['a']);
    expect(ask.literal).toBe(true);
    set(change);
    ask.run();
  }
  expect(input).not.toHaveBeenCalled();
});

test('single-terminal controls refuse broadcast without interfering with ordinary macros', async () => {
  const send = { ...button, action: 'send', value: '/status\\r', target: 'single' };
  await press(send);
  expect(macroTo).toHaveBeenCalledWith({ a: 1 }, send.label, send.value, '');
  set({ broadcast: ['a', 'b'] });
  await press(button);
  await press(send);
  expect(input).not.toHaveBeenCalled();
  expect(get().popup).toBeNull();
  expect(macroTo).toHaveBeenCalledOnce();
  await press({ ...send, target: '', value: 'show history\\r' });
  expect(get().popup).toMatchObject({ kind: 'send', tabs: ['a', 'b'] });
});

test('an endpoint match asks before sending without marking the session', async () => {
  const a = makeTab('a');
  a.productionCheck = 'Matches a saved production endpoint.';
  set({ tabs: { a } });
  await press(button);
  expect(get().popup).toMatchObject({ kind: 'send', tabs: ['a'], danger: true });
  expect(a.session.production).toBeUndefined();
  expect(input).not.toHaveBeenCalled();
});
