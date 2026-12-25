// What a run did: by device for Ansible, by resource for Terraform.
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { api, type AutomationAttribute as Attribute, type Change, type ConnectionView, type Detail, type HostResult, type Output as Value, type Past, type Problem, type Report, type Step } from '../api';
import { copy, type Run } from '../bridge';
import { attempt, toast, useApp } from '../state';
import { Btn, Ic, Seg, Select, Text } from '../ui';
import { ago, Item, Log, spent, useEnd, useLoaded } from './parts';

type View = 'log' | 'res' | 'val';
export interface Runs { live?: Run; past: Past[]; id: string; at?: Past; watching: boolean; detail: Detail | null; text: string; error: string; view: '' | View; choose: (id: string) => void; look: (v: View) => void; again: () => void }

/** The runs of a template or workspace, and what one of them did. */
export function useRuns(c: ConnectionView, key: string): Runs {
  const live = useApp((s) => s.runs.find((r) => r.link === c.id && r.key === key));
  const [past, , reload] = useLoaded(() => (key ? api.PastRuns(c.id, key).then((l) => l ?? []) : Promise.resolve<Past[]>([])), [c.id, key]);
  const [pick, choose] = useState('');
  const [view, look] = useState<'' | View>('');
  useEffect(() => (choose(''), look('')), [key, live?.id]);
  useEnd(live, reload);
  const running = live?.state === 'running';
  const mine = live ? live.remote || live.id : '';
  const id = pick || (live && (running || !past?.some((p) => p.id === mine)) ? mine : past?.[0]?.id ?? '');
  const watching = running && id === mine;
  const at = past?.find((p) => p.id === id);
  const [detail, error, again] = useLoaded<Detail | null>(() => (id && !watching ? api.RunDetail(c.id, key, id) : Promise.resolve(null)), [c.id, key, id, watching, live?.end, at?.state]);
  return { live, past: past ?? [], id, at, watching, detail, text: detail?.output || (id === mine ? live?.add ?? '' : ''), error, view, choose, look, again: () => (reload(), again()) };
}

const words: Record<string, [string, string]> = { ok: ['OK', 'good'], changed: ['Changed', 'warn'], failed: ['Failed', 'bad'], ignored: ['Failed, ignored', 'g'], skipped: ['Skipped', 'g'], unreachable: ['Not reached', 'bad'] };
const led: Record<string, string> = { unreachable: 'failed', skipped: '', done: 'ok', unfinished: 'changed' };
const doing: Record<string, [string, string]> = { create: ['To add', 'Added'], update: ['To change', 'Changed'], delete: ['To destroy', 'Destroyed'], replace: ['To replace', 'Replaced'], read: ['To read', 'Read'], import: ['To import', 'Imported'], move: ['To move', 'Moved'], forget: ['To forget', 'Forgotten'] };
const doingOf = (c: Change) => (c.state === 'done' ? (doing[c.action]?.[1] ?? c.action) : c.state === 'planned' ? (doing[c.action]?.[0] ?? c.action) : { failed: 'Failed', unfinished: 'Not finished', 'not made': 'Not made' }[c.state] ?? c.state);
const wordOf = (h: HostResult) => (h.state === 'changed' && h.changed ? `${h.changed} changed` : words[h.state]?.[0] ?? h.state);
const sum = (l: [number, string][]) => l.filter(([n]) => n).map(([n, w]) => `${n} ${w}`).join(', ');

/** A run in a few words. */
export function summary(r?: Report | null): string {
  if (r?.hosts) {
    const n = (...l: string[]) => r.hosts!.filter((h) => l.includes(h.state)).length;
    return sum([[n('unreachable'), 'not reached'], [n('failed'), 'failed'], [n('changed'), 'changed'], [n('ok'), 'OK'], [n('skipped'), 'skipped']]);
  }
  if (!r?.changes?.length) return '';
  const n = (f: (c: Change) => boolean) => r.changes!.filter(f).length;
  if (!r.applied) return sum(Object.entries(doing).map(([k, [w]]) => [n((c) => c.action === k), w.toLowerCase()]));
  return sum([[n((c) => c.state === 'failed'), 'failed'], [n((c) => c.state === 'unfinished'), 'not finished'], [n((c) => c.state === 'not made'), 'not made'], ...Object.entries(doing).map(([k, [, w]]): [number, string] => [n((c) => c.state === 'done' && c.action === k), w.toLowerCase()])]);
}

// ---- as text, to copy and to save

