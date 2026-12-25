import { expect, test } from 'vitest';
import { clean } from './clean';

test('takes control characters and hidden ones out', () => {
  expect(clean('ls\u001b[201~\r\nrm\u0003\tx\u202e\u200b')).toEqual({ text: 'ls\nrm\tx', controls: 2, hidden: 2 });
  expect(clean('a\u001b]52;c;cm0=\u0007b\u001b[1;31mc\u001b(Bd\u001b')).toEqual({ text: 'abcd', controls: 4, hidden: 0 });
  expect(clean('größe 漢字 👍🏽 👩‍💻')).toEqual({ text: 'größe 漢字 👍🏽 👩‍💻', controls: 0, hidden: 0 });
});
