// The rule editor: what "Advanced" opens. Built-in sets can be changed too,
// the changes are kept apart from them.
import { Fragment, useEffect, useMemo, useReducer, useRef, useState, type CSSProperties } from 'react';
import { api, type Rule, type Set as RuleSet } from './api';
import type { RuleList } from './highlight/client';
import { steps } from './Highlighting';
import { PatternEditor } from './regex/PatternEditor';
import { fromExample, print } from './regex/pieces';
import { attempt, focused, modeOf, saveSettings, set, toast, useApp } from './state';
import { engine, termOf } from './term';
import { Btn, Field, Ic, IconBtn, Moon, Range, Seg, Select, Sun, Switch, Text, useFocus } from './ui';

const css = (c?: string) => (!c ? undefined : c[0] === '#' ? c : `var(--${c})`);
const lookOf = (r?: Rule): CSSProperties => {
  const st = r?.style ?? '';
  const [fg, bg] = st.includes('reverse') ? [css(r?.background) ?? 'var(--term)', css(r?.color) ?? 'var(--t)'] : [css(r?.color), css(r?.background)];
  return { color: fg, background: bg, fontWeight: st.includes('bold') ? 700 : undefined, textDecoration: st.includes('underline') ? 'underline' : undefined };
};
const stepOf = (r: Rule, from = 1) => Math.max(r.level || 1, from, 1);
const isCollection = (s: RuleSet) => !s.builtin && !s.rules?.length && !!s.include;

/** Number of rules of a set with its includes, up to a step. */
function countRules(sets: RuleSet[], id: string, step: number, from = 1, seen = new Set<string>()): number {
  const s = sets.find((x) => x.id === id);
  if (!s || seen.has(id)) return 0;
  seen.add(id);
  return (s.rules ?? []).filter((r) => !r.disabled && stepOf(r, from) <= step).length + (s.include ?? []).reduce((n, i) => n + countRules(sets, i.id, step, Math.max(from, i.from ?? 1), seen), 0);
}

/** Sample text painted with a set. */
function usePainted(id: string, step: number, lines: string[], version: number) {
  const [, draw] = useReducer((n: number) => n + 1, 0);
  const list = useRef<RuleList | null>(null);
  useEffect(() => {
    let current = true;
    void api.Rules([{ id, level: step }]).then((rules) => {
      if (!current) return;
      const next = engine.add((rules ?? []) as Rule[]);
      engine.paint(next, lines, () => {
        if (!current) return engine.remove(next);
        if (list.current) engine.remove(list.current);
        list.current = next;
        draw();
      });
    });
    return () => void (current = false);
  }, [id, step, lines, version]);
  useEffect(() => () => (list.current ? engine.remove(list.current) : undefined), []);
  return list.current;
}

function Painted({ list, lines, selected, onRule, onWord }: { list: RuleList | null; lines: string[]; selected?: string; onRule: (set: string, id: string) => void; onWord?: (w: string) => void }) {
  return (
    <div className="scr t" style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '9px 13px', fontSize: 12.5, lineHeight: 1.5 }}>
      {lines.map((line, y) => {
        const spans = list?.get(line) ?? [];
        const out = [];
        let at = 0;
        const plain = (to: number) => {
          for (const m of line.slice(at, to).matchAll(/\s+|\S+/g)) out.push(<span key={at + m.index} onClick={onWord && m[0].trim() ? () => onWord(m[0]) : undefined} style={{ cursor: onWord && m[0].trim() ? 'pointer' : undefined }}>{m[0]}</span>);
          at = to;
        };
        for (const [a, b, i] of spans) {
          const r = list!.rules[i] as Rule;
          plain(a);
          const text = line.slice(a, b);
          const on = selected === `${r.set}/${r.id}`;
          out.push(<span key={a} title={r.description || r.name || r.id} onClick={() => (onWord ? onWord(text) : onRule(r.set!, r.id))} style={{ ...lookOf(r), cursor: 'pointer', borderRadius: 2, ...(on && { outline: '1.5px solid var(--acc)', outlineOffset: 1 }) }}>{text}</span>);
          at = b;
        }
        plain(line.length);
        return <div key={y} style={{ minHeight: '1.5em' }}>{out}</div>;
      })}
    </div>
  );
}

