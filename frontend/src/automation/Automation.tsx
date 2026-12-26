// Connections to other tools: what they can do here, and what programs on this computer may do with us.
import { useEffect, useRef, useState } from 'react';
import { api, type Activity, type APIChange, type APIView, type Connection, type ConnectionView } from '../api';
import { copy, on } from '../bridge';
import { isOff, attempt, modeOf, saveSettings, set, toast, useApp } from '../state';
import { Btn, Field, Ic, Led, Modal, Moon, Off, Seg, Sun, Switch, Text, useFocus } from '../ui';
import { blankConnection, ConnectionPage, kinds } from './Connection';
import { ago, grid, Head } from './parts';
import { Requests } from './Requests';
import { Plans, Playbooks } from './Tools';

type Page = 'work' | 'folders' | 'settings';

export function Automation({ first }: { first?: string }) {
  const s = useApp((x) => x);
  const v = s.automation;
  const list = v?.connections ?? [];
  const [at, setAt] = useState(first ?? list[0]?.id ?? '');
  const [fresh, setFresh] = useState<Connection | null>(null);
  const [page, setPage] = useState<Page>('settings');
  const [adding, setAdding] = useState(false);
  const unsaved = useRef(false);
  const root = useFocus();
  const mode = modeOf(s);
  const guard = (run: () => void) => (unsaved.current ? set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: 'There are changes that are not saved.', ok: 'Discard', danger: true, run: () => ((unsaved.current = false), run()) } }) : run());
  const go = (id: string, p: Page = 'settings') => guard(() => (setAt(id), setPage(p), setFresh(null)));
  const close = () => guard(() => set({ dialog: null }));
  const dirty = (d: boolean) => void (unsaved.current = d);
  const c = list.find((x) => x.id === at);
  const works = c && (c.kind === 'ansible' || c.kind === 'terraform');
  const saved = (id: string) => (setFresh(null), setAt(id || list.find((x) => x.id !== at)?.id || ''), setPage((p) => (id && !fresh ? p : 'settings')));
  const tabs = works && <Seg label="Page" value={page} onChange={(p) => guard(() => setPage(p))} options={[['work', c.kind === 'ansible' ? 'Jobs' : 'Plans'], ['folders', 'Sessions'], ['settings', 'Settings']]} />;
  const detail = (x: (typeof list)[number]) => {
    if (x.health.state === 'failed') return x.health.text;
    const where = x.url ? x.url.replace(/^https?:\/\//, '').replace(/\/$/, '') : x.kind === 'aws' && x.username ? `Key ${x.username}` : x.on === 'wsl' ? 'Linux on this computer' : x.on ? `On ${s.cfg.sessions?.find((y) => y.id === x.on)?.name ?? 'a session that is gone'}` : 'On this computer';
    return x.found ? `${where}, ${x.found} sessions` : where;
  };
  const Nav = ({ id, name, text, led }: { id: string; name: string; text: string; led?: string }) => (
    <button type="button" className={'nav' + (at === id && !fresh ? ' y' : '')} title={text} onClick={() => go(id)} style={{ height: 50, flex: 'none' }}>
      {led ? <Led c={led} /> : <Off />}
      <span style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', lineHeight: 1.35 }}><strong style={{ fontWeight: 600 }}>{name}</strong><span className="g" style={{ whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{text}</span></span>
    </button>
  );
  return (
    <div ref={root} tabIndex={-1} role="dialog" aria-label="Automation" className="overlay" onKeyDown={(e) => e.key === 'Escape' && !s.popup && !s.asks.length && !adding && (e.stopPropagation(), close())}>
      <header className="bar top">
        <h1>Automation</h1>
        <span className="g hide" style={{ flex: 1 }}>Connections to other tools</span>
        <Btn pri={at === 'log'} onClick={() => go('log')}>Activity log</Btn>
        <Seg label="Appearance" value={mode} onChange={(m) => saveSettings({ appearance: m })} options={[['light', <><Sun />Light</>], ['dark', <><Moon />Dark</>]]} />
        <Btn onClick={close}>Close</Btn>
      </header>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        <nav className="tile" aria-label="Connections" style={{ width: 270, flex: 'none', padding: 8, gap: 2, overflow: 'auto' }}>
          {list.map((x) => <Nav key={x.id} id={x.id} name={x.name} text={detail(x)} led={x.health.state === 'ok' ? 'good' : x.health.state === 'failed' ? 'warn' : undefined} />)}
          <Nav id="requests" name="Web requests" text={v?.requests?.length ? `${v.requests.length} behind buttons` : 'Any HTTP API'} led={v?.requests?.length ? 'good' : undefined} />
          <Nav id="api" name="This app" text={v?.api.on ? v.api.problem || `Local API, ${v.api.address.replace('http://', '')}` : 'Local API, off'} led={v?.api.on ? (v.api.problem ? 'warn' : 'good') : undefined} />
          <div style={{ padding: '8px 4px' }}><Btn icon="plus" onClick={() => guard(() => setAdding(true))}>Connection</Btn></div>
          <span style={{ flex: 1 }} />
          {v && (v.schedules || list.some((x) => (x.refreshMin ?? 0) > 0 && x.fills?.length)) &&
            <Switch on={v.schedules} onChange={(on) => void attempt(api.SetInventorySchedules(on))}>Run scheduled refreshes until exit</Switch>}
          <span className="g" style={{ padding: 8 }}>Without a server, the same screens use the command-line tools installed on this computer or on a session you choose.</span>
        </nav>
        <main style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          {fresh ? <ConnectionPage key={fresh.kind} c={fresh} show={fresh.kind === 'ansible' || fresh.kind === 'terraform' ? 'settings' : 'all'} dirty={dirty} onSaved={saved} />
            : at === 'requests' ? <Requests dirty={dirty} />
            : at === 'api' ? v && <LocalAPI v={v.api} />
            : at === 'log' ? <Log />
            : c && works && page === 'work' ? (c.kind === 'ansible' ? <Playbooks key={c.id} c={c} tabs={tabs} /> : <Plans key={c.id} c={c} tabs={tabs} />)
            : c ? <ConnectionPage key={c.id + page} c={strip(c)} view={c} show={works ? (page as 'folders') : 'all'} tabs={tabs} dirty={dirty} onSaved={saved} />
            : <Welcome add={(k) => setFresh(blankConnection(k, !!v?.wsl))} />}
        </main>
      </div>
      {adding && <Modal title="Add a connection" width={560} onClose={() => setAdding(false)} foot={<Btn onClick={() => setAdding(false)}>Cancel</Btn>}><Kinds add={(k) => (setAdding(false), setFresh(blankConnection(k, !!v?.wsl)))} /></Modal>}
    </div>
  );
}
const strip = ({ secret: _, health: __, found: ___, looked: ____, counts: _____, ...c }: ConnectionView): Connection => c;

