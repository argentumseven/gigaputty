// Text that highlighting rules paint outside of a terminal.
import { useEffect, useLayoutEffect, useReducer, useRef, type CSSProperties } from 'react';
import { api, type Rule } from './api';
import type { RuleList } from './highlight/client';
import { engine } from './term';

const css = (c?: string) => (!c ? undefined : c[0] === '#' ? c : `var(--${c})`);
export const lookOf = (r?: Rule): CSSProperties => {
  const st = r?.style ?? '';
  const [fg, bg] = st.includes('reverse') ? [css(r?.background) ?? 'var(--term)', css(r?.color) ?? 'var(--t)'] : [css(r?.color), css(r?.background)];
  return { color: fg, background: bg, fontWeight: st.includes('bold') ? 700 : undefined, textDecoration: st.includes('underline') ? 'underline' : undefined };
};

/** Text painted with rule sets, each up to a step. The last colours stay until new ones are ready. */
export function usePainted(sets: [id: string, step: number][], lines: string[], version: number) {
  const [, draw] = useReducer((n: number) => n + 1, 0);
  const list = useRef<RuleList | null>(null);
  const now = useRef(lines);
  now.current = lines;
  useEffect(() => {
    let current = true;
    void api.Rules(sets.map(([id, level]) => ({ id, level }))).then((rules) => {
      if (!current) return;
      const next = engine.add((rules ?? []) as Rule[]);
      engine.paint(next, now.current, () => {
        if (!current) return engine.remove(next);
        if (list.current) engine.remove(list.current);
        list.current = next;
        draw();
      });
    });
    return () => void (current = false);
  }, [sets.join(), version]);
  useEffect(() => {
    if (list.current) engine.paint(list.current, lines, draw);
  }, [lines]);
  useEffect(() => () => (list.current ? engine.remove(list.current) : undefined), []);
  return list.current;
}

export function Painted({ list, lines, selected, onRule, onWord, follow }: { list: RuleList | null; lines: string[]; selected?: string; /** Stay at the end while lines are added. */ follow?: boolean; onRule?: (set: string, id: string) => void; onWord?: (w: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const end = useRef(true);
  useLayoutEffect(() => {
    if (follow && end.current && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [lines, follow]);
  return (
    <div ref={box} onScroll={(e) => (end.current = e.currentTarget.scrollTop + e.currentTarget.clientHeight > e.currentTarget.scrollHeight - 30)} className="scr t" style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '9px 13px', fontSize: 12.5, lineHeight: 1.5 }}>
      {lines.map((line, y) => {
        const spans = list?.get(line) ?? [];
        const out = [];
        let at = 0;
        const plain = (to: number) => {
          if (!onWord) out.push(line.slice(at, to));
          else for (const m of line.slice(at, to).matchAll(/\s+|\S+/g)) out.push(<span key={at + m.index} onClick={m[0].trim() ? () => onWord(m[0]) : undefined} style={{ cursor: m[0].trim() ? 'pointer' : undefined }}>{m[0]}</span>);
          at = to;
        };
        for (const [a, b, i] of spans) {
          const r = list!.rules[i] as Rule;
          plain(a);
          const text = line.slice(a, b);
          const on = selected === `${r.set}/${r.id}`;
          out.push(<span key={a} title={r.description || r.name || r.id} onClick={() => (onWord ? onWord(text) : onRule?.(r.set!, r.id))} style={{ ...lookOf(r), cursor: onWord || onRule ? 'pointer' : undefined, borderRadius: 2, ...(on && { outline: '1.5px solid var(--acc)', outlineOffset: 1 }) }}>{text}</span>);
          at = b;
        }
        plain(line.length);
        return <div key={y} style={{ minHeight: '1.5em' }}>{out}</div>;
      })}
    </div>
  );
}