const inset = (s: string, by = '    ') => s.split('\n').map((l) => by + l).join('\n');
function stepText(s: Step, by = '  '): string {
  const l = [`${by}${s.name}: ${words[s.state]?.[0] ?? s.state}`];
  if (s.hidden) l.push(`${by}  Hidden by the playbook (no_log)`);
  if (s.sent?.length) l.push(inset(s.sent.map((x) => '> ' + x).join('\n'), by + '  '));
  for (const x of [s.message, s.diff, s.output, s.errors]) if (x) l.push(inset(x, by + '  '));
  for (const x of s.items ?? []) l.push(stepText(x, by + '  '));
  return l.join('\n');
}
const hostText = (h: HostResult) => [`${h.name}: ${wordOf(h)}`, ...(h.steps ?? []).map((s) => stepText(s))].join('\n');
const problemText = (p: Problem) => [`${p.warning ? 'Warning' : 'Error'}: ${p.summary}`, p.detail, p.where, p.code].filter(Boolean).join('\n');
const valueText = (a: Attribute) => `  ${a.name}: ${a.secret ? 'sensitive' : `${a.before ?? '–'} → ${a.unknown ? 'known after the apply' : a.after ?? '–'}`}`;
const changeText = (c: Change) => [`${c.address}: ${doingOf(c)}`, ...(c.problems ?? []).map((p) => inset(problemText(p), '  ')), ...(c.attributes ?? []).map(valueText)].join('\n');
const reportText = (r: Report) => [...(r.problems ?? []).map(problemText), ...(r.hosts ?? []).map(hostText), ...(r.changes ?? []).map(changeText), ...(r.notes ?? [])].join('\n\n');

// ---- parts of the view

