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
