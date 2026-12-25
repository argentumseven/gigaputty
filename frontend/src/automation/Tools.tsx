// Running playbooks and plans.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { api, type ConnectionView, type Known, type Output, type Plan, type Session, type TabInfo, type Template, type TemplateDetail, type Workspace } from '../api';
import { openURL } from '../bridge';
import { attempt, blank, focusTab, openSession, set, useApp } from '../state';
import { Btn, Field, Ic, Led, Off, Select, Switch, Text } from '../ui';
import { kinds } from './Connection';
import { ago, Head, Item, Prod, useEnd, useLoaded } from './parts';
import { RunView, summary, useRuns } from './Results';

const Split = ({ list, children }: { list: ReactNode; children: ReactNode }) => (
  <div style={{ display: 'flex', minHeight: 170, maxHeight: '46vh' }}>
    <div style={{ flex: 1, minWidth: 0, padding: 8, borderRight: '1px solid var(--line)', overflow: 'auto' }}>{list}</div>
    <div style={{ flex: 1.15, minWidth: 0, padding: '13px 14px', display: 'flex', flexDirection: 'column', gap: 12, overflow: 'auto' }}>{children}</div>
  </div>
);
const Empty = ({ error, busy, none, retry }: { error: string; busy: boolean; none: string; retry: () => void }) => (
  <div style={{ padding: 8, display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'flex-start' }}><span className={error ? 'warn' : 'g'} role="status" style={{ overflowWrap: 'anywhere' }}>{error || (busy ? 'Loading…' : none)}</span>{!busy && <Btn onClick={retry}>Try again</Btn>}</div>
);
// ---- Ansible

const same = (a?: string, b?: string) => !!a && !!b && a.toLowerCase() === b.toLowerCase();
const fits = (s: Session, h: Known) => same(s.name, h.name) || same(s.host, h.name) || same(s.host, h.addr);
type Tabs = Record<string, TabInfo>;
/** The session of a host, one that is open if there is one. */
const matching = (tabs: Tabs, saved: Session[] | null | undefined, h: Known) => Object.values(tabs).find((t) => t.state === 'open' && fits(t.session, h))?.session ?? saved?.find((x) => fits(x, h));
/** Shows the open tab of a session, or connects. */
function openOr(tabs: Tabs, x: Session) {
  const t = Object.values(tabs).find((t) => t.state === 'open' && (x.id ? t.session.id === x.id : t.session === x));
  if (t) focusTab(t.id);
  else void openSession(x.id || x);
}

export function Playbooks({ c, tabs }: { c: ConnectionView; tabs: ReactNode }) {
  const s = useApp((x) => x);
  const [list, error, reload] = useLoaded(() => api.Templates(c.id).then((l) => l ?? []), [c.id, c.url, c.dir, c.on]);
  const [id, setId] = useState('');
  const running = s.runs.some((r) => r.link === c.id && r.key === id && r.state === 'running');
  const [only, setOnly] = useState<{ host: string } | null>(null);
  useEffect(() => {
    if (list?.length && !list.some((t) => t.id === id)) setId(list[0].id);
  }, [list]);
  const runs = useRuns(c, id);
  useEnd(runs.live, reload);
  const t = list?.find((x) => x.id === id);
  const detail = useLoaded<TemplateDetail | null>(() => (t ? api.Template(c.id, t.id) : Promise.resolve(null)), [c.id, t?.id]);
  const d = detail[0];
  const actions = (host: string) => {
    const x = matching(s.tabs, s.cfg.sessions, d?.hosts?.find((h) => h.name === host) ?? { name: host });
    return <>{x && <Btn onClick={() => (set({ dialog: null }), openOr(s.tabs, x))}>Open session</Btn>}{d?.limit && d.hosts?.some((h) => h.name === host) && <Btn why={running && 'It is running.'} onClick={() => setOnly({ host })}>Run again on {host}…</Btn>}</>;
  };
  return (
    <>
      <section className="tile" style={{ flex: 'none' }}>
        <Head title={c.name} sub={kinds.ansible.sub}>{tabs}{(t?.url || c.url) && <Btn onClick={() => openURL(t?.url || c.url!)}>Open in browser</Btn>}</Head>
        <Split list={list?.length ? list.map((x) => <Item key={x.id} on={x.id === id} state={s.runs.find((r) => r.link === c.id && r.key === x.id && r.state === 'running') ? 'running' : x.state} name={x.name} text={[x.text, ago(x.at)].filter(Boolean).join(', ')} onClick={() => setId(x.id)} />) : <Empty error={error} busy={!list && !error} none={c.url ? 'There are no job templates that you may use.' : 'There are no playbooks in this folder.'} retry={reload} />}>
          {t && <Launch key={t.id} c={c} t={t} busy={running} detail={detail} only={only} />}
        </Split>
      </section>
      <RunView key={id} runs={runs} name={t?.name ?? 'Runs'} server={!!c.url} empty="What a run does and prints appears here." actions={actions} />
    </>
  );
}

