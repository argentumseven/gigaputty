const names: Record<string, string> = { ' ': 'Space', '+': 'Plus' };
/** "Ctrl+Alt+M" for a key press with a modifier, or a function key. */
export function chord(e: KeyboardEvent): string {
  if (['Control', 'Alt', 'Shift', 'Meta', 'AltGraph', 'Dead'].includes(e.key)) return '';
  const digit = /^Digit(\d)$/.exec(e.code)?.[1];
  const letter = /^Key([A-Z])$/.exec(e.code)?.[1];
  // With Alt, macOS and some layouts type other characters than the key says.
  const key = e.key.length > 1 ? e.key.replace('Arrow', '') : e.altKey && letter ? letter : digit && (e.shiftKey || e.altKey) ? digit : (names[e.key] ?? e.key.toUpperCase());
  if (!e.ctrlKey && !e.altKey && !e.metaKey && !/^F\d+$/.test(key)) return '';
  return [e.ctrlKey && 'Ctrl', e.altKey && 'Alt', e.shiftKey && 'Shift', e.metaKey && 'Meta', key].filter(Boolean).join('+');
}
