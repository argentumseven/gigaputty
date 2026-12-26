// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, test, vi } from 'vitest';
import { ReviewList } from './Exchange';

test('every sync entry can be reviewed and searching resets the page', () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const box = document.createElement('div');
  document.body.appendChild(box);
  const root = createRoot(box);
  const rows = Array.from({ length: 2600 }, (_, i) => 'Switch ' + (i + 1));
  try {
    act(() => root.render(<ReviewList rows={rows} />));
    const next = () => box.querySelector<HTMLButtonElement>('[aria-label="Next page of changes"]')!;
    expect(box.querySelectorAll('[role="listitem"]')).toHaveLength(100);
    act(() => next().click());
    act(() => next().click());
    expect(box.querySelector('[role="listitem"]')?.textContent).toBe('Switch 201');
    const input = box.querySelector('input')!;
    act(() => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'SWITCH 2600');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(box.querySelector('[role="list"]')?.textContent).toBe('Switch 2600');
    expect(box.textContent).toContain('Search does not change what will be applied.');
    expect(next()).toBeNull();
  } finally {
    act(() => root.unmount());
    box.remove();
    vi.unstubAllGlobals();
  }
});
