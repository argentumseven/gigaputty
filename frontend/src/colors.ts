// Marker colors, for buttons and sessions.

/** Named ones follow the light and the dark look. */
export const markers: [id: string, name: string, dark: string, light: string][] = [
  ['red', 'Red', '#ff6b60', '#cf2d22'], ['coral', 'Coral', '#ff8b72', '#d1492c'], ['orange', 'Orange', '#ff9f4a', '#c95f00'], ['amber', 'Amber', '#ffbe45', '#b37400'], ['yellow', 'Yellow', '#f5dc55', '#968000'], ['lime', 'Lime', '#b9e04f', '#648a00'],
  ['green', 'Green', '#6fd97e', '#1f8537'], ['mint', 'Mint', '#6fe0b4', '#0f8562'], ['teal', 'Teal', '#4bcfc3', '#0b7d76'], ['cyan', 'Cyan', '#58d2ea', '#0a7c97'], ['sky', 'Sky', '#6cbcff', '#1672be'], ['blue', 'Blue', '#6f9dff', '#2458d3'],
  ['indigo', 'Indigo', '#8f8cff', '#4b43d6'], ['violet', 'Violet', '#b38cff', '#7438cc'], ['purple', 'Purple', '#cf83f2', '#9130b8'], ['magenta', 'Magenta', '#f07ad8', '#b6259a'], ['pink', 'Pink', '#ff86b3', '#c92a6b'], ['rose', 'Rose', '#f79ba5', '#b8485a'],
  ['brown', 'Brown', '#c69a74', '#84552f'], ['sand', 'Sand', '#d9cba3', '#7d6c3c'], ['slate', 'Slate', '#93a5bb', '#52657c'], ['gray', 'Gray', '#a9adb3', '#6a6f76'], ['white', 'White', '#f2f4f6', '#ffffff'], ['black', 'Black', '#3a3f46', '#15181b'],
];
const old: Record<string, string> = { info: 'blue', good: 'green', warn: 'amber', bad: 'red', keyword: 'pink', grey: 'gray' };
export const markerId = (c: string) => old[c] ?? c;
/** The CSS color of a marker: a name, or a color of one's own as #rrggbb. */
export const colorOf = (c: string) => (c.startsWith('#') ? c : `var(--m-${markerId(c)})`);

/** Hue in degrees, saturation and brightness from 0 to 1. */
export interface HSV { h: number; s: number; v: number }
export const isHex = (c: string) => /^#(?:[0-9a-f]{3}|[0-9a-f]{6})$/i.test(c);
export function toHSV(hex: string): HSV {
  const long = hex.length === 4 ? `#${[...hex.slice(1)].map((x) => x + x).join('')}` : hex;
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(long.slice(i, i + 2), 16) / 255);
  const v = Math.max(r, g, b);
  const d = v - Math.min(r, g, b);
  const h = !d ? 0 : v === r ? ((g - b) / d + 6) % 6 : v === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return { h: h * 60, s: v ? d / v : 0, v };
}
export function fromHSV({ h, s, v }: HSV): string {
  const f = (n: number) => {
    const k = (n + h / 60) % 6;
    return Math.round(255 * (v - v * s * Math.max(0, Math.min(k, 4 - k, 1)))).toString(16).padStart(2, '0');
  };
  return `#${f(5)}${f(3)}${f(1)}`;
}
