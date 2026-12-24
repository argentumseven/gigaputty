import type { Session } from './api';

export const level = /^crit(?:icality)?(?::|>=|=)(\d+)$/;

/** Words of the filter. crit:7 finds the devices with 7 and higher, crit:0 those without a level. */
export function matches(x: Session, words: string[]): boolean {
  const text = [x.name, x.host, x.folder, x.username, ...(x.tags ?? [])].join(' ').toLowerCase();
  return words.every((w) => {
    const m = w.match(level);
    return m ? (+m[1] ? (x.criticality ?? 0) >= +m[1] : !x.criticality) : text.includes(w);
  });
}
