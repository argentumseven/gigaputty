import { expect, test } from 'vitest';
import { fromHSV, markers, toHSV } from './colors';

test('every color survives the way through the picker', () => {
  const all = ['#000000', '#ffffff', '#808080', '#ff0000', '#00ff00', '#0000ff', '#010203', '#fefdfc', ...markers.flatMap((m) => [m[2], m[3]])];
  for (let i = 0; i < 4096; i++) all.push(`#${((i * 4099) & 0xffffff).toString(16).padStart(6, '0')}`);
  expect(all.filter((c) => fromHSV(toHSV(c)) !== c)).toEqual([]);
  expect(toHSV('#0f0')).toEqual({ h: 120, s: 1, v: 1 });
});
