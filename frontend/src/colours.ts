// Marker colours, for buttons and sessions.

/** Named ones follow the light and the dark look. */
export const markers: [id: string, name: string, dark: string, light: string][] = [
  ['red', 'Red', '#ff6b60', '#cf2d22'], ['coral', 'Coral', '#ff8b72', '#d1492c'], ['orange', 'Orange', '#ff9f4a', '#c95f00'], ['amber', 'Amber', '#ffbe45', '#b37400'], ['yellow', 'Yellow', '#f5dc55', '#968000'], ['lime', 'Lime', '#b9e04f', '#648a00'],
  ['green', 'Green', '#6fd97e', '#1f8537'], ['mint', 'Mint', '#6fe0b4', '#0f8562'], ['teal', 'Teal', '#4bcfc3', '#0b7d76'], ['cyan', 'Cyan', '#58d2ea', '#0a7c97'], ['sky', 'Sky', '#6cbcff', '#1672be'], ['blue', 'Blue', '#6f9dff', '#2458d3'],
  ['indigo', 'Indigo', '#8f8cff', '#4b43d6'], ['violet', 'Violet', '#b38cff', '#7438cc'], ['purple', 'Purple', '#cf83f2', '#9130b8'], ['magenta', 'Magenta', '#f07ad8', '#b6259a'], ['pink', 'Pink', '#ff86b3', '#c92a6b'], ['rose', 'Rose', '#f79ba5', '#b8485a'],
  ['brown', 'Brown', '#c69a74', '#84552f'], ['sand', 'Sand', '#d9cba3', '#7d6c3c'], ['slate', 'Slate', '#93a5bb', '#52657c'], ['grey', 'Grey', '#a9adb3', '#6a6f76'], ['white', 'White', '#f2f4f6', '#ffffff'], ['black', 'Black', '#3a3f46', '#15181b'],
];
const old: Record<string, string> = { info: 'blue', good: 'green', warn: 'amber', bad: 'red', keyword: 'pink' };
export const markerId = (c: string) => old[c] ?? c;
/** The CSS colour of a marker: a name, or a colour of one's own as #rrggbb. */
export const colourOf = (c: string) => (c.startsWith('#') ? c : `var(--m-${markerId(c)})`);