const Code = ({ children, label }: { children: ReactNode; label?: string }) => (
  <pre className="m scr" aria-label={label} tabIndex={0} style={{ margin: 0, padding: '8px 12px', borderRadius: 'min(var(--r),7px)', fontSize: 12.5, lineHeight: '19px', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', maxHeight: 420, overflow: 'auto', flex: 'none' }}>{children}</pre>
);
const Diff = ({ text }: { text: string }) => (
  <Code label="Difference">{text.split('\n').map((l, i) => <span key={i} className={/^(---|\+\+\+|@@)/.test(l) ? 'g' : l[0] === '+' ? 'good' : l[0] === '-' ? 'bad' : undefined}>{l + '\n'}</span>)}</Code>
);
const Problems = ({ list }: { list?: Problem[] | null }) => <>{(list ?? []).map((p, i) => (
  <Code key={i}><span className={p.warning ? 'warn' : 'bad'} style={{ fontWeight: 600 }}>{p.warning ? 'Warning' : 'Error'}: {p.summary}</span>{p.detail && `\n${p.detail}`}{p.where && <span className="g">{`\n\n${p.where}`}</span>}{p.code && `\n${p.code}`}</Code>
))}</>;

const shown = (s: Step) => s.state === 'failed' || s.state === 'unreachable' || !!s.diff;
const time = (n?: number) => (n === undefined ? '' : n < 0.05 ? '<0.1 s' : n < 60 ? `${n.toFixed(1)} s` : `${Math.floor(n / 60)} min ${Math.round(n % 60)} s`);

function Row({ s, start, about, children }: { s: Step; start: boolean; about?: string; children?: ReactNode }) {
  const [open, setOpen] = useState(start);
  const [w, color] = words[s.state] ?? [s.state, 'g'];
  return (
    <div style={{ borderBottom: '1px solid var(--line)' }}>
      <button type="button" className="step" aria-expanded={open} onClick={() => setOpen(!open)}>
        <span aria-hidden="true" className="g" style={{ display: 'flex', transform: open ? undefined : 'rotate(-90deg)' }}><Ic n="chev" s={12} /></span>
        <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{s.name || 'Without a name'}</span><span className={color}>{w}</span><span className="g num" title={about}>{time(s.seconds)}</span>
      </button>
      {open && <div style={{ padding: '2px 12px 13px 36px', display: 'flex', flexDirection: 'column', gap: 9 }}><Body s={s} />{children}</div>}
    </div>
  );
}
function Body({ s }: { s: Step }) {
  const [rest, setRest] = useState(false);
  const said = s.message || s.diff || s.sent?.length || s.output || s.errors || s.items?.length;
  return (
    <>
      {s.module && <span className="g">{s.module}</span>}
      {s.hidden && <span className="g">The playbook hides the result of this step (no_log).</span>}
      {s.message && <Code>{s.message}</Code>}
      {s.diff && <Diff text={s.diff} />}
      {!!s.sent?.length && <><span className="g">What was run</span><Code>{s.sent.join('\n')}</Code></>}
      {s.output && <><span className="g">Output</span><Code>{s.output}</Code></>}
      {s.errors && <><span className="g">Errors{s.code !== undefined && s.code !== 0 ? `, ended with code ${s.code}` : ''}</span><Code>{s.errors}</Code></>}
      {!s.errors && s.code !== undefined && s.code !== 0 && <span className="g">It ended with code {s.code}.</span>}
      {!!s.items?.length && <div style={{ border: '1px solid var(--line)', borderBottom: 0, borderRadius: 'min(var(--r),7px)', overflow: 'hidden' }}>{s.items.map((x, i) => <Row key={i} s={{ ...x, name: x.name || `Item ${i + 1}` }} start={shown(x)} />)}</div>}
      {!said && !s.hidden && !s.rest && <span className="g">{s.state === 'skipped' ? 'A condition of the playbook left it out here.' : s.state === 'ok' ? 'Nothing had to be changed.' : 'It returned nothing more.'}</span>}
      {s.rest && (rest || !said ? <><span className="g">What else it returned</span><Code>{s.rest}</Code></> : <div><Btn onClick={() => setRest(true)}>Show what else it returned</Btn></div>)}
    </>
  );
}

const Side = ({ title, wide, find, onFind, children, notes }: { title: string; wide: number; find?: string; onFind?: (v: string) => void; children: ReactNode; notes?: string[] | null }) => (
  <div className="side-list" style={{ width: wide }}>
    {onFind ? <Text label={`Find in ${title.toLowerCase()}`} placeholder={`Find in ${title.toLowerCase()}`} value={find ?? ''} onChange={onFind} style={{ marginBottom: 6 }} /> : <div className="g" style={{ padding: '4px 9px', fontSize: 12.5 }}>{title}</div>}
    {children}
    {notes?.map((n) => <p key={n} className="g" style={{ margin: 0, padding: '8px 9px 0' }}>{n}</p>)}
  </div>
);

function Hosts({ r, local, actions, at, setAt }: { r: Report; local: boolean; actions: (host: string) => ReactNode; at: string; setAt: (v: string) => void }) {
  const [find, setFind] = useState('');
  const hosts = r.hosts ?? [];
  const h = hosts.find((x) => x.name === at) ?? hosts[0];
  const list = hosts.filter((x) => x.name.toLowerCase().includes(find.toLowerCase()));
  // Whether others went on after the step at which this one stopped.
  const last = h?.steps?.at(-1);
  const stopped = !!last && ['failed', 'unreachable'].includes(h.state) && hosts.some((x) => {
    const i = x.steps?.findIndex((s) => s.name === last.name && s.play === last.play) ?? -1;
    return i >= 0 && i < x.steps!.length - 1;
  });
  let play = '';
  return (
    <div style={{ flex: 1, minHeight: 0, display: 'flex' }}>
      <Side title="Hosts" wide={270} find={find} onFind={hosts.length > 12 ? setFind : undefined} notes={r.notes}>
        {list.map((x) => <Item key={x.name} on={x === h} state={led[x.state] ?? x.state} color={words[x.state]?.[1]} name={x.name} text={wordOf(x)} onClick={() => setAt(x.name)} />)}
        {!list.length && <span className="g" style={{ padding: '4px 9px' }}>No host has this in its name.</span>}
      </Side>
      <div key={h?.name} style={{ flex: 1, minWidth: 0, overflow: 'auto' }}>
        {h?.steps?.length ? h.steps.map((s, i) => {
          const head = s.play && s.play !== play && hosts.some((x) => x.steps?.some((y) => y.play !== s.play)) ? s.play : '';
          play = s.play ?? '';
          const end = s === last && ['failed', 'unreachable'].includes(s.state);
          return <div key={i}>{head && <div className="g" style={{ padding: '9px 12px 5px', fontSize: 12.5, borderBottom: '1px solid var(--line)' }}>{head}</div>}<Row s={s} start={shown(s) || !!s.items?.some(shown)} about={local ? 'From the start of the task until this result came' : undefined}>{end && <>{stopped && <span>The steps after this one did not run on {h.name}.</span>}<div style={{ display: 'flex', gap: 7 }}>{actions(h.name)}</div></>}</Row></div>;
        }) : <p className="g" style={{ margin: 0, padding: '13px 14px' }}>No step ran here.</p>}
      </div>
    </div>
  );
}

const None = () => <span className="g">–</span>;
const cell = { padding: '6px 0', fontSize: 12.5, overflowWrap: 'anywhere', whiteSpace: 'pre-wrap', minWidth: 0 } as const;

function Changes({ r, at, setAt }: { r: Report; at: string; setAt: (v: string) => void }) {
  const [find, setFind] = useState('');
  const all = r.changes ?? [];
  const list = all.filter((x) => x.address.toLowerCase().includes(find.toLowerCase()));
  const c = all.find((x) => x.address === at) ?? (r.problems?.length ? undefined : all[0]);
  const color = (x: Change) => (x.state === 'failed' ? 'bad' : x.state === 'unfinished' ? 'warn' : undefined);
  if (!all.length) return <div style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '13px 14px', display: 'flex', flexDirection: 'column', gap: 11 }}><Problems list={r.problems} />{r.notes?.map((n) => <span key={n} className="g">{n}</span>)}</div>;
  return (
    <div style={{ flex: 1, minHeight: 0, display: 'flex' }}>
      <Side title="Resources" wide={340} find={find} onFind={all.length > 12 ? setFind : undefined} notes={r.notes}>
        {!!r.problems?.length && <Item on={!c} state={r.problems.some((p) => !p.warning) ? 'failed' : 'changed'} name={r.problems.some((p) => !p.warning) ? 'Errors of the run' : 'Warnings of the run'} text={String(r.problems.length)} onClick={() => setAt('')} />}
        {list.map((x) => <Item key={x.address} on={x === c} state={x.state === 'planned' ? '' : led[x.state] ?? x.state} color={color(x)} name={x.address} text={doingOf(x)} onClick={() => setAt(x.address)} />)}
        {!list.length && <span className="g" style={{ padding: '4px 9px' }}>No resource has this in its name.</span>}
      </Side>
      <div style={{ flex: 1, minWidth: 0, overflow: 'auto', padding: '13px 14px', display: 'flex', flexDirection: 'column', gap: 11 }}>
        {!c ? <Problems list={r.problems} /> : <>
          <div style={{ display: 'flex', alignItems: 'baseline', gap: 12, flexWrap: 'wrap' }}><strong className="m" style={{ fontSize: 13, fontWeight: 700, overflowWrap: 'anywhere' }}>{c.address}</strong><span style={{ flex: 1 }} /><span className={color(c) ?? 'g'}>{[c.state === 'failed' || c.state === 'not made' ? `${doing[c.action]?.[0] ?? c.action}, ${c.state === 'failed' ? 'failed' : 'not made'}` : doingOf(c), c.seconds !== undefined && `after ${Math.round(c.seconds)} s`, c.id].filter(Boolean).join(', ')}</span></div>
          <Problems list={c.problems} />
          {c.state === 'not made' && <span className="g">It was not started, usually because something it needs has failed.</span>}
          {c.attributes?.length ? <div className="list table" style={{ '--cols': 'minmax(120px,230px) minmax(0,1fr) minmax(0,1fr)', margin: 0, flex: 'none' } as React.CSSProperties}>
            <div className="heads"><span>Attribute</span><span>Before</span><span>After</span></div>
            {c.attributes.map((a) => <div key={a.name}><span className="m" style={cell}>{a.name}</span>{a.secret ? <><span className="g">sensitive</span><span className="g">sensitive</span></> : <><span className="m" style={cell}>{a.before ?? <None />}</span><span className="m" style={cell}>{a.unknown ? <span className="g">known after the apply</span> : a.after ?? <None />}</span></>}</div>)}
          </div> : !c.problems?.length && <span className="g">The plan names no values for it here.</span>}
        </>}
      </div>
    </div>
  );
}

