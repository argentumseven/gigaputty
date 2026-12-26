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
