// Two outputs side by side. It says what differs, and leaves to people what that means.
import { Fragment, useMemo, useRef, useState } from 'react';
import { api } from './api';
import { clipboard, copy } from './bridge';
import { clean } from './clean';
import { compare, keyFor, linesOf, pieces, report } from './diff';
import * as L from './layout';
import { attempt, focused, get, set, spaceOf, toast, useApp, type Sample } from './state';
import { termOf } from './term';
import { Btn, Field, IconBtn, Modal, Select, Switch, Text } from './ui';

const most = 20;
const newId = () => Math.random().toString(36).slice(2);
const at = () => new Date().toLocaleTimeString();

/** What a terminal has to compare: what is selected, else what came since the last command. */
export function sampleOf(tab: string, what?: 'selection' | 'last' | 'all'): Sample | null {
  const t = termOf(tab);
  const name = get().tabs[tab]?.session.name || get().tabs[tab]?.session.host || 'Session';
  if (!t) return null;
  const chosen = t.term.getSelection();
  if (chosen.trim() && (!what || what === 'selection')) return { id: newId(), name: `${name}, the selection, ${at()}`, text: chosen };
  const last = t.lastOutput();
  if (last && (!what || what === 'last')) return { id: newId(), name: `${name}, ${last.title}, ${at()}`, text: last.text };
  if (what && what !== 'all') return null;
  const all = t.everything();
  return all.trim() ? { id: newId(), name: `${name}, everything, ${at()}`, text: all } : null;
}

/** Remembers an output until the program ends. Nothing is written to the disk. */
export function keepOutput(tab: string) {
  const x = sampleOf(tab);
  if (!x) return toast('There is no output yet.');
  set((s) => ({ kept: [x, ...s.kept].slice(0, most) }));
  const n = linesOf(x.text).length;
  toast(`Kept ${n === 1 ? 'one line' : `${n.toLocaleString()} lines`} of ${x.name}. "Compare outputs" shows what is different later.`);
}