function Launch({ c, t, busy, detail: [d, error, reload], only }: { c: ConnectionView; t: Template; busy: boolean; detail: [TemplateDetail | null, string, () => void]; /** A host to choose alone, for another try. */ only: { host: string } | null }) {
  const s = useApp((x) => x);
  const first = useRef(only);
  const row = useRef<HTMLDivElement>(null);
  const [on, setOn] = useState<string[]>([]);
  const [all, setAll] = useState(false);
  const [dry, setDry] = useState(true);
  const [diff, setDiff] = useState(true);
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [starting, setStarting] = useState(false);
  const open = Object.values(s.tabs).filter((x) => x.state === 'open' && !['local', 'serial'].includes(x.session.protocol)).map((x) => x.session);
  // Without the list of hosts, the names of the sessions have to do.
  const hosts = d?.hosts?.length ? d.hosts : open.map((x): Known => ({ name: x.name, addr: x.host }));
  useEffect(() => {
    if (!d) return;
    setOn([...new Set(open.flatMap((x) => hosts.filter((h) => fits(x, h)).slice(0, 1).map((h) => h.name)))]);
    setAnswers(Object.fromEntries((d.questions ?? []).map((q) => [q.variable, q.default || (q.kind === 'choice' && q.required ? q.choices?.[0] ?? '' : '')])));
  }, [d]);
  useEffect(() => {
    if (!only || only === first.current) return;
    setAll(false);
    setOn([only.host]);
    // The button can be used once the host is chosen.
    const t = setTimeout(() => (row.current?.scrollIntoView({ block: 'nearest' }), row.current?.querySelector('button')?.focus()));
    return () => clearTimeout(t);
  }, [only]);
  if (!d) return <><strong style={{ fontWeight: 600, fontSize: 15 }}>{t.name}</strong><Empty error={error} busy={!error} none="" retry={reload} /></>;

  const sessionOf = (name: string) => {
    const h = hosts.find((x) => x.name === name) ?? { name };
    return open.find((x) => fits(x, h)) ?? s.cfg.sessions?.find((x) => fits(x, h));
  };
  const everywhere = all || !d.limit;
  const targets = everywhere ? hosts.map((h) => h.name) : on;
  const production = targets.filter((n) => sessionOf(n)?.production);
  const check = d.checks || (dry && d.dryRun);
  const missing = open.filter((x) => !hosts.some((h) => fits(x, h)));
  const start = async () => {
    setStarting(true);
    await attempt(api.RunTemplate(c.id, t.name, { template: t.id, hosts: everywhere ? [] : on, all: everywhere, dryRun: check && !d.checks ? true : check, diff: diff && d.diff, answers }));
    setStarting(false);
  };
  const go = () => {
    if (check || (!production.length && !everywhere)) return void start();
    set({ popup: { kind: 'confirm', title: `Run ${t.name}?`, text: `${everywhere ? `It changes ${d.limit ? 'all hosts of the inventory' : d.always || 'every host of the template'}` : `It changes ${on.join(', ')}`}.${production.length ? `\nProduction: ${production.slice(0, 12).join(', ')}${production.length > 12 ? ' …' : ''}` : ''}`, ok: 'Run', danger: production.length > 0, run: () => void start() } });
  };
  const lacking = (d.questions ?? []).find((q) => q.required && !answers[q.variable]);
  const n = everywhere ? 'all hosts' : String(on.length);
  return (
    <>
      <div><strong style={{ fontWeight: 600, fontSize: 15 }}>{d.name}</strong>{(d.about || d.playbook !== d.name) && <div className="g">{[d.about, d.playbook !== d.name && d.playbook].filter(Boolean).join(', ')}</div>}</div>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <span className="g">Run on</span>
        {d.limit ? <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {all ? <Chip onRemove={() => setAll(false)}>All hosts of the inventory{hosts.length ? `, ${hosts.length}` : ''}</Chip> : on.map((h) => {
            const x = sessionOf(h);
            return <Chip key={h} led={!!x && open.includes(x)} onRemove={() => setOn(on.filter((y) => y !== h))}>{h}{x?.production && <Prod />}</Chip>;
          })}
          {!all && <Select label="Add a session" value="" options={[['', '+ Session'], ...hosts.filter((h) => !on.includes(h.name)).map((h): [string, string] => [h.name, h.name]), ['*', 'All hosts of the inventory']]} onChange={(v) => (v === '*' ? setAll(true) : setOn([...on, v]))} style={{ width: 128, height: 27 }} />}
        </div> : <span>{d.always || 'Every host of the template'}. <span className="g">The template does not let you choose. That takes “Prompt on launch” at its limit in the controller.</span></span>}
        {d.limit && !all && missing.length > 0 && (d.hosts?.length ?? 0) > 0 && <span className="g">Not in the inventory: {missing.slice(0, 4).map((x) => x.name || x.host).join(', ')}{missing.length > 4 ? ' …' : ''}</span>}
      </div>
      {(d.questions ?? []).map((q) => (
        <Field key={q.variable} label={q.label + (q.required ? '' : ', optional')}>
          {q.kind === 'choice' ? <Select value={answers[q.variable] ?? ''} options={[...(q.required ? [] : [['', 'None'] as [string, string]]), ...(q.choices ?? []).map((v): [string, string] => [v, v])]} onChange={(v) => setAnswers({ ...answers, [q.variable]: v })} />
            : q.kind === 'choices' ? <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>{q.choices?.map((v) => {
              const l = (answers[q.variable] ?? '').split('\n').filter(Boolean);
              return <Btn key={v} pri={l.includes(v)} onClick={() => setAnswers({ ...answers, [q.variable]: (l.includes(v) ? l.filter((y) => y !== v) : [...l, v]).join('\n') })}>{v}</Btn>;
            })}</span>
            : q.kind === 'area' ? <textarea className="f m" value={answers[q.variable] ?? ''} onChange={(e) => setAnswers({ ...answers, [q.variable]: e.target.value })} style={{ height: 66, padding: '7px 10px', resize: 'vertical' }} />
            : <Text mono type={q.kind === 'password' ? 'password' : 'text'} value={answers[q.variable] ?? ''} onChange={(v) => setAnswers({ ...answers, [q.variable]: v })} />}
          {q.about && <span className="g" style={{ fontSize: 12.5 }}>{q.about}</span>}
        </Field>
      ))}
      <div style={{ display: 'flex', gap: 20, flexWrap: 'wrap' }}>
        {d.checks ? <span>Always a dry run, changes nothing</span> : d.dryRun ? <Switch on={dry} onChange={setDry}>Dry run, change nothing</Switch> : <span className="warn">This template cannot make a dry run</span>}
        {d.diff && <Switch on={diff} onChange={setDiff}>Show differences</Switch>}
      </div>
      <div ref={row} style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
        <Btn pri disabled={busy || starting || !!lacking || (!everywhere && !on.length)} onClick={go}>{check ? 'Dry run' : 'Run'} on {n}</Btn>
        <span className="g">{busy ? 'It is running.' : lacking ? `${lacking.label} is needed.` : !everywhere && !on.length ? 'Open a session, or choose one above.' : check ? 'Nothing is changed on the devices.' : production.length ? `${production.length} ${production.length === 1 ? 'is' : 'are'} production, so you confirm first.` : everywhere ? 'You confirm first.' : ''}</span>
      </div>
    </>
  );
}
const Chip = ({ children, led, onRemove }: { children: ReactNode; led?: boolean; onRemove: () => void }) => (
  <span className="btn" style={{ height: 27, paddingRight: 4 }}>{led !== undefined && (led ? <Led c="up" s={7} /> : <Off />)}{children}<button type="button" className="g" aria-label="Leave it out" title="Leave it out" onClick={onRemove} style={{ display: 'flex', padding: 4 }}><Ic n="x" s={11} /></button></span>
);