const Kinds = ({ add }: { add: (kind: string) => void }) => (
  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(230px,1fr))', gap: 9 }}>
    {Object.entries(kinds).map(([k, x]) => <button type="button" key={k} className="btn" onClick={() => add(k)} style={{ height: 'auto', flexDirection: 'column', alignItems: 'flex-start', gap: 3, padding: '11px 13px', whiteSpace: 'normal' }}><strong style={{ fontWeight: 600, fontSize: 15 }}>{x.name}</strong><span className="g">{x.about}</span></button>)}
  </div>
);
const Welcome = ({ add }: { add: (kind: string) => void }) => (
  <section className="tile" style={{ flex: 'none' }}><Head title="Connect a tool" sub="Tokens go into the vault" /><div style={{ padding: 14 }}><Kinds add={add} /></div></section>
);

const abilities: ['open' | 'read' | 'send' | 'files', string][] = [['open', 'Open sessions and folders'], ['read', 'Read terminal output'], ['send', 'Send text to a session'], ['files', 'Start file transfers']];

function LocalAPI({ v }: { v: APIView }) {
  const [token, setToken] = useState('');
  const [port, setPort] = useState(String(v.port ?? ''));
  const off = useApp((s) => isOff('localAPI', s));
  const save = (p: APIChange) => attempt(api.SetLocalAPI(p));
  const fresh = async () => {
    const t = await attempt(api.NewAPIToken());
    if (t) setToken(t);
    return t;
  };
  const turn = async (on: boolean) => {
    if (on && !v.token && !(await fresh())) return;
    await save({ on });
  };
  const at = v.address || `http://127.0.0.1:${v.port}/v1`;
  return (
    <section className="tile" style={{ flex: 'none', maxHeight: '100%' }}>
      <Head title="Local API" sub="Lets playbooks and scripts on this computer drive the app">{off ? <span className="g">Turned off by the administrator of this computer</span> : <Switch on={v.on} label="Local API" onChange={(on) => void turn(on)} />}</Head>
      <div style={{ padding: '13px 14px', display: 'flex', flexDirection: 'column', gap: 12, overflow: 'auto' }}>
        <span>Off by default. When on, it listens on this computer only and needs a token. Web pages cannot use it.</span>
        {v.problem && <span className="warn">It does not listen: {v.problem}.</span>}
        {abilities.map(([k, name]) => <Switch key={k} on={v[k]} onChange={(x) => void save({ [k]: x })}>{name}</Switch>)}
        <span className="g">Production sessions always ask you first, whatever the token allows.</span>
        <div style={{ display: 'flex', gap: 12, alignItems: 'flex-end', flexWrap: 'wrap' }}>
          <Field label="Port" style={{ flex: '0 0 90px' }}><Text mono value={port} onChange={(p) => setPort(p.replace(/\D/g, ''))} /></Field>
          <Btn style={{ height: 31 }} disabled={+port === v.port} onClick={() => void save({ port: +port })}>Change the port</Btn>
          <Btn style={{ height: 31 }} onClick={() => (v.token ? set({ popup: { kind: 'confirm', title: 'Make a new token?', text: 'The one in use stops working right away.', ok: 'New token', run: () => void fresh() } }) : void fresh())}>{v.token ? 'New token' : 'Make a token'}</Btn>
        </div>
        {token && <Field label="Token. It is shown only this once"><span style={{ display: 'flex', gap: 8 }}><input className="f m" readOnly aria-label="Token" value={token} onFocus={(e) => e.target.select()} /><Btn pri style={{ height: 31 }} onClick={() => void copy(token).then(() => toast('Copied'))}>Copy</Btn></span></Field>}
        <Example at={at} />
      </div>
    </section>
  );
}

