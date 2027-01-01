// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, test, vi } from 'vitest';
import { api } from './api';
import { Dialogs } from './Dialogs';
import { set } from './state';

// No terminal or highlighting worker is needed for a confirmation dialog.
vi.mock('./term', () => ({ termOf: () => undefined }));

test('local shell approvals default to No and send only on deliberate acceptance', () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const answer = vi.spyOn(api, 'Answer').mockResolvedValue(undefined);
  const host = document.createElement('div');
  document.body.appendChild(host);
  const root = createRoot(host);
  const ask = (id: string) => act(() => {
    set({ asks: [{ id, tab: 'shell', kind: 'confirm', question: {
      safe: true, text: 'Local shell', ok: 'Send once', template: 'echo {{session}}',
    } }] });
  });
  try {
    act(() => root.render(<Dialogs />));
    ask('one');
    expect(document.activeElement?.textContent).toBe('No');
    const details = host.querySelector('details')!;
    expect(details.open).toBe(false);
    act(() => details.querySelector('summary')!.click());
    expect(details.open).toBe(true);
    expect(answer).not.toHaveBeenCalled();
    act(() => host.querySelector('form')!.requestSubmit());
    expect(answer).toHaveBeenCalledWith('one', false);
    ask('two');
    expect(host.querySelector('details')!.open).toBe(false);
    act(() => host.querySelector<HTMLButtonElement>('button[type="button"]')!.click());
    expect(answer.mock.calls).toEqual([['one', false], ['two', true]]);
  } finally {
    act(() => root.unmount());
    host.remove();
    set({ asks: [] });
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  }
});

test('a changed server key is accepted only after a confirmation, and by name', () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const answer = vi.spyOn(api, 'Answer').mockResolvedValue(undefined);
  const host = document.createElement('div');
  document.body.appendChild(host);
  const root = createRoot(host);
  const sha256 = 'SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU';
  const button = (name: string) => [...host.querySelectorAll('button')].find((b) => b.textContent === name)!;
  try {
    act(() => root.render(<Dialogs />));
    act(() => {
      set({ asks: [{ id: 'key', tab: 'sw', kind: 'hostkey', question: {
        host: 'sw1:22', keyType: 'ssh-ed25519', sha256, changed: true, known: ['ssh-ed25519 SHA256:n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg'], show: 'ssh-keygen -lf key.pub',
      } }] });
    });
    expect(document.activeElement?.textContent).toBe('Do not connect');
    expect(host.textContent).toMatch(/OLD KEY.*n4bQ.*NEW KEY.*47DE/);
    act(() => host.querySelector('form')!.requestSubmit());
    for (const name of ['Replace old key', 'Connect once']) {
      expect(button(name).disabled).toBe(true);
      act(() => button(name).click());
    }
    expect(answer).not.toHaveBeenCalled();
    act(() => (host.querySelector('[role=switch]') as HTMLElement).click());
    act(() => button('Replace old key').click());
    expect(answer.mock.calls).toEqual([['key', { decision: 'always', fingerprint: sha256 }]]);
  } finally {
    act(() => root.unmount());
    host.remove();
    set({ asks: [] });
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  }
});