const Values = ({ list, open }: { list: Value[]; open: (v: Value) => ReactNode }) => (
  <div style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '13px 14px' }}>
    <div className="list table" style={{ '--cols': 'minmax(120px,230px) minmax(0,1fr) 190px', margin: 0 } as React.CSSProperties}>
      <div className="heads"><span>Name</span><span>Value</span><span /></div>
      {list.map((o) => <div key={o.name}><span className="m" style={cell}>{o.name}</span>{o.secret ? <span className="g">sensitive</span> : <span className="m" style={cell}>{o.value}</span>}<span className="acts">{open(o)}{!o.secret && <Btn onClick={() => void copy(o.value).then(() => toast('Copied'))}>Copy</Btn>}</span></div>)}
    </div>
  </div>
);

const label = (p: Past, server: boolean) => [ago(p.at) || 'Not started', p.kind, p.text, p.by && `by ${p.by}`, server && (/^\d+$/.test(p.id) ? `job ${p.id}` : p.id)].filter(Boolean).join(', ').replace(/^./, (c) => c.toUpperCase());

/** The lower half: a run that goes on or has ended. */
export function RunView({ runs: x, name, server, empty, actions, values, open }: { runs: Runs; name: string; server: boolean; empty: string; actions?: (host: string) => ReactNode; values?: Value[]; open?: (v: Value) => ReactNode }) {
  const r = x.detail?.report;
  const [at, setAt] = useState('');
  useEffect(() => setAt(''), [x.id, name]);
  const has = !!(r?.hosts?.length || r?.changes?.length || r?.problems?.length);
  const pages: [View, string][] = [...(has || x.watching ? [['res', r?.changes || values ? 'Changes' : 'Results'] as [View, string]] : []), ...(values?.length ? [['val', 'Values'] as [View, string]] : []), ['log', 'Log']];
  const view = x.view && pages.some(([v]) => v === x.view) ? x.view : x.watching || !has ? 'log' : 'res';
  const run = x.id && x.live && x.id === (x.live.remote || x.live.id) ? x.live : undefined;
  const options = useMemo(() => {
    const l = x.past.map((p): [string, string] => [p.id, label(p, server)]);
    return x.id && !x.past.some((p) => p.id === x.id) ? [[x.id, run?.state === 'running' ? 'Now' : 'Just now'] as [string, string], ...l] : l;
  }, [x.past, x.id, run?.state, server]);
  const seconds = run ? (new Date(run.end ?? Date.now()).getTime() - new Date(run.start).getTime()) / 1000 : x.at?.seconds;
  const note = x.watching ? [run?.note, spent(seconds!)] : [summary(r) || (run ? run.note : x.at?.text), seconds && spent(seconds)];
  const bad = !x.watching && (x.at?.state ?? run?.state) === 'failed';
  const text = () => {
    if (view === 'val') return values!.filter((v) => !v.secret).map((v) => `${v.name} = ${v.value}`).join('\n');
    if (view === 'log' || !r) return x.text;
    if (r.hosts) return hostText(r.hosts.find((h) => h.name === at) ?? r.hosts[0]);
    const c = r.changes?.find((y) => y.address === at) ?? (r.problems?.length ? undefined : r.changes?.[0]);
    return c ? changeText(c) : (r.problems ?? []).map(problemText).join('\n\n');
  };
  const save = async () => {
    const to = await attempt(api.PickSave('Save the run', `${name.replace(/[^\w.-]+/g, '-')}-${x.id}.txt`));
    if (to && (await attempt(api.SaveText(to, `${[name, x.at && label(x.at, server)].filter(Boolean).join(', ')}\n\n${r && has ? reportText(r) + '\n\n' : ''}${x.text}\n`).then(() => true)))) toast(`Saved in ${to}`);
  };
  const waiting = !x.watching && !!x.id && !x.detail && !x.error;
  return (
    <section className="tile" aria-label={`Runs of ${name}`} style={{ flex: 1 }}>
      <div className="hd runbar">
        <strong title={name} style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', maxWidth: 220 }}>{name}</strong>
        {options.length > 0 && <Select label="Run" value={x.id} options={options} onChange={x.choose} style={{ flex: '0 1 320px', minWidth: 160, height: 28 }} />}
        <span className={bad ? 'bad' : 'g'} role="status" title={note.filter(Boolean).join(', ')} style={{ flex: '1 1 130px', minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }}>{note.filter(Boolean).join(', ')}</span>
        {x.watching && <Btn onClick={() => void attempt(api.StopJob(run!.id))}>Stop</Btn>}
        {!x.watching && (x.error || x.at?.state === 'running') && <Btn onClick={x.again}>Load again</Btn>}
        {pages.length > 1 && <Seg label="View" value={view} options={pages} onChange={x.look} />}
        {(x.text || view === 'val') && <Btn onClick={() => void copy(text()).then(() => toast('Copied'))}>Copy</Btn>}
        {x.text && !x.watching && <Btn onClick={() => void save()}>Save as…</Btn>}
      </div>
      {x.error && view !== 'val' ? <div className="scr warn" role="status" style={{ flex: 1, padding: '10px 13px', overflowWrap: 'anywhere' }}>{x.error}</div>
        : view === 'val' ? <Values list={values!} open={open ?? (() => null)} />
        : view === 'res' ? (has ? (r!.hosts ? <Hosts r={r!} local={!server} actions={actions ?? (() => null)} at={at} setAt={setAt} /> : <Changes key={x.id} r={r!} at={at} setAt={setAt} />) : <div className="g" style={{ flex: 1, padding: '10px 13px' }}>This is here when the run has ended.</div>)
        : <Log text={x.text} running={x.watching} empty={waiting ? 'Loading…' : x.watching ? 'Waiting for output…' : x.id ? 'It printed nothing.' : empty} />}
    </section>
  );
}
