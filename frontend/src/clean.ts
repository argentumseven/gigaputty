// Text on its way to a terminal.

export const pasteGuards: [string, string][] = [['multiline', 'Any line break (default)'], ['always', 'Every paste'], ['production', 'Off except in production']];

/** Whole escape sequences, so that no rest of them stays. */
const escapes = /\u001b(?:\[[0-?]*[ -/]*[@-~]|[\]PX^_][^\u0007\u001b]*(?:\u0007|\u001b\\)?|[ -/]*[0-~])?/g;
const odd = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u2028\u2029]/g;
const hidden = /[\u00ad\u061c\u180e\u200b\u200e\u200f\u202a-\u202e\u2060-\u2069\ufeff]|[\u{e0000}-\u{e007f}]/gu;
export interface Checked { text: string; controls: number; hidden: number }
/** Takes out what must not reach a terminal from the clipboard: control characters, and characters that cannot be seen. */
export function clean(text: string): Checked {
  const plain = text.replace(escapes, '');
  const controls = (text.match(escapes)?.length ?? 0) + (plain.match(odd)?.length ?? 0);
  return { text: plain.replace(/\r\n?/g, '\n').replace(odd, '').replace(hidden, ''), controls, hidden: plain.match(hidden)?.length ?? 0 };
}

/** A blank or filtered paste must never submit an existing command. */
export function pastePayload(text: string, enter: boolean) {
  const body = clean(text).text.replace(/\n+$/, '');
  return { body, submit: enter && body.trim() !== '' };
}

const letters = /^[A-Za-z0-9+/]{77,}={0,2}$/;
/** Lines of a certificate or key that are too long for many devices. */
export const longLines = (text: string) => text.split('\n').filter((l) => letters.test(l)).length;
/** The same certificate with lines of 64 characters, as RFC 7468 wants them. */
export const breakUp = (text: string) => text.split('\n').map((l) => (letters.test(l) ? l.match(/.{1,64}/g)!.join('\n') : l)).join('\n');

/** Where two texts are different: what is the same before and after, and the middle of each. */
export function parting(a: string, b: string): [string, string, string, string] {
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  let k = 0;
  while (k < a.length - i && k < b.length - i && a[a.length - 1 - k] === b[b.length - 1 - k]) k++;
  return [a.slice(0, i), a.slice(i, a.length - k), b.slice(i, b.length - k), a.slice(a.length - k)];
}

/** How long something takes, for a person. */
export const lasts = (s: number) => (s < 5 ? 'a few seconds' : s < 90 ? `about ${Math.ceil(s / 5) * 5} seconds` : `about ${Math.round(s / 60)} minutes`);

/** A macro as a person reads it. */
export const readable = (macro: string) => macro.replace(/\\r/g, '\n').replace(/\\n/g, '\n').replace(/\\t/g, '\t').replace(/\\x03/g, '^C').replace(/\\x1a/gi, '^Z').replace(/\{\{sleep:(\d+)\}\}/g, (_, n) => `(waits ${n / 1000} s)`).replace(/\n$/, '');
