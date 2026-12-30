import { expect, test } from 'vitest';
import { breakUp, clean, lasts, longLines, parting, pastePayload } from './clean';

test('uses one ending for all pastes and never submits empty input', () => {
  expect(pastePayload('show clock', true)).toEqual({ body: 'show clock', submit: true });
  expect(pastePayload('a\r\nb\r\n\r\n', true)).toEqual({ body: 'a\nb', submit: true });
  expect(pastePayload('a\rb\n\nc \n', false)).toEqual({ body: 'a\nb\n\nc ', submit: false });
  expect(pastePayload('\u200b\u0003\r\n', true)).toEqual({ body: '', submit: false });
  expect(pastePayload(' ', true)).toEqual({ body: ' ', submit: false });
});

test('takes control characters and hidden ones out', () => {
  expect(clean('one\rtwo\r\nthree\n')).toEqual({ text: 'one\ntwo\nthree\n', controls: 0, hidden: 0 });
  expect(clean('x\u0085\u2028\u2029')).toEqual({ text: 'x', controls: 3, hidden: 0 });
  expect(clean('ls\u001b[201~\r\nrm\u0003\tx\u202e\u200b')).toEqual({ text: 'ls\nrm\tx', controls: 2, hidden: 2 });
  expect(clean('a\u001b]52;c;cm0=\u0007b\u001b[1;31mc\u001b(Bd\u001b')).toEqual({ text: 'abcd', controls: 4, hidden: 0 });
  expect(clean('größe 漢字 👍🏽 👩‍💻')).toEqual({ text: 'größe 漢字 👍🏽 👩‍💻', controls: 0, hidden: 0 });
});

test('breaks up lines of a certificate, and no commands', () => {
  const one = 'QUJD'.repeat(50) + '==';
  const text = `conf t\n${one}\n description ${'x'.repeat(100)}\n${'QUJD'.repeat(16)}\nquit`;
  expect(longLines(text)).toBe(1);
  const out = breakUp(text).split('\n');
  expect(longLines(breakUp(text))).toBe(0);
  expect(out.slice(1, 5).map((l) => l.length)).toEqual([64, 64, 64, 10]);
  expect(out.slice(1, 5).join('')).toBe(one);
  expect([out[0], ...out.slice(5)].join('\n')).toBe(text.replace(one + '\n', ''));
});
test('shows where two lines are different', () => {
  expect(parting('no shutdown', 'no shutdwn')).toEqual(['no shutd', 'o', '', 'wn']);
  expect(parting('interface 1', 'interface 11')).toEqual(['interface 1', '', '1', '']);
  expect(parting('abc', 'abc')).toEqual(['abc', '', '', '']);
  for (const [a, b] of [['aaa', 'aa'], ['', 'x'], ['description a', 'description b a']]) {
    const [head, x, y, tail] = parting(a, b);
    expect([head + x + tail, head + y + tail]).toEqual([a, b]);
  }
});
test('says how long something takes', () => {
  expect([1, 12, 88, 130].map(lasts)).toEqual(['a few seconds', 'about 15 seconds', 'about 90 seconds', 'about 2 minutes']);
});
