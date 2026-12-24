import { useState, type ReactNode } from 'react';
import { Btn, Field, Ic, Seg, Select, Text } from '../ui';
import { choices, describe, escapeText, fromExample, knownPieces, locate, parse, plainText, print, printPiece, repeatOf, rewrap, unwrap, withName, withRepeat, type Pattern, type Piece } from './pieces';

/** Bubble colours in order. The sample uses the same ones. */
const colours = ['info', 'good', 'warn', 'keyword', 'address', 'user', 'route'];
const colour = (i: number) => `var(--${colours[i % colours.length]})`;

export const tryParse = (text: string): { ok: Pattern; error: string } => {
  try {
    const p = parse(text);
    // a|b at the top is one bubble with two choices.
    return { ok: p.length > 1 ? [[{ kind: 'group', src: '', q: '', open: '(?:', alts: p }]] : p, error: '' };
  } catch (e) {
    return { ok: [], error: (e as Error).message };
  }
};

/** A pattern in a few words, for the bubble in the macro. */
export function patternWords(text: string): string {
  const { ok, error } = tryParse(text);
  if (error) return text;
  const list = ok[0] ?? [];
  const say = (p: Piece) => {
    const u = unwrap(p);
    return describe(u.inner).label + (u.name ? ` as ${u.name}` : '');
  };
  const kept = list.filter((p) => unwrap(p).name);
  const s = (list.length > 3 && kept.length ? kept : list).map(say).join(' ') || 'nothing';
  return s.length > 60 ? s.slice(0, 58) + '…' : s;
}

const only = (list: Piece[]) => print([list]);
const plain = (alts: Piece[][]) => alts.every((a) => a.every((p) => p.kind === 'text' && !p.q));
const choosable = ['(', '(?:', '(?=', '(?!', '(?<=', '(?<!'];

interface Props { value: string; onChange: (v: string) => void; names?: boolean; head?: ReactNode; selected: number; onSelect: (i: number) => void }

