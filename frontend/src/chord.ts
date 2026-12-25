const names: Record<string, string> = { ' ': 'Space', '+': 'Plus' };
export const mac = typeof navigator !== 'undefined' && /^Mac/.test(navigator.platform);
/** "Ctrl+Alt+M" for a key press with a modifier, or a function key. */
export function chord(e: KeyboardEvent): string {
  if (['Control', 'Alt', 'Shift', 'Meta', 'AltGraph'].includes(e.key)) return '';
  if (!e.ctrlKey && !e.altKey && !e.metaKey && !/^F\d+$/.test(e.key) && !(e.shiftKey && e.key === 'Insert')) return '';
  const digit = /^Digit(\d)$/.exec(e.code)?.[1];
  const letter = /^Key([A-Z])$/.exec(e.code)?.[1];
  // Some keys are found by their place, because layouts type different
  // characters with them: the one left of 1, digits, and letters where Alt
  // turns them into something else.
  const key =
    e.code === 'Backquote' ? '`'
    : e.key === 'Dead' ? (letter ?? '')
    : e.key.length > 1 ? e.key.replace('Arrow', '')
    : digit && !/[-+=]/.test(e.shiftKey ? '' : e.key) ? digit
    : e.shiftKey && e.code === 'Comma' ? ','
    : e.shiftKey && e.code === 'Period' ? '.'
    : e.altKey && letter && !/^[a-z]$/i.test(e.key) ? letter
    : (names[e.key] ?? e.key.toUpperCase());
  if (!key) return '';
  return [e.ctrlKey && 'Ctrl', e.altKey && 'Alt', e.shiftKey && 'Shift', e.metaKey && (mac ? 'Cmd' : 'Meta'), key].filter(Boolean).join('+');
}