const calls: [string, string][] = [
  ['GET /sessions', 'Saved sessions'], ['GET /tabs', 'What is open'], ['POST /tabs', '{"session": "Campus/core-sw-01"} or {"address": "ssh://ops@10.0.0.1"}'], ['DELETE /tabs/ID', 'Closes a tab'],
  ['GET /tabs/ID/output', 'The last 200 lines. ?lines=50, or ?since= with the "next" of the last answer'], ['POST /tabs/ID/send', '{"text": "show clock"}'], ['POST /tabs/ID/run', '{"command": "show version", "timeout": 30} gives the output'],
  ['POST /tabs/ID/upload', '{"files": ["/tmp/a.cfg"], "folder": "/home/ops"}'], ['POST /tabs/ID/download', '{"files": ["/var/log/syslog"], "folder": "/tmp"}'],
];
function Example({ at }: { at: string }) {
  const [open, setOpen] = useState(false);
  const line = `curl -H "Authorization: Bearer $TOKEN" ${at}/tabs/ID/run -d '{"command": "show version"}'`;
  return (
    <div>
      <button type="button" className="g" aria-expanded={open} onClick={() => setOpen(!open)} style={{ display: 'flex', gap: 7, alignItems: 'center' }}><Ic n={open ? 'chev' : 'chevr'} s={11} />How programs use it</button>
      {open && <div style={{ paddingTop: 10, display: 'flex', flexDirection: 'column', gap: 10 }}>
        <pre className="scr m" style={{ margin: 0, padding: '9px 13px', fontSize: 12.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', borderRadius: 'min(var(--r),7px)' }}>{line}</pre>
        <div>{calls.map(([c, what]) => <div key={c} style={{ ...grid('210px minmax(0,1fr)'), padding: '4px 0' }}><span className="m" style={{ fontSize: 12.5 }}>{c}</span><span className="g" style={{ overflowWrap: 'anywhere' }}>{what}</span></div>)}</div>
      </div>}
    </div>
  );
}

function Log() {
  const [list, setList] = useState<Activity[] | null>(null);
  const [find, setFind] = useState('');
  useEffect(() => {
    void attempt(api.ActivityLog(1000)).then((l) => setList(l ?? []));
    return on('activity', (a) => setList((l) => [a, ...(l ?? [])].slice(0, 1000)));
  }, []);
  const cols = '110px 150px 170px minmax(0,1.300fr) minmax(0,1fr)';
  const shown = (list ?? []).filter((a) => !find || [a.source, a.what, a.target, a.result].join(' ').toLowerCase().includes(find.toLowerCase()));
  return (
    <section className="tile" aria-label="Activity log" style={{ flex: 1 }}>
      <Head title="Activity log" sub="What was done with other tools, and what programs did here. Tokens and passwords from the vault are never in it."><Text label="Filter" placeholder="Filter" value={find} onChange={setFind} style={{ width: 200, height: 29 }} /></Head>
      <div style={{ flex: 1, overflow: 'auto' }}>
        {shown.length > 0 && <div className="g" style={{ ...grid(cols), position: 'sticky', top: 0, zIndex: 1, padding: '6px 14px', fontSize: 12.5, borderBottom: '1px solid var(--line)', background: 'color-mix(in srgb,var(--ink) 6%,var(--field))' }}><span>When</span><span>With</span><span>What</span><span>Where</span><span>Result</span></div>}
        {shown.map((a, i) => <div key={i} style={{ ...grid(cols), alignItems: 'start', padding: '8px 14px', borderBottom: '1px solid var(--line)', overflowWrap: 'anywhere' }}><span className="g" title={new Date(a.time).toLocaleString()}>{ago(a.time)}</span><strong style={{ fontWeight: 600 }}>{a.source}</strong><span>{a.what}</span><span>{a.target}</span><span className={a.failed ? 'bad' : 'g'}>{a.result}</span></div>)}
        {list && !shown.length && <p className="g" style={{ padding: '4px 14px' }}>{find ? 'Nothing found.' : 'Nothing has happened yet.'}</p>}
      </div>
    </section>
  );
}