/** A regular expression as bubbles, with a text view for those who prefer it. */
export function PatternEditor({ value, onChange, names = true, head, selected, onSelect }: Props) {
  const [text, setText] = useState(false);
  const [path, setPath] = useState<[piece: number, alt: number][]>([]);
  const [drag, setDrag] = useState<number | null>(null);
  const { ok, error } = tryParse(value);

  // Walk into the groups that were opened.
  const chain: Piece[][] = [ok[0] ?? []];
  const trail: string[] = [];
  for (const [i, a] of path) {
    const p = chain[chain.length - 1][i];
    if (p?.kind !== 'group' || !p.alts![a]) break;
    chain.push(p.alts![a]);
    trail.push(unwrap(p).name || describe(p).label);
  }
  const depth = chain.length - 1;
  const list = chain[depth];
  const at = Math.min(selected, list.length - 1);
  const cur = list[at] as Piece | undefined;
  const put = (l: Piece[], sel = at) => {
    let done = l;
    for (let d = depth - 1; d >= 0; d--) {
      const [i, a] = path[d];
      done = chain[d].map((p, k) => (k === i ? { ...p, alts: p.alts!.map((x, n) => (n === a ? done : x)) } : p));
    }
    // A single choice at the top goes back to a|b without brackets.
    const top = parse(value).length > 1 && done.length === 1 && done[0].kind === 'group' && done[0].open === '(?:' && !done[0].q ? done[0].alts! : [done];
    onChange(print(top));
    onSelect(Math.max(0, sel));
  };
  const u = cur ? unwrap(cur) : null;
  const inner = u?.inner;
  const setInner = (p: Piece) => put(list.map((x, i) => (i === at ? rewrap(cur!, p) : x)));
  const insert = (src: string) => {
    setText(false);
    put([...list.slice(0, at + 1), ...parse(src)[0], ...list.slice(at + 1)], at + 1);
  };
  const move = (a: number, b: number) => {
    if (b < 0 || b >= list.length) return;
    const l = [...list];
    l.splice(b, 0, l.splice(a, 1)[0]);
    put(l, b);
  };
  const same = inner && choices.find((c) => c.src === printPiece(inner) || (inner.src !== '' && c.src === inner.src));
  const isChoices = inner?.kind === 'group' && (choosable.includes(inner.open!) || !!u!.name) && plain(inner.alts!);
  const r = repeatOf(inner?.q ?? '');
  const long = inner && ['class', 'any', 'set'].includes(inner.kind);
  const rep = r.min === 1 && r.max === 1 ? 'one' : r.min === 0 && r.max === 1 ? (long ? 'any' : 'opt') : r.max === -1 && r.min === 1 ? 'some' : r.max === -1 && !r.min ? 'any' : 'n';
  const setRep = (k: string) => {
    const [min, max] = { one: [1, 1], opt: [0, 1], some: [1, -1], any: [0, -1], n: [2, 2] }[k]!;
    setInner(withRepeat(inner!, { min, max, lazy: max === -1 && r.lazy }));
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        {head}
        <span style={{ flex: 1 }} />
        {cur && !text && (
          <span style={{ display: 'flex', gap: 5 }}>
            <Btn label="Move bubble left" onClick={() => move(at, at - 1)}>←</Btn>
            <Btn label="Move bubble right" onClick={() => move(at, at + 1)}>→</Btn>
            <Btn onClick={() => put(list.filter((_, i) => i !== at), at - 1)}>Remove</Btn>
          </span>
        )}
        <Seg label="Show the pattern as" value={text || error ? 'text' : 'bubbles'} options={[['bubbles', 'Bubbles'], ['text', 'Regex text']]} onChange={(v) => (setText(v === 'text'), setPath([]))} />
      </div>
      {text || error ? (
        <>
          <Text mono label="Regular expression" value={value} onChange={(v) => (onChange(v), onSelect(0), setText(true))} style={{ height: 44 }} />
          <span className={error ? 'bad' : 'g'}>{error || 'Becomes bubbles as you type.'}</span>
        </>
      ) : (
        <>
          {depth > 0 && (
            <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
              <Btn onClick={() => (onSelect(path[depth - 1][0]), setPath(path.slice(0, depth - 1)))}>← Back</Btn>
              <span className="g">Inside {trail.join(', ')}</span>
            </div>
          )}
          <div role="listbox" aria-label="Pattern" aria-orientation="horizontal" style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center', minHeight: 46, padding: '7px 9px', border: '1px solid var(--line)', borderRadius: 'min(var(--r),8px)', background: 'var(--field)' }}>
            {list.map((p, i) => {
              const x = unwrap(p);
              const d = describe(x.inner);
              return (
                <button
                  type="button" key={i} role="option" aria-selected={i === at} draggable title={printPiece(p)}
                  onClick={() => onSelect(i)}
                  onDragStart={(e) => (e.dataTransfer.setData('text/plain', printPiece(p)), (e.dataTransfer.effectAllowed = 'move'), setDrag(i), onSelect(i))}
                  onDragEnter={() => drag !== null && drag !== i && (move(drag, i), setDrag(i))}
                  onDragOver={(e) => e.preventDefault()}
                  onDragEnd={() => setDrag(null)}
                  onKeyDown={(e) => (e.key === 'Delete' || e.key === 'Backspace') && put(list.filter((_, k) => k !== i), i - 1)}
                  className="bubble" style={{ background: colour(i), outline: i === at ? '2px solid var(--ink)' : 'none', opacity: drag === i ? 0.5 : 1, cursor: 'grab' }}
                >
                  {x.name && <span style={{ padding: '1px 7px', marginLeft: -6, borderRadius: 9, background: 'var(--field)', color: colour(i) }}>{x.name}</span>}
                  <span style={{ maxWidth: 260, overflow: 'hidden', textOverflow: 'ellipsis' }}>{d.label}</span>
                  {d.note && <span style={{ fontWeight: 500 }}>{d.note}</span>}
                </button>
              );
            })}
            {!list.length && <span className="g">Click a piece below, or a word in the sample.</span>}
          </div>
          {cur && inner && (
            <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end', border: '1px solid var(--line)', borderLeft: `4px solid ${colour(at)}`, borderRadius: 'min(var(--r),8px)', background: 'var(--raise)', padding: '10px 12px' }}>
              <Field label="This bubble matches" style={{ width: 172 }}>
                <Select
                  value={same?.src ?? ''}
                  options={[...(same ? [] : [['', inner.kind === 'text' ? 'Text…' : isChoices ? 'One of…' : describe(inner).label.slice(0, 40)] as [string, string]]), ...choices.map((c) => [c.src, c.label] as [string, string])]}
                  onChange={(src) => src && setInner(parse(src)[0][0])}
                />
              </Field>
              {(inner.kind === 'text' || inner.kind === 'set') && (
                <Field label={inner.kind === 'text' ? 'Text' : inner.src.startsWith('[^') ? 'Every character except' : 'Characters'} style={{ width: 150 }}>
                  <Text
                    mono value={inner.kind === 'text' ? plainText(inner.src) : inner.src.replace(/^\[\^?|\]$/g, '')}
                    onChange={(t) => {
                      if (!t) return;
                      if (inner.kind === 'text') return setInner(withRepeat({ kind: 'text', src: escapeText(t), q: '' }, r));
                      const n = tryParse(`[${inner.src.startsWith('[^') ? '^' : ''}${t}]`);
                      if (!n.error && n.ok[0].length === 1) setInner({ ...inner, src: n.ok[0][0].src });
                    }}
                  />
                </Field>
              )}
              {isChoices && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                  <span className="g">{inner.alts!.length > 1 ? 'Any one of' : 'Text'}</span>
                  <span style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                    {inner.alts!.map((a, i) => (
                      <span key={i} style={{ display: 'flex', alignItems: 'center', border: '1px solid var(--line)', borderRadius: 'min(var(--r),7px)', background: 'var(--field)' }}>
                        <input className="m" aria-label={`Choice ${i + 1}`} spellCheck={false} value={plainText(only(a))} onChange={(e) => setInner({ ...inner, alts: inner.alts!.map((b, k) => (k === i ? (e.target.value ? parse(escapeText(e.target.value))[0] : []) : b)) })} style={{ width: 84, height: 29, padding: '0 0 0 9px' }} />
                        {inner.alts!.length > 1 && (
                          <button type="button" aria-label={`Remove choice ${i + 1}`} className="g" onClick={() => setInner({ ...inner, alts: inner.alts!.filter((_, k) => k !== i) })} style={{ padding: '0 7px' }}>
                            <Ic n="x" s={11} />
                          </button>
                        )}
                      </span>
                    ))}
                    <Btn icon="plus" onClick={() => setInner({ ...inner, alts: [...inner.alts!, parse('text')[0]] })}>Choice</Btn>
                  </span>
                </div>
              )}
              {inner.kind === 'group' && !isChoices && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                  <span className="g">Made of</span>
                  <span style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                    {inner.alts!.map((a, i) => (
                      <Btn
                        key={i} style={{ maxWidth: 230, overflow: 'hidden' }}
                        onClick={() => {
                          // A named bubble around a group is opened in one go.
                          setPath([...path.slice(0, depth), ...(inner === cur ? [] : [[at, 0] as [number, number]]), [inner === cur ? at : 0, i]]);
                          onSelect(0);
                        }}
                      >
                        {inner.alts!.length > 1 ? `Open choice ${i + 1}` : 'Open'}: {a.map((p) => describe(p).label).join(' ').slice(0, 24) || 'nothing'}
                      </Btn>
                    ))}
                  </span>
                </div>
              )}
              {inner.kind !== 'edge' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                  <span className="g">{long ? 'How long' : 'How many'}</span>
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                    <Seg label={long ? 'How long' : 'How many'} value={rep} onChange={setRep} options={long ? [['one', 'One character'], ['some', 'Any length'], ['any', 'May be empty'], ['n', 'Exactly']] : [['one', 'One'], ['opt', 'Optional'], ['some', '1 or more'], ['any', 'Any number'], ['n', 'Exactly']]} />
                    {rep === 'n' && <Count key={inner.q} min={r.min} max={r.max} onChange={(min, max) => setInner(withRepeat(inner, { min, max, lazy: false }))} />}
                  </div>
                </div>
              )}
              {names && inner.kind !== 'edge' && (
                <Field label="Keep it as" style={{ width: 104 }}>
                  <Text mono placeholder="name" value={u!.name} onChange={(v) => put([...list.slice(0, at), ...withName(cur, v.replace(/\W/g, '').replace(/^\d+/, '')), ...list.slice(at + 1)])} />
                </Field>
              )}
            </div>
          )}
        </>
      )}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        {['Common', 'Network', 'More', 'Position'].map((g) => (
          <div key={g} style={{ display: 'grid', gridTemplateColumns: '62px minmax(0,1fr)' }}>
            <span className="g" style={{ lineHeight: '26px' }}>{g}</span>
            <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {choices.filter((c) => c.group === g).map((c) => (
                <Btn key={c.label} onClick={() => insert(c.src)} style={{ height: 26, borderRadius: 13, padding: '0 10px' }} disabled={!!error}>{c.label}</Btn>
              ))}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

function Count({ min, max, onChange }: { min: number; max: number; onChange: (min: number, max: number) => void }) {
  const [v, setV] = useState(min === max ? String(min) : `${min}-${max < 0 ? '' : max}`);
  return (
    <Text
      label="Count, for example 3 or 2-5" value={v} style={{ width: 56, height: 29 }}
      onChange={(t) => {
        setV(t);
        const m = /^(\d{1,4})(-(\d{0,4}))?$/.exec(t.trim());
        if (m && (!m[3] || +m[3] >= +m[1])) onChange(+m[1], m[2] === undefined ? +m[1] : m[3] ? +m[3] : -1);
      }}
    />
  );
}

/** What the names of a pattern hold after its first match in the lines. */
export function captured(value: string, lines: string[]): { found: boolean; names: [string, string][] } {
  const { ok, error } = tryParse(value);
  if (error || !value) return { found: false, names: [] };
  for (const line of lines) {
    const r = locate(ok, line);
    if (!r?.matches.length) continue;
    const m = new RegExp(print(ok).replace(/^\(\?i\)/, ''), 'i').exec(line);
    return { found: true, names: Object.entries(m?.groups ?? {}).filter((x): x is [string, string] => x[1] !== undefined) };
  }
  return { found: false, names: [] };
}

/** Sample output. Matches carry the colour of their bubble; clicking a word adds a bubble for text like it. */
export function Sample({ lines, value, onAdd }: { lines: string[]; value: string; onAdd: (src: string) => void }) {
  const [last, setLast] = useState<[number, number] | null>(null);
  const { ok, error } = tryParse(value);
  return (
    <div className="t" style={{ fontSize: 12, lineHeight: 1.75 }}>
      {lines.map((line, y) => {
        const own = new Int16Array(line.length).fill(-1);
        for (const h of (!error && value && locate(ok, line)?.hits) || []) own.fill(h.piece, h.start, h.end);
        const out: ReactNode[] = [];
        for (const m of line.matchAll(/\s+|\S+/g)) {
          const start = m.index;
          const end = start + m[0].length;
          const pick = () => {
            if (!m[0].trim()) return;
            const gap = last && last[0] === y && last[1] < start && value ? line.slice(last[1], start) : '';
            onAdd((gap ? (gap.trim() ? '.*?' : '\\s+') : '') + only(fromExample(m[0])));
            setLast([y, end]);
          };
          for (let i = start; i < end; ) {
            let j = i + 1;
            while (j < end && own[j] === own[i]) j++;
            out.push(
              <span key={i} onClick={pick} style={{ cursor: 'pointer', borderRadius: 3, ...(own[i] >= 0 && { background: colour(own[i]), color: 'var(--term)' }) }}>
                {line.slice(i, j)}
              </span>,
            );
            i = j;
          }
        }
        return <div key={y} style={{ minHeight: '1.75em' }}>{out}</div>;
      })}
    </div>
  );
}

export { knownPieces };
