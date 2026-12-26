// @vitest-environment jsdom
import { expect, test, vi } from 'vitest';
import { api, type State } from './api';
import { get, parseAddress, saveSettings, set } from './state';

test('failure rolls back a patch while preserving later edits', async () => {
  vi.useFakeTimers();
  try {
    set({ cfg: { settings: { appearance: 'dark', keepLogDays: 1 } } as State });
    const save = vi.spyOn(api, 'ChangeSettings').mockRejectedValueOnce(new Error('disk full')).mockResolvedValueOnce(undefined);
    const first = saveSettings({ appearance: 'light' });
    const second = saveSettings({ keepLogDays: 12 });
    expect(get().cfg.settings.appearance).toBe('light');
    await Promise.all([first, second]);
    expect(get().cfg.settings).toEqual({ appearance: 'dark', keepLogDays: 12 });
    expect(save.mock.calls[1][1]).toEqual(get().cfg.settings);
  } finally { vi.restoreAllMocks(); vi.useRealTimers(); }
});

test('quick connect checks the port and IPv6, and declines embedded passwords', () => {
  for (const bad of ['ssh://me:pw@router', 'host:0', 'host:65536', '::::', 'host?token=foo', '[dead]']) expect(parseAddress(bad)).toBeNull();
  expect(parseAddress('ssh://ops@[::1]:2222')).toMatchObject({ host: '::1', port: 2222, username: 'ops' });
  expect(parseAddress('2001:db8::1')?.host).toBe('2001:db8::1');
});

test('broadcast results stay separate and a reconnected destination is ineligible', async () => {
  const { destinations, unchanged, recordJob } = await import('./state');
  const tabs = { a: { generation: 1, state: 'open' }, b: { generation: 3, state: 'open' } } as unknown as ReturnType<typeof get>['tabs'];
  set({ tabs, deliveries: ['a', 'b'].map((key) => ({ tab: key, key, name: key, generation: tabs[key].generation, text: 'line' })) });
  const to = destinations(['a', 'b']);
  for (const id of ['a', 'b']) recordJob({ operation: id, tab: id, id, name: id, kind: 'paste', start: '', state: id === 'a' ? 'done' : 'failed' });
  expect(get().deliveries.map((d) => d.text)).toEqual([undefined, 'line']);
  expect(unchanged(to)).toBe(true);
  set({ tabs: { ...tabs, b: { ...tabs.b, generation: 4 } } });
  expect(unchanged(to)).toBe(false);
});

test('private duplicates stay temporary and never take the ordinary saved-tab path', async () => {
  const { openSession, blank } = await import('./state');
  const once = vi.spyOn(api, 'ConnectOnce').mockRejectedValueOnce(new Error('canceled'));
  const normal = vi.spyOn(api, 'NewTab');
  try {
    const profile = blank();
    await openSession(profile, undefined, 'private');
    expect(once).toHaveBeenCalledWith(profile, {}, true);
    expect(normal).not.toHaveBeenCalled();
  } finally { vi.restoreAllMocks(); }
});

test('a selective retry keeps other failures eligible and leaves unrelated attempts alone', async () => {
  const { startDeliveries } = await import('./state');
  const row = (key: string, tab: string) => ({ key, tab, name: tab, generation: 1, text: 'line' });
  set({ deliveries: [
    { ...row('send-a', 'a'), error: 'timeout' },
    { ...row('send-b', 'b'), error: 'rejected' },
    row('more-a', 'a'),
  ] });
  startDeliveries([row('retry-a', 'a')], 'send-a');
  expect(get().deliveries.map((r) => r.key)).toEqual(['retry-a', 'send-b', 'more-a']);
  expect(get().deliveries[1]).toMatchObject({ error: 'rejected', text: 'line' });
  startDeliveries([row('next', 'c')]);
  expect(get().deliveries.map((r) => r.key)).toEqual(['next', 'retry-a', 'more-a']);
});
