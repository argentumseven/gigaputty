const names: Record<string, string> = { ' ': 'Space', '+': 'Plus' };
/** "Ctrl+Alt+M" for a key press with a modifier, or a function key. */
export function chord(e: KeyboardEvent): string {
  if (['Control', 'Alt', 'Shift', 'Meta', 'AltGraph', 'Dead'].includes(e.key)) return '';
  // With Alt and Shift, plus and minus are found by their place on the keyboard.
  if (e.altKey && e.shiftKey && !e.ctrlKey) {
    if (e.code === 'Minus' || e.code === 'NumpadSubtract') return 'Alt+Shift+Minus';
    if (e.code === 'Equal' || e.code === 'NumpadAdd') return 'Alt+Shift+Plus';
  }
  if (e.ctrlKey && e.shiftKey && (e.code === 'Period' || e.code === 'Comma')) return `Ctrl+${e.altKey ? 'Alt+' : ''}Shift+${e.code === 'Comma' ? ',' : '.'}`;
  const digit = /^Digit(\d)$/.exec(e.code)?.[1];
  const letter = /^Key([A-Z])$/.exec(e.code)?.[1];
  // With Alt, macOS and some layouts type other characters than the key says.
  const key = e.key.length > 1 ? e.key.replace('Arrow', '') : e.altKey && letter ? letter : digit && (e.shiftKey || e.altKey) ? digit : (names[e.key] ?? e.key.toUpperCase());
  if (!e.ctrlKey && !e.altKey && !e.metaKey && !/^F\d+$/.test(key)) return '';
  return [e.ctrlKey && 'Ctrl', e.altKey && 'Alt', e.shiftKey && 'Shift', e.metaKey && 'Meta', key].filter(Boolean).join('+');
}