export function RuleEditor({ first }: { first: string }) {
  const root = useFocus();
  const s = useApp((x) => x);
  const sets = (s.rules.sets ?? []) as RuleSet[];
  const [id, setId] = useState(first);
  const [topic, setTopic] = useState('');
  const [rule, setRule] = useState('');
  const [step, setStep] = useState(5);
  const [own, setOwn] = useState<string[] | null>(null);
  const [typing, setTyping] = useState(false);
  const [right, setRight] = useState<'rule' | 'colours'>('rule');
  const [words, setWords] = useState(false);
  const x = sets.find((y) => y.id === id) ?? sets[0];
  const collection = isCollection(x);
  const go = (next: string, r = '') => {
    setId(next);
    const to = sets.find((y) => y.id === next);
    setTopic(to?.rules?.find((y) => y.id === r)?.topic || '');
    setRule(r);
    setRight('rule');
    setWords(false);
  };
  const groups: [string, RuleSet[]][] = [];
  for (const y of [...sets].sort((a, b) => a.name.localeCompare(b.name))) {
    const name = y.builtin ? (y.category === 'Network' || y.category === 'Security' ? 'Network' : 'Systems and tools') : 'Yours';
    const g = groups.find((z) => z[0] === name);
    if (g) g[1].push(y);
    else groups.push([name, [y]]);
  }
  groups.sort((a, b) => ['Yours', 'Network', 'Systems and tools'].indexOf(a[0]) - ['Yours', 'Network', 'Systems and tools'].indexOf(b[0]));
  const samples = (y: RuleSet, seen = new Set<string>()): string[] => (seen.has(y.id) ? [] : (seen.add(y.id), y.samples?.length ? y.samples : (y.include ?? []).flatMap((i) => { const z = sets.find((k) => k.id === i.id); return z ? samples(z, seen) : []; }).slice(0, 60)));
  const lines = useMemo(() => own ?? samples(x), [own, x]);
  const painted = usePainted(x.id, step, lines, s.rulesVersion);
  const full = usePainted(x.id, 5, lines, s.rulesVersion);
  const examples = useMemo(() => {
    const m = new Map<string, string>();
    for (const l of lines) for (const [a, b, i] of full?.get(l) ?? []) {
      const r = full!.rules[i];
      const t = l.slice(a, b).trim();
      if (t && !m.has(`${r.set}/${r.id}`)) m.set(`${r.set}/${r.id}`, t);
    }
    return m;
  }, [full, lines]);

  const rules = x.rules ?? [];
  const topics = [...new Set(rules.map((r) => r.topic || 'Other'))];
  const shown = rules.filter((r) => !topic || (r.topic || 'Other') === topic);
  const cur = rules.find((r) => r.id === rule);
  const save = (r: Rule) => attempt(api.SaveRule(x.id, r));
  const load = () => void attempt(api.PickFiles('Load .ini files', true)).then(async (paths) => {
    if (!paths?.length) return;
    const ids = await attempt(api.ImportRuleSets(paths, ''));
    if (!ids?.length) return;
    if (collection) await attempt(api.SaveRuleSet({ ...x, include: [...(x.include ?? []), ...ids.map((i) => ({ id: i }))] }));
    else go(ids[0]);
  });
  const text = (title: string, label: string, value: string, run: (v: string) => void) => set({ popup: { kind: 'text', title, label, value, run: (v) => v.trim() && run(v.trim()) } });
  const newRule = () => void attempt(api.SaveRule(x.id, { id: '', name: 'New rule', pattern: 'text', color: 'info', topic: topic || (x.builtin ? 'Yours' : undefined), level: 1 })).then((r) => r && (setTopic(topic || (x.builtin ? 'Yours' : '')), setRule(r), setRight('rule')));
  const tab = focused(s);
  const n = countRules(sets, x.id, step);
  const mode = modeOf(s);

  return (
    <div ref={root} tabIndex={-1} role="dialog" aria-label="Highlighting rules" className="overlay" onKeyDown={(e) => e.key === 'Escape' && !typing && !s.popup && (e.stopPropagation(), set({ dialog: null }))}>
      <header className="bar top">
        <h1>Highlighting</h1>
        <span className="g" style={{ flex: 1 }}>Rule sets, colours and patterns</span>
        <Btn onClick={() => void attempt(api.PickSave('Export as .ini', `${x.id}.ini`)).then(async (p) => {
          if (p && (await attempt(api.ExportRuleSet(x.id, p, '').then(() => true)))) toast(`Saved as ${p}`);
        })}>Export .ini</Btn>
        <Btn pri={right === 'colours'} onClick={() => setRight(right === 'colours' ? 'rule' : 'colours')}>Colours</Btn>
        <Seg label="Appearance" value={mode} onChange={(appearance) => saveSettings({ appearance })} options={[['light', <><Sun />Light</>], ['dark', <><Moon />Dark</>]]} />
        <Btn onClick={() => set({ dialog: null })}>Close</Btn>
      </header>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        <nav className="tile" aria-label="Rule sets" style={{ width: 226, flex: 'none', padding: 8, overflow: 'auto' }}>
          <div style={{ display: 'flex', gap: 6, padding: '0 0 6px' }}>
            <Btn onClick={load}>Load .ini</Btn>
            <Btn icon="plus" onClick={() => text('New collection', 'Name', '', (name) => void attempt(api.SaveRuleSet({ id: '', name, builtin: false, include: [{ id: x.id }], rules: [] })).then((i) => i && go(i)))}>Collection</Btn>
          </div>
          {groups.map(([name, l]) => (
            <Fragment key={name}>
              <div className="g" style={{ padding: '9px 9px 3px' }}>{name}</div>
              {l.map((y) => (
                <button key={y.id} className={'nav' + (y.id === x.id ? ' y' : '')} aria-current={y.id === x.id} title={y.description} onClick={() => go(y.id)} style={{ height: 26 }}>
                  {isCollection(y) && <Ic n="folder" s={13} />}
                  <span style={cut}>{y.name}</span>
                </button>
              ))}
            </Fragment>
          ))}
          <button className="nav" style={{ height: 26 }} onClick={() => text('New rule set', 'Name', '', (name) => void attempt(api.SaveRuleSet({ id: '', name, builtin: false, rules: [{ id: 'first', name: 'First rule', pattern: 'text', color: 'info', level: 1 }] })).then((i) => i && go(i, 'first')))}>
            <Ic n="plus" s={12} />New set
          </button>
        </nav>
        <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          <section className="tile" style={{ flex: collection ? 'none' : 1.25 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '10px 13px', borderBottom: '1px solid var(--line)', flexWrap: 'wrap' }}>
              <strong style={{ fontWeight: 600, fontSize: 16 }}>{x.name}</strong>
              <span className="g" style={{ flex: 1 }}>{collection ? 'Several files with one thoroughness slider' : x.builtin ? (rules.some((r) => r.overridden || r.own) ? 'Built in, with your changes' : 'Built in') : 'Yours'}</span>
              {x.builtin && rules.some((r) => r.overridden || r.own) && <Btn onClick={() => set({ popup: { kind: 'confirm', title: `Reset ${x.name}?`, text: 'All your changes to this set are dropped, your own rules in it too.', ok: 'Reset', danger: true, run: () => void attempt(api.ResetRuleSet(x.id)) } })}>Reset to built in</Btn>}
              {!x.builtin && <Btn onClick={() => text('Rename the set', 'Name', x.name, (name) => void attempt(api.SaveRuleSet({ ...x, name })))}>Rename</Btn>}
              {!x.builtin && <Btn onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${x.name}?`, text: 'The file is deleted.', ok: 'Delete', danger: true, run: () => (go('cisco-ios'), void attempt(api.DeleteRuleSet(x.id))) } })}>Delete</Btn>}
              {!collection && <Btn onClick={() => text('Copy the set', 'Name of the copy', `${x.name}, mine`, (name) => void attempt(api.DuplicateRuleSet(x.id, name)).then((i) => i && go(i)))}>Copy</Btn>}
              {collection ? <>
                <Btn pri onClick={load}>Load .ini files</Btn>
                <Select label="Add a set" value="" options={[['', 'Add a set…'], ...sets.filter((y) => y.id !== x.id && !x.include?.some((i) => i.id === y.id)).map((y) => [y.id, y.name] as [string, string])]} onChange={(i) => i && void attempt(api.SaveRuleSet({ ...x, include: [...(x.include ?? []), { id: i }] }))} style={{ width: 150, height: 29 }} />
              </> : <Btn icon="plus" onClick={newRule}>Rule</Btn>}
            </div>
            {collection ? <Collection x={x} sets={sets} step={step} open={go} /> : (
              <div style={{ flex: 1, minHeight: 0, display: 'flex' }}>
                <div style={{ width: 172, flex: 'none', borderRight: '1px solid var(--line)', overflow: 'auto', padding: 6 }}>
                  {[['', 'All rules', rules.length] as const, ...topics.map((t) => [t, t, rules.filter((r) => (r.topic || 'Other') === t).length] as const)].map(([k, name, c]) => (
                    <button key={k} className={'nav' + (topic === k ? ' y' : '')} onClick={() => setTopic(k)} style={{ height: 26, justifyContent: 'space-between' }}><span style={cut}>{name}</span><span className="g">{c}</span></button>
                  ))}
                  {x.include?.map((i) => <button key={i.id} className="nav g" title="Rules this set takes over" onClick={() => go(i.id)} style={{ height: 26 }}>+ {sets.find((y) => y.id === i.id)?.name ?? i.id}</button>)}
                </div>
                <div role="table" aria-label="Rules" style={{ flex: 1, minWidth: 0, overflow: 'auto' }}>
                  <div role="row" className="g" style={{ ...line, position: 'sticky', top: 0, background: 'var(--field)', zIndex: 1 }}><span>On</span><span>Rule</span><span>Example</span><span>Shown from step</span></div>
                  {shown.map((r) => (
                    <div role="row" key={r.id} aria-selected={r.id === rule} onClick={() => (setRule(r.id), setRight('rule'))} style={{ ...line, cursor: 'pointer', background: r.id === rule ? 'var(--sel)' : undefined, opacity: r.disabled ? 0.55 : 1 }}>
                      <span onClick={(e) => e.stopPropagation()}><Switch label={`Use ${r.name || r.id}`} on={!r.disabled} onChange={(on) => void save({ ...r, disabled: !on })} /></span>
                      <span title={r.description} style={cut}>{(r.name || r.id).replace(/-/g, ' ').replace(/^./, (c) => c.toUpperCase())}{(r.overridden || r.own) && <span className="info" title={r.own ? 'Your rule' : 'Changed by you'}> •</span>}</span>
                      <span className="t" style={{ ...cut, fontSize: 12 }}><span style={lookOf(r)}>{examples.get(`${x.id}/${r.id}`) ?? ''}</span></span>
                      <span style={{ display: 'flex', gap: 3 }} onClick={(e) => e.stopPropagation()}>{steps.map((name, i) => <button key={i} aria-label={`From step ${i + 1}, ${name}`} title={name} onClick={() => void save({ ...r, level: i + 1 })} style={{ width: 17, height: 17, borderRadius: 'min(var(--r),4px)', border: '1px solid var(--line)', background: i + 1 >= stepOf(r) ? 'var(--acc)' : 'var(--field)' }} />)}</span>
                    </div>
                  ))}
                  {!shown.length && <p className="g" style={{ padding: '0 13px' }}>No rules here.</p>}
                </div>
              </div>
            )}
          </section>
          <section className="tile" style={{ flex: 1 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 11, padding: '8px 13px', borderBottom: '1px solid var(--line)', flexWrap: 'wrap' }}>
              <strong style={{ fontWeight: 600 }}>Preview</strong>
              <span style={{ width: 170 }}><Range label="Thoroughness of the preview" value={step} onChange={setStep} /></span>
              <span style={{ width: 74 }}>{steps[step - 1]}</span>
              <span className="g" style={{ flex: 1, whiteSpace: 'nowrap' }}>{n} of {countRules(sets, x.id, 5)} rules</span>
              {own && <Btn onClick={() => setOwn(null)}>Sample</Btn>}
              {tab && <Btn onClick={() => setOwn(termOf(tab.id)?.lastLines(60) ?? null)}>Use this session</Btn>}
              <Btn pri={typing} onClick={() => setTyping(!typing)}>{typing ? 'Done' : 'Paste your own'}</Btn>
            </div>
            {typing ? <textarea className="f t" aria-label="Your own output" autoFocus value={lines.join('\n')} onChange={(e) => setOwn(e.target.value.split('\n').slice(0, 400))} spellCheck={false} style={{ flex: 1, border: 0, borderRadius: 0, padding: '9px 13px', resize: 'none', fontSize: 12.5, lineHeight: 1.5 }} />
              : <Painted list={painted} lines={lines} selected={`${x.id}/${rule}`} onRule={(a, b) => (a === x.id ? (setTopic(''), setRule(b), setRight('rule')) : go(a, b))} onWord={words && cur ? (w) => void save({ ...cur, literal: false, pattern: (cur.pattern === 'text' ? '' : cur.pattern + '\\s+') + fromWord(w) }) : undefined} />}
          </section>
        </div>
        {(right === 'colours' || !collection) && (
          <aside className="tile" style={{ width: 'min(31%,430px)', flex: 'none', overflow: 'auto', padding: 14, gap: 13 }}>
            {right === 'colours' ? <Colours /> : cur ? <RuleForm key={`${x.id}/${cur.id}`} set={x} r={cur} save={save} words={words} setWords={setWords} gone={() => setRule('')} /> : <p className="g" style={{ margin: 0 }}>Choose a rule in the list, or click a coloured word in the preview to see which rule did it.</p>}
          </aside>
        )}
      </div>
    </div>
  );
}
const line: CSSProperties = { display: 'grid', gridTemplateColumns: '38px minmax(90px,1.1fr) minmax(60px,1fr) 104px', gap: 12, alignItems: 'center', height: 30, padding: '0 13px', borderBottom: '1px solid var(--line)' };
const cut: CSSProperties = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' };
const fromWord = (w: string) => print([fromExample(w)]);

function RuleForm({ set: x, r, save, words, setWords, gone }: { set: RuleSet; r: Rule; save: (r: Rule) => Promise<unknown>; words: boolean; setWords: (on: boolean) => void; gone: () => void }) {
  const [d, setD] = useState(r);
  const [piece, setPiece] = useState(0);
  const palette = useApp((s) => s.rules.palette) ?? [];
  const timer = useRef(0);
  const pending = useRef<Rule | null>(null);
  // What comes from outside, from the list or the preview, wins unless something is being typed.
  useEffect(() => void (pending.current || setD(r)), [r]);
  const flush = () => {
    window.clearTimeout(timer.current);
    if (pending.current) void save(pending.current);
    pending.current = null;
  };
  useEffect(() => flush, []);
  let error = '';
  let groups = 0;
  if (!d.literal) {
    try {
      groups = new RegExp(d.pattern.replace(/^\(\?[ims]+\)/, '') + '|').exec('')!.length - 1;
    } catch (e) {
      error = String((e as Error).message).replace(/^Invalid regular expression: /, '');
    }
  }
  const edit = (p: Partial<Rule>) => {
    const next = { ...d, ...p };
    setD(next);
    window.clearTimeout(timer.current);
    pending.current = next;
    if ((p.pattern ?? 'x') === '') return;
    timer.current = window.setTimeout(flush, 'pattern' in p || 'name' in p ? 450 : 60);
  };
  const style = (name: string) => {
    const l = (d.style ?? '').split(',').filter(Boolean);
    edit({ style: (l.includes(name) ? l.filter((y) => y !== name) : [...l, name]).join(',') });
  };
  const has = (name: string) => (d.style ?? '').includes(name);
  const [back, setBack] = useState(false);
  const now = back ? d.background : d.color;
  return (
    <>
      <Field label="Name"><Text value={d.name ?? ''} placeholder={d.id} onChange={(name) => edit({ name })} /></Field>
      {d.description && <span className="g">{d.description}</span>}
      {d.literal
        ? <Field label="Text"><Text mono value={d.pattern} onChange={(pattern) => edit({ pattern })} /></Field>
        : <PatternEditor names={false} value={d.pattern} onChange={(pattern) => edit({ pattern })} selected={piece} onSelect={setPiece} head={<span className={error ? 'bad' : 'g'} style={{ whiteSpace: 'normal' }}>{error || 'Pattern'}</span>} />}
      <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap' }}>
        {!d.literal && <Switch on={words} onChange={setWords}>Click words in the preview to add them</Switch>}
        <Switch on={!!d.matchCase} onChange={(matchCase) => edit({ matchCase })}>Match case</Switch>
      </div>
      {groups > 0 && <Field label="Colour"><Select value={String(d.group ?? 0)} options={[['0', 'Everything that matches'], ...Array.from({ length: groups }, (_, i) => [String(i + 1), `Only the part in bracket ${i + 1}`] as [string, string])]} onChange={(g) => edit({ group: +g || undefined })} /></Field>}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8, borderTop: '1px solid var(--line)', paddingTop: 13 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <Seg label="What to colour" value={back ? 'b' : 't'} onChange={(v) => setBack(v === 'b')} options={[['t', 'Text'], ['b', 'Background']]} />
          <span className="g">{palette.find((c) => c.name === now)?.label ?? (now || 'None')}</span>
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 7 }}>
          {palette.map((c) => <button key={c.name} aria-label={c.label} title={c.label} aria-pressed={now === c.name} onClick={() => edit(back ? { background: c.name } : { color: c.name })} style={{ ...swatch, background: `var(--${c.name})`, ...(now === c.name && ring) }} />)}
          <label title="Any colour" style={{ ...swatch, display: 'grid', placeItems: 'center', border: '1px dashed var(--sub)', position: 'relative', ...(now?.[0] === '#' && { background: now, ...ring }) }}>
            {now?.[0] !== '#' && '+'}
            <input type="color" aria-label="Any colour" value={now?.[0] === '#' ? now : '#ff8800'} onChange={(e) => edit(back ? { background: e.target.value } : { color: e.target.value })} style={{ position: 'absolute', inset: 0, opacity: 0, cursor: 'pointer' }} />
          </label>
          {back && <Btn style={{ height: 27 }} onClick={() => edit({ background: '' })}>None</Btn>}
        </div>
        <div style={{ display: 'flex', gap: 7 }}>
          {([['bold', 'Bold', { fontWeight: 700 }], ['underline', 'Underline', { textDecoration: 'underline' }], ['reverse', 'Reversed', {}]] as const).map(([k, name, st]) => <Btn key={k} pri={has(k)} style={st} onClick={() => style(k)}>{name}</Btn>)}
        </div>
      </div>
      <Field label={`Shown from step: ${steps[(d.level || 1) - 1]}`}><Seg label="Shown from step" value={String(d.level || 1)} onChange={(v) => edit({ level: +v })} options={steps.map((_, i) => [String(i + 1), String(i + 1)])} /></Field>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        {(d.own || !x.builtin) && <Btn onClick={() => (window.clearTimeout(timer.current), (pending.current = null), gone(), void attempt(api.DeleteRule(x.id, r.id)))}>Delete rule</Btn>}
        {r.overridden && <Btn onClick={() => (window.clearTimeout(timer.current), (pending.current = null), void attempt(api.DeleteRule(x.id, r.id)))}>Restore the original</Btn>}
      </div>
      {x.builtin && !d.own && <span className="g">Your changes are kept as your own version on top of the built-in set.</span>}
    </>
  );
}
const swatch: CSSProperties = { width: 27, height: 27, borderRadius: 'min(var(--r),6px)' };
const ring: CSSProperties = { outline: '2px solid var(--ink)', outlineOffset: 2 };

function Collection({ x, sets, step, open }: { x: RuleSet; sets: RuleSet[]; step: number; open: (id: string) => void }) {
  const list = x.include ?? [];
  const put = (include: typeof list) => void attempt(api.SaveRuleSet({ ...x, include }));
  const cols: CSSProperties = { display: 'grid', gridTemplateColumns: '26px minmax(120px,1.4fr) 50px repeat(5,minmax(0,1fr)) 26px', gap: 5, alignItems: 'center', padding: '6px 13px', borderBottom: '1px solid var(--line)' };
  return (
    <div style={{ overflow: 'auto' }}>
      <div className="g" style={cols}><span /><span>File, top wins</span><span>Rules</span>{steps.map((n, i) => <span key={n} style={{ textAlign: 'center' }}>{i + 1} {n}</span>)}<span /></div>
      {list.map((inc, i) => (
        <div key={inc.id} style={cols}>
          <IconBtn icon="up" size={22} label={`Move ${inc.id} up`} onClick={() => { if (!i) return; const l = [...list]; [l[i - 1], l[i]] = [l[i], l[i - 1]]; put(l); }} />
          <button onClick={() => open(inc.id)} style={{ ...cut, textAlign: 'left' }}>{sets.find((y) => y.id === inc.id)?.name ?? `${inc.id} is missing`}</button>
          <span className="g">{countRules(sets, inc.id, 5)}</span>
          {steps.map((name, k) => {
            const on = k + 1 >= (inc.from ?? 1);
            return <button key={k} aria-label={`${inc.id} from step ${k + 1}, ${name}`} aria-pressed={on} onClick={() => put(list.map((y, m) => (m === i ? { ...y, from: k + 1 } : y)))} style={{ height: 25, textAlign: 'center', borderRadius: 'min(var(--r),6px)', border: '1px solid var(--line)', background: !on ? 'var(--field)' : k + 1 <= step ? 'var(--fill)' : 'var(--sel)', color: on && k + 1 <= step ? 'var(--on)' : undefined }}>{on ? countRules(sets, inc.id, k + 1, inc.from ?? 1) : ''}</button>;
          })}
          <IconBtn icon="x" size={22} label={`Remove ${inc.id}`} onClick={() => put(list.filter((_, m) => m !== i))} />
        </div>
      ))}
      <p className="g" style={{ margin: 0, padding: '10px 13px' }}>Click a step to choose where a file starts to show. Rules that have their own step inside the file keep it.</p>
    </div>
  );
}

function Colours() {
  const palette = useApp((s) => s.rules.palette) ?? [];
  const box = (name: string, value: string, run: (v: string) => void) => (
    <label title={value} style={{ width: 34, height: 23, borderRadius: 5, background: value, border: '1px solid var(--line)', position: 'relative', cursor: 'pointer' }}>
      <input type="color" aria-label={name} defaultValue={value} onBlur={(e) => e.target.value !== value && run(e.target.value)} onChange={(e) => { const v = e.target.value; const el = e.target; window.clearTimeout(+(el.dataset.t ?? 0)); el.dataset.t = String(window.setTimeout(() => run(v), 250)); }} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', opacity: 0, cursor: 'pointer' }} />
    </label>
  );
  return (
    <>
      <strong style={{ fontWeight: 600, fontSize: 15 }}>Colours of the rules</strong>
      <span className="g">Every rule that uses a colour follows. The left one is for dark terminals, the right one for light.</span>
      <div>
        {palette.map((c) => (
          <div key={c.name} style={{ display: 'flex', alignItems: 'center', gap: 8, height: 33, borderBottom: '1px solid var(--line)' }}>
            <span className={c.name} style={{ flex: 1, fontWeight: 600 }}>{c.label}</span>
            {c.changed && <Btn style={{ height: 23, padding: '0 8px' }} onClick={() => void attempt(api.SetPaletteColor(c.name, '', ''))}>Reset</Btn>}
            {box(`${c.label}, dark`, c.dark, (v) => void attempt(api.SetPaletteColor(c.name, v, c.light)))}
            {box(`${c.label}, light`, c.light, (v) => void attempt(api.SetPaletteColor(c.name, c.dark, v)))}
          </div>
        ))}
      </div>
    </>
  );
}
