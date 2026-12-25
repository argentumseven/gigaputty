// Who gets the keys. In a terminal program that is the terminal: after a click
// on a button, after a dialog, and when the window comes to the front again.
import { focused, get, subscribe, type AppState } from './state';
import { termOf } from './term';

/** What people type into or move in with the arrow keys keeps the keys. */
const keeps = 'input,textarea,select,[contenteditable],[data-row],[role=option],[role=slider]';
const busy = (s: AppState) => !s.ready || !!(s.dialog || s.popup || s.menu || s.asks.length);

export function watchKeyboard() {
  let tabbed = false; // someone walks through the window with the Tab key
  const back = () =>
    setTimeout(() => {
      const s = get();
      const at = document.activeElement;
      const nowhere = !at || at === document.body;
      if (busy(s) || (!nowhere && (tabbed || at.matches(keeps))) || document.querySelector('[role=dialog],[role=menu],.under')) return;
      const t = focused(s);
      if (t) termOf(t.id)?.term.focus();
    });
  const key = (e: KeyboardEvent) => e.key === 'Tab' && !e.ctrlKey && !e.altKey && !(e.target as HTMLElement).closest?.('.xterm') && (tabbed = true);
  const point = () => (tabbed = false);
  const up = () => document.activeElement === document.body && back();
  let was = busy(get());
  const stop = subscribe(() => {
    const is = busy(get());
    if (was && !is) back();
    was = is;
  });
  window.addEventListener('keydown', key, true);
  window.addEventListener('pointerdown', point, true);
  window.addEventListener('click', back);
  window.addEventListener('focus', back);
  window.addEventListener('keyup', up);
  return () => (stop(), window.removeEventListener('keydown', key, true), window.removeEventListener('pointerdown', point, true), window.removeEventListener('click', back), window.removeEventListener('focus', back), window.removeEventListener('keyup', up));
}