// ---- Terraform

export function Plans({ c, tabs }: { c: ConnectionView; tabs: ReactNode }) {
  const s = useApp((x) => x);
  const [list, error, reload] = useLoaded(() => api.Workspaces(c.id).then((l) => l ?? []), [c.id, c.url, c.org, c.dir, c.on]);
  const [id, setId] = useState('');
  const w = list?.find((x) => x.id === id);
  const [p, wrong, again] = useLoaded<Plan | null>(() => (id ? api.Plan(c.id, id) : Promise.resolve(null)), [c.id, id]);
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (list?.length && !list.some((t) => t.id === id)) setId(list[0].id);
  }, [list]);
  useEffect(() => setTyped(''), [id, p?.run]);
  const runs = useRuns(c, id);
  const run = runs.live;
  const running = run?.state === 'running';
  useEnd(run, () => (reload(), again()));
  const act = async (f: Promise<unknown>) => {
    setBusy(true);
    await attempt(f);
    setBusy(false);
  };
  const strict = !!p && (p.destroy > 0 || !p.known);
  const ready = !!p?.apply && (!strict || typed.trim() === w?.name);
  // What the latest run left undone.
  const last = runs.id === (run ? run.remote || run.id : runs.past[0]?.id) ? runs.detail?.report : null;
  const left = last?.applied && last.changes?.some((x) => ['failed', 'unfinished', 'not made'].includes(x.state));
  const open = (o: Output) => {
    const list = (o.hosts ?? []).map((h) => matching(s.tabs, s.cfg.sessions, h) ?? { ...blank(), name: h.name, host: h.addr || h.name });
    const go = () => (set({ dialog: null }), list.forEach((x) => openOr(s.tabs, x)));
    return list.length > 0 && <Btn onClick={() => (list.length < 6 ? go() : set({ popup: { kind: 'confirm', title: `Open ${list.length} sessions?`, text: list.slice(0, 12).map((x) => x.name || x.host).join(', ') + (list.length > 12 ? ' …' : ''), ok: 'Open', run: go } }))}>{list.length === 1 ? 'Open session' : `Open ${list.length} sessions`}</Btn>;
  };
  const apply = (x: Workspace, y: Plan) => {
    const start = () => void act(api.ApplyPlan(c.id, x.id, x.name, y.run, typed));
    if (strict) return start(); // the name was typed
    set({ popup: { kind: 'confirm', title: `Apply the plan to ${x.name}?`, text: `${y.add} to add, ${y.change} to change, nothing to destroy.`, ok: 'Apply plan', run: start } });
  };
  return (
    <>
      <section className="tile" style={{ flex: 'none' }}>
        <Head title={c.name} sub={kinds.terraform.sub}>{tabs}{(w?.url || c.url) && <Btn onClick={() => openURL(w?.url || c.url!)}>Open in browser</Btn>}<Btn disabled={!w || running || busy} onClick={() => w && void act(api.StartPlan(c.id, w.id, w.name))}>Start a plan</Btn></Head>
        <Split list={list?.length ? list.map((x) => <Item key={x.id} on={x.id === id} state={s.runs.find((r) => r.link === c.id && r.key === x.id && r.state === 'running') ? 'running' : x.state} name={x.name} text={[x.text, x.state !== 'waiting' && ago(x.at)].filter(Boolean).join(', ')} onClick={() => setId(x.id)} />) : <Empty error={error} busy={!list && !error} none={c.url ? 'This organization has no workspaces that you may see.' : 'There is no configuration in this folder.'} retry={reload} />}>
          {w && (running ? <span className="g">{run!.name} is running.</span> : wrong ? <Empty error={wrong} busy={false} none="" retry={again} /> : !p ? <span className="g">Loading…</span> : <>
            {!left && p.known && p.add + p.change + p.destroy + p.import > 0 ? <div style={{ display: 'flex', gap: 18, fontSize: 15, fontWeight: 600, flexWrap: 'wrap' }}>
              {p.import > 0 && <span className="info">{p.import} to import</span>}<span className={p.add ? 'good' : 'g'}>{p.add} to add</span><span className={p.change ? 'warn' : 'g'}>{p.change} to change</span><span className={p.destroy ? 'bad' : 'g'}>{p.destroy} to destroy</span>
            </div> : <strong style={{ fontWeight: 600, fontSize: 15 }}>{left ? `${last!.changes!.filter((x) => x.state === 'done').length} of ${last!.changes!.length} changes were made` : p.text || 'No plan yet'}</strong>}
            {p.apply ? <>
              {strict && <Field label={p.destroy ? 'Type the workspace name to apply. This plan destroys something.' : 'Type the workspace name to apply. The server does not say what the plan changes.'}><Text mono value={typed} placeholder={w.name} onChange={setTyped} /></Field>}
              <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}><Btn pri disabled={!ready || busy} onClick={() => apply(w, p)}>Apply plan</Btn>{p.discard && <Btn disabled={busy} onClick={() => void act(api.DiscardPlan(c.id, w.id, w.name, p.run)).then(() => (reload(), again()))}>Discard</Btn>}<span className="g">{strict && ready ? 'Ready to apply' : ''}</span></div>
            </> : left ? <span className="g">{summary(last)}. Start a plan to see what is left to do.</span> : p.known && p.text && p.add + p.change + p.destroy > 0 ? <span className="g">{p.text}</span> : !p.run && !p.output && <span className="g">Start a plan to see what would change. It is not applied by itself.</span>}
          </>)}
        </Split>
      </section>
      <RunView key={id} runs={runs} name={w?.name ?? 'Runs'} server={!!c.url} empty="What a plan changes appears here." values={p?.outputs ?? []} open={open} />
    </>
  );
}
