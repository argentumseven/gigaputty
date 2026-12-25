// Text on its way to a terminal.

/** Whole escape sequences, so that no rest of them stays. */
const escapes = /\u001b(?:\[[0-?]*[ -/]*[@-~]|[\]PX^_][^\u0007\u001b]*(?:\u0007|\u001b\\)?|[ -/]*[0-~])?/g;
const odd = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/g;
const hidden = /[\u00ad\u061c\u180e\u200b\u200e\u200f\u202a-\u202e\u2060-\u2069\ufeff]|[\u{e0000}-\u{e007f}]/gu;
export interface Checked { text: string; controls: number; hidden: number }
/** Takes out what must not reach a terminal from the clipboard: control characters, and characters that cannot be seen. */
export function clean(text: string): Checked {
  const plain = text.replace(escapes, '');
  const controls = (text.match(escapes)?.length ?? 0) + (plain.match(odd)?.length ?? 0);
  return { text: plain.replace(/\r\n?/g, '\n').replace(odd, '').replace(hidden, ''), controls, hidden: plain.match(hidden)?.length ?? 0 };
}

/** A macro as a person reads it. */
export const readable = (macro: string) => macro.replace(/\\r/g, '\n').replace(/\\n/g, '\n').replace(/\\t/g, '\t').replace(/\\x03/g, '^C').replace(/\\x1a/gi, '^Z').replace(/\{\{sleep:(\d+)\}\}/g, (_, n) => `(waits ${n / 1000} s)`).replace(/\n$/, '');
