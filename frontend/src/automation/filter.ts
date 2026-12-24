// The text form of filters, like role=access-switch, site!=lab.
export interface Condition { key: string; op: string; value: string }

export function readFilter(text: string): Condition[] {
  return text.split(',').flatMap((part) => {
    const m = /^\s*([^=!~]+?)\s*(!?[=~])\s*(.*?)\s*$/.exec(part);
    return m ? [{ key: m[1], op: m[2], value: m[3] }] : [];
  });
}
/** Conditions without a value are not finished yet and stay out. */
export const writeFilter = (list: Condition[]) => list.filter((c) => c.key && c.value.trim()).map((c) => `${c.key}${c.op}${c.value.replace(/,/g, ' ').trim()}`).join(', ');

export const ops: [string, string][] = [['=', 'is'], ['!=', 'is not'], ['~', 'contains'], ['!~', 'does not contain']];
export const nameOf = (key: string) => (key ? key[0].toUpperCase() + key.slice(1).replace(/[_-]/g, ' ') : '');

export function sayFilter(text: string, first: boolean): string {
  const list = readFilter(text);
  if (!list.length) return first ? 'Everything' : 'Everything that is left';
  return list.map((c, i) => `${i ? nameOf(c.key).toLowerCase() : nameOf(c.key)} ${ops.find(([o]) => o === c.op)?.[1]} ${c.value.split('|').map((v) => v.trim()).join(' or ')}`).join(', ');
}