export function CompareDialog({ first, ignore = '' }: { first?: [Sample, Sample]; ignore?: string }) {
  const kept = useApp((s) => s.kept);
  const tabs = useApp((s) => s.tabs);
  const [own, setOwn] = useState<Sample[]>([]);
  const here = useMemo(() => {
    const s = get();
    const now = focused(s);
    const others = L.leaves(spaceOf(s).root).map((l) => l.active).filter((t) => t !== now?.id && s.tabs[t]);
    const right = now && sampleOf(now.id);
    const left = s.kept[0] ?? (others[0] ? sampleOf(others[0]) : null);
    return { left, right };
  }, []);
  const [sides, setSides] = useState<[Sample | null, Sample | null]>(first ?? [here.left, here.right]);
  const [few, setFew] = useState(true);
  const [spaces, setSpaces] = useState(!first);
  const [pattern, setPattern] = useState(ignore);
  const [open, setOpen] = useState<number[]>([]);
  const [rows, setRows] = useState(2000);
  const box = useRef<HTMLDivElement>(null);
  const put = (side: 0 | 1, x: Sample | null) => (setSides((s) => (side ? [s[0], x] : [x, s[1]])), setOpen([]), setRows(2000));

  const key = useMemo(() => keyFor({ spaces, pattern }), [spaces, pattern]);
  const [a, b] = useMemo(() => sides.map((x) => (x ? linesOf(x.text) : [])), [sides]);
  const list = useMemo(() => (sides[0] && sides[1] ? compare(a, b, key ?? undefined) : []), [a, b, key]);
  const differ = list.filter((p) => !p.same).length;
  // Runs of lines that are the same are folded, but for two lines around each difference.
  const parts = useMemo(() => {
    const show = new Uint8Array(list.length);
    list.forEach((p, i) => { if (!few || !p.same) for (let k = Math.max(0, i - 2); k <= Math.min(list.length - 1, i + 2); k++) show[k] = 1; });
    const out: { from: number; to: number; fold: boolean }[] = [];
    for (let i = 0; i < list.length;) {
      let k = i;
      while (k < list.length && show[k] === show[i]) k++;
      out.push({ from: i, to: k, fold: !show[i] && k - i > 1 });
      i = k;
    }
    return out;
  }, [list, few]);

  const choose = async (side: 0 | 1, id: string) => {
    const found = [...kept, ...own, ...sides].find((x) => x?.id === id);
    if (found) return put(side, found);
    let x: Sample | null = null;
    if (id === 'clipboard') {
      const text = clean(await clipboard().catch(() => '')).text;
      if (!text.trim()) return toast('The clipboard holds no text.');
      x = { id: newId(), name: `The clipboard, ${at()}`, text };
    } else if (id === 'file') {
      const f = await attempt(api.OpenText('A text to compare'));
      if (f?.name) x = { id: newId(), name: f.name, text: clean(f.text).text };
    } else {
      const [, tab, what] = id.split(' ');
      x = sampleOf(tab, what as 'last');
      if (!x) return toast('There is nothing to compare there.');
    }
    if (x) (setOwn((l) => [x, ...l]), put(side, x));
  };
  const options = (now: Sample | null): [string, string][] => {
    const samples = [...new Map([...kept, ...own, ...sides.filter((x): x is Sample => !!x)].map((x) => [x.id, x])).values()];
    const live = Object.values(tabs).filter((t) => termOf(t.id)).flatMap((t): [string, string][] => {
      const n = t.session.name || t.session.host || 'Session';
      const term = termOf(t.id)!;
      const last = term.lastOutput();
      return [...(term.term.hasSelection() ? [[`tab ${t.id} selection`, `${n}: the selection`] as [string, string]] : []), ...(last ? [[`tab ${t.id} last`, `${n}: ${last.title}`] as [string, string]] : []), [`tab ${t.id} all`, `${n}: everything`]];
    });
    return [...(now ? [] : [['', 'Choose…'] as [string, string]]), ...samples.map((x): [string, string] => [x.id, x.name]), ...live, ['clipboard', 'The clipboard'], ['file', 'A file…']];
  };
  const step = (by: number) => {
    const all = [...(box.current?.querySelectorAll<HTMLElement>('[data-first]') ?? [])];
    const top = box.current!.scrollTop + 40;
    const to = by > 0 ? all.find((e) => e.offsetTop > top + 4) ?? all[0] : all.findLast((e) => e.offsetTop < top - 4) ?? all.at(-1);
    if (to) box.current!.scrollTop = to.offsetTop - 40;
  };
  const close = () => set({ dialog: null });
  const names: [string, string] = [sides[0]?.name ?? '', sides[1]?.name ?? ''];
  let left = rows;
  const line = (i: number) => {
    const p = list[i];
    const [x, y] = p.a && p.b && !p.same ? pieces(a[p.a - 1], b[p.b - 1]) : [null, null];
    const half = (n: number, text: string, parts: [string, boolean][] | null) => <>
      <span className="n">{n || ''}</span>
      <span className={'t' + (p.same ? '' : n ? ' y' : ' none')}>{parts ? parts.map(([w, c], k) => (c ? <mark key={k}>{w}</mark> : <Fragment key={k}>{w}</Fragment>)) : text}</span>
    </>;
    return <div key={i} data-first={!p.same && (!i || list[i - 1].same) ? '' : undefined}>{half(p.a, p.a ? a[p.a - 1] : '', x)}{half(p.b, p.b ? b[p.b - 1] : '', y)}</div>;
  };
  return (
    <Modal width={1560} title="Compare outputs" onClose={close} foot={<>
      <span className="g" style={{ flex: 1, alignSelf: 'center' }}>Kept outputs are only in memory, the last {most}, until the program ends.</span>
      {kept.length > 0 && <Btn onClick={() => (set({ kept: [] }), toast('The kept outputs are forgotten'))}>Forget them</Btn>}
      <Btn disabled={!differ} onClick={() => void copy(report(a, b, list, names)).then(() => toast('The differences are in the clipboard'))}>Copy the differences</Btn><Btn pri onClick={close}>Done</Btn>
    </>}>
      <div style={{ display: 'grid', gridTemplateColumns: 'minmax(0,1fr) auto minmax(0,1fr)', gap: 8, alignItems: 'end' }}>
        <Field label="Left"><Select label="Left" value={sides[0]?.id ?? ''} options={options(sides[0])} onChange={(id) => void choose(0, id)} /></Field>
        <Btn style={{ height: 31 }} label="Swap the two sides" onClick={() => (setSides([sides[1], sides[0]]), setOpen([]))}>Swap</Btn>
        <Field label="Right"><Select label="Right" value={sides[1]?.id ?? ''} options={options(sides[1])} onChange={(id) => void choose(1, id)} /></Field>
      </div>
      <div style={{ display: 'flex', gap: '8px 18px', alignItems: 'center', flexWrap: 'wrap' }}>
        <Switch on={few} onChange={(v) => (setFew(v), setOpen([]))}>Only differences</Switch>
        <Switch on={spaces} onChange={setSpaces}>Ignore spacing</Switch>
        <Text mono label="Ignore what matches" placeholder="Ignore a pattern, such as uptime is .*" value={pattern} onChange={setPattern} style={{ flex: '1 1 220px', height: 29 }} />
        <strong aria-live="polite" className={key ? '' : 'warn'} style={{ fontWeight: 600 }}>{!key ? 'This is no pattern' : !sides[0] || !sides[1] ? '' : !differ ? 'No differences' : differ === 1 ? 'One line differs' : `${differ.toLocaleString()} lines differ`}</strong>
        <span style={{ display: 'flex', gap: 2 }}><IconBtn icon="up" label="The difference before" onClick={() => step(-1)} /><IconBtn icon="down" label="The next difference" onClick={() => step(1)} /></span>
      </div>
      <div ref={box} className="diff scr m" tabIndex={0} role="group" aria-label="Differences">
        {(!sides[0] || !sides[1]) && <p className="g">Choose two outputs. Right click in a terminal and "Keep the last output" remembers one, for a look before and after a change.</p>}
        {sides[0] && sides[1] && !differ && key && <p className="g">{a.length === b.length && !a.length ? 'Both are empty.' : `All ${Math.max(a.length, b.length).toLocaleString()} lines are the same${spaces || pattern ? ', apart from what is ignored' : ''}.`}</p>}
        {parts.map((p) => {
          if (left <= 0) return null;
          if (p.fold && !open.includes(p.from)) return differ ? <button type="button" key={p.from} className="fold g" onClick={() => setOpen([...open, p.from])}>{(p.to - p.from).toLocaleString()} lines are the same</button> : null;
          const n = Math.min(p.to - p.from, left);
          left -= n;
          return <Fragment key={p.from}>{Array.from({ length: n }, (_, i) => line(p.from + i))}</Fragment>;
        })}
        {left <= 0 && <button type="button" className="fold" onClick={() => setRows(rows + 4000)}>Show more</button>}
      </div>
    </Modal>
  );
}
