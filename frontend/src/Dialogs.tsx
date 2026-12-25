import { Automation } from './automation/Automation';
import { useEffect, useState } from 'react';
import { api, type AlgorithmCatalog, type Question, type Session } from './api';
import type { Ask } from './bridge';
import { ButtonEditor } from './Buttons';
import { ImportDialog, proxyKinds } from './Import';
import { Palette } from './Palette';
import { RuleEditor } from './Rules';
import { SettingsDialog } from './Settings';
import { attempt, openSession, set, targets, useApp, type Popup } from './state';
import { Appearance } from './Appearance';
import { Player } from './Player';
import { Scripts } from './Scripts';
import { pasteTo, termOf } from './term';
import { Btn, Field, Modal, Scale, Seg, Select, Switch, Text } from './ui';
import { NewVault, Unlock, UnlockPopup } from './Vault';

export function Dialogs() {
  const d = useApp((s) => s.dialog);
  const q = useApp((s) => s.popup);
  const ask = useApp((s) => s.asks[0]);
  return (
    <>
      {d?.kind === 'session' && <SessionDialog key={d.session.id} first={d.session} />}
      {d?.kind === 'buttons' && <ButtonEditor bar={d.bar} button={d.button} />}
      {d?.kind === 'rules' && <RuleEditor first={d.set} />}
      {d?.kind === 'paste' && <PasteDialog tab={d.tab} text={d.text} />}
      {d?.kind === 'palette' && <Palette />}
      {d?.kind === 'settings' && <SettingsDialog first={d.page} />}
      {d?.kind === 'import' && <ImportDialog />}
      {d?.kind === 'appearance' && <Appearance />}
      {d?.kind === 'automation' && <Automation first={d.at} />}
      {d?.kind === 'scripts' && <Scripts first={d.path} />}
      {d?.kind === 'play' && <Player path={d.path} />}
      {q?.kind === 'confirm' && (
        <Modal title={q.title} onClose={() => set({ popup: null })} onSubmit={() => (set({ popup: null }), q.run())} foot={<><Btn onClick={() => set({ popup: null })}>Cancel</Btn><Btn pri type="submit" style={q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.ok}</Btn></>}>
          <span style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{q.text}</span>
        </Modal>
      )}
      {q?.kind === 'unlock' && <UnlockPopup key={q.problem} problem={q.problem} />}
      {q?.kind === 'criticality' && <CriticalityDialog key={q.title} q={q} />}
      {q?.kind === 'text' && <TextDialog title={q.title} label={q.label} value={q.value} run={q.run} />}
      {ask && <AskDialog key={ask.id} a={ask} />}
    </>
  );
}

function CriticalityDialog({ q }: { q: Extract<Popup, { kind: 'criticality' }> }) {
  const [n, setN] = useState(q.value);
  const close = () => set({ popup: null });
  return (
    <Modal title={q.title} onClose={close} onSubmit={() => (close(), void attempt(api.EditSessions(q.ids, { criticality: n })))} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit">{q.ids.length > 1 ? `Set for ${q.ids.length} sessions` : 'Set'}</Btn></>}>
      <Scale value={n} onChange={setN} />
      <span className="g">{q.note} Type crit:7 into the filter of the session list to see 7 and higher.</span>
    </Modal>
  );
}

function TextDialog({ title, label, value, run }: { title: string; label: string; value: string; run: (v: string) => void }) {
  const [v, setV] = useState(value);
  const close = () => set({ popup: null });
  return (
    <Modal title={title} onClose={close} onSubmit={() => (close(), run(v))} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit">OK</Btn></>}>
      <Field label={label}><Text auto type={/pass/i.test(label) ? 'password' : 'text'} value={v} onChange={setV} /></Field>
    </Modal>
  );
}

function PasteDialog({ tab, text }: { tab: string; text: string }) {
  const tabs = useApp((s) => s.tabs);
  const to = targets(tab);
  const [v, setV] = useState(text.replace(/\r\n?/g, '\n'));
  const close = () => (set({ dialog: null }), termOf(tab)?.term.focus());
  const n = v.replace(/\n$/, '').split('\n').length;
  return (
    <Modal width={620} title={`Paste ${n} ${n === 1 ? 'line' : 'lines'} into ${to.length > 1 ? `${to.length} sessions` : tabs[tab]?.session.name ?? ''}?`} onClose={close} onSubmit={() => (close(), pasteTo(to, v))}
      foot={<><Btn onClick={close}>Cancel</Btn><Btn onClick={() => setV(v.split('\n').map((l) => l.trim()).filter(Boolean).join('\n'))}>Trim lines</Btn><Btn pri type="submit">Paste</Btn></>}>
      {to.some((x) => tabs[x]?.session.production) && <span className="bad">{to.length > 1 ? 'A production session is among them.' : 'This is a production session.'}</span>}
      <textarea className="f m" aria-label="Text to paste" value={v} onChange={(e) => setV(e.target.value)} spellCheck={false} style={{ height: 260, padding: '8px 10px', resize: 'vertical', fontSize: 12.5 }} />
    </Modal>
  );
}

interface Challenge { text: string; echo: boolean; value?: string; until?: number; stored?: boolean }
const plate = { fontSize: 12.5, background: 'var(--field)', padding: '10px 12px', borderRadius: 'min(var(--r),7px)', overflowWrap: 'anywhere' } as const;
const Notes = ({ list }: { list?: string[] }) => <>{list?.map((n) => <span key={n} className="warn" style={{ overflowWrap: 'anywhere' }}>{n}</span>)}</>;

function AskDialog({ a }: { a: Ask }) {
  const name = useApp((s) => s.tabs[a.tab]?.session.name ?? '');
  const answer = (v: unknown) => {
    set((s) => ({ asks: s.asks.filter((x) => x.id !== a.id) }));
    void api.Answer(a.id, v).catch(() => {});
    termOf(a.tab)?.term.focus();
  };
  const no = () => answer(null);
  const q = a.question;
  const [text, setText] = useState(a.kind === 'login' ? (q.suggest ?? '') : '');
  const [pass, setPass] = useState('');
  const [save, setSave] = useState(false);
  const [keep, setKeep] = useState(false);
  const [many, setMany] = useState<Record<string, string>>(() => (a.kind === 'macro' ? Object.fromEntries((q as Question[]).map((x) => [x.label, x.default || x.choices?.[0] || ''])) : a.kind === 'challenge' ? Object.fromEntries((q.prompts as Challenge[]).map((p, i) => [i, p.value ?? ''])) : {}));
  const [wrong, setWrong] = useState<Record<string, string>>({});
  switch (a.kind) {
    case 'hostkey':
      return (
        <Modal width={600} title={q.changed ? `The key of ${q.host} has changed` : `First connection to ${q.host}`} onClose={no}
          foot={q.changed
            ? <><Btn onClick={() => answer('always')}>Trust the new key</Btn><Btn onClick={() => answer('once')}>Just this once</Btn><Btn pri onClick={no}>Do not connect</Btn></>
            : <><Btn onClick={no}>Do not connect</Btn><Btn onClick={() => answer('once')}>Just this once</Btn><Btn pri onClick={() => answer('always')}>Trust and connect</Btn></>}>
          <span>{q.changed ? 'Someone may be listening in, or the device was replaced or reinstalled. Only go on when you know why the key is new.' : 'Compare the fingerprint with the one of the device before you trust it.'}</span>
          <div className="m" style={plate}>
            {q.keyType} {q.bits ? `${q.bits} bits` : ''}<br />{q.sha256}<br /><span className="g">MD5 {q.md5}</span>
            {q.known?.map((k: string) => <div key={k} className="bad">Before: {k}</div>)}
          </div>
          {q.weak && <span className="warn">{q.weak}</span>}
        </Modal>
      );
    case 'weak':
      return (
        <Modal width={560} title={`${q.host} needs ${q.what === 'obsolete encryption' ? q.what : `an obsolete ${q.what}`}`} onClose={no}
          foot={<>{q.canSave && <Btn onClick={() => answer('always')}>Always for this session</Btn>}<Btn onClick={() => answer('once')}>Just this once</Btn><Btn pri onClick={no}>Do not connect</Btn></>}>
          <span>It offers nothing newer. Someone on the network between could read or change what is sent, passwords included. Nothing more than this is allowed:</span>
          <div className="m warn" style={plate}>{q.offered?.map((x: string) => <div key={x}>{x}</div>)}</div>
        </Modal>
      );
    case 'vault':
      return <Unlock key={a.id} problem={q.problem} answer={answer} />;
    case 'vault-new':
      return <NewVault key={a.id} a={a} answer={answer} />;
    case 'login':
      return (
        <Modal title={`Sign in to ${name && name !== q.host ? name : q.host}`} onClose={no} onSubmit={() => text.trim() && answer({ username: text, password: pass, saveName: keep, savePassword: save && !!pass })}
          foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit" disabled={!text.trim()}>Sign in</Btn></>}>
          {name && name !== q.host && <span className="g m">{q.host}</span>}
          <Field label="User name"><Text mono auto value={text} onChange={setText} /></Field>
          {q.password && <Field label="Password"><Text type="password" value={pass} placeholder="Leave empty to use a key" onChange={setPass} /></Field>}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8, alignItems: 'flex-start' }}>
            {q.canSave && <Switch on={keep} onChange={setKeep}>Save the user name in this session</Switch>}
            {q.password && pass && <Switch on={save} onChange={setSave}>Keep the password in the vault</Switch>}
          </div>
        </Modal>
      );
    case 'secret':
      return (
        <Modal title={q.title || name} onClose={no} onSubmit={() => answer({ value: text, save })} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit">OK</Btn></>}>
          <Notes list={q.notes} />
          {q.retry && <span className="bad">That was not accepted. Try again.</span>}
          <Field label={q.prompt}><Text auto type="password" value={text} onChange={setText} /></Field>
          {q.canSave && <Switch on={save} onChange={setSave}>Keep it in the vault</Switch>}
        </Modal>
      );
    case 'challenge':
      return (
        <Modal title={q.title || name} onClose={no} onSubmit={() => answer((q.prompts as Challenge[]).map((_, i) => many[i] ?? ''))} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit">OK</Btn></>}>
          <Notes list={q.notes} />
          {q.instruction && <span style={{ whiteSpace: 'pre-wrap' }}>{q.instruction}</span>}
          {(q.prompts as Challenge[]).map((p, i) => (
            <Field key={i} label={p.text}>
              <Text auto={!i} mono={!!p.value} type={p.echo || p.value ? 'text' : 'password'} value={many[i] ?? ''} placeholder={p.stored ? 'The saved password' : undefined} onChange={(v) => setMany({ ...many, [i]: v })} />
              {p.value && <span className="g">From the vault. A new one is taken when this one runs out.</span>}
            </Field>
          ))}
        </Modal>
      );
    case 'macro': {
      const list = q as Question[];
      const submit = async () => {
        const bad: Record<string, string> = {};
        for (const x of list) if (x.pattern) {
          const e = await api.CheckAnswer(x.pattern, many[x.label] ?? '');
          if (e) bad[x.label] = e;
        }
        setWrong(bad);
        if (!Object.keys(bad).length) answer(many);
      };
      return (
        <Modal title={list.length === 1 ? list[0].label : `Values for ${name}`} onClose={no} onSubmit={() => void submit()} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit">Send</Btn></>}>
          {list.map((x, i) => (
            <Field key={x.label} label={x.label}>
              {x.choices?.length ? <Select value={many[x.label]} options={x.choices.map((c) => [c, c])} onChange={(v) => setMany({ ...many, [x.label]: v })} />
                : <Text mono auto={!i} type={x.secret ? 'password' : 'text'} value={many[x.label] ?? ''} onChange={(v) => setMany({ ...many, [x.label]: v })} />}
              {wrong[x.label] && <span className="bad">{wrong[x.label]}</span>}
            </Field>
          ))}
        </Modal>
      );
    }
    case 'confirm':
      return (
        <Modal width={q.code ? 560 : undefined} title={q.title || name} onClose={() => answer(false)} onSubmit={() => answer(true)} foot={<><Btn onClick={() => answer(false)}>No</Btn><Btn pri type="submit" style={q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.ok || 'Yes'}</Btn></>}>
          <span style={{ overflowWrap: 'anywhere' }}>{q.text}</span>
          {q.code && <pre className="scr m" style={{ margin: 0, padding: '9px 13px', maxHeight: 260, overflow: 'auto', fontSize: 12.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', borderRadius: 'min(var(--r),7px)' }}>{q.code}</pre>}
        </Modal>
      );
    case 'receive':
      return <Modal title={`${name} sends files`} onClose={no} onSubmit={() => answer(text || q.dir)} foot={<><Btn onClick={no}>Refuse</Btn><Btn onClick={() => void attempt(api.PickDir('Save files in')).then((d) => d && setText(d))}>Choose folder</Btn><Btn pri type="submit">Receive</Btn></>}><Field label="Save in"><Text mono value={text || q.dir} onChange={setText} /></Field></Modal>;
    case 'send':
      return <Modal title={`${name} waits for files`} onClose={no} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri onClick={() => void attempt(api.PickFiles('Send files', true)).then((p) => p?.length && answer(p))}>Choose files</Btn></>}><span>The remote program asks for a ZMODEM upload.</span></Modal>;
  }
  return null;
}

// ---- session settings

const protocols: [string, string][] = [['ssh', 'SSH'], ['telnet', 'Telnet'], ['telnets', 'Telnet over TLS'], ['serial', 'Serial'], ['local', 'Local shell'], ['sftp', 'SFTP, files only'], ['ftps', 'FTP over TLS'], ['ftp', 'FTP'], ['ssh1', 'SSH-1'], ['rlogin', 'RLogin'], ['raw', 'Raw TCP']];
const ports: Record<string, number> = { ssh: 22, ssh1: 22, sftp: 22, telnet: 23, telnets: 992, rlogin: 513, ftp: 21, ftps: 21 };
const charsets = ['utf-8', 'iso-8859-1', 'windows-1252', 'cp437', 'shift_jis', 'gbk', 'koi8-r'];
const presets: [string, string, string][] = [
  ['', 'As in the settings', 'Uses the choice made for all sessions.'],
  ['modern', 'Modern', 'Strong algorithms only. Never falls back to weak ones.'],
  ['standard', 'Standard', 'Safe defaults. Asks before falling back to weak algorithms.'],
  ['legacy', 'Everything', 'For old equipment: DES, group1, DSA, MD5, SSH-1.'],
];

function SessionDialog({ first }: { first: Session }) {
  const cfg = useApp((s) => s.cfg);
  const sets = useApp((s) => s.rules.sets) ?? [];
  const from = useApp((s) => s.automation?.connections?.find((c) => c.id === first.source));
  const [x, setX] = useState<Session>(() => structuredClone(first));
  const [pass, setPass] = useState<string | null>(null);
  const [has, setHas] = useState(false);
  const [proxyPass, setProxyPass] = useState<string | null>(null);
  const [hasProxy, setHasProxy] = useState(false);
  const [page, setPage] = useState<'main' | 'crypto' | 'terminal' | 'steps'>('main');
  const [algos, setAlgos] = useState<AlgorithmCatalog | null>(null);
  const [serial, setSerial] = useState<string[]>([]);
  useEffect(() => {
    if (first.id) void api.HasPassword(first).then((h) => (setHas(!!h.login), setHasProxy(!!h.proxy)));
    void api.Algorithms().then(setAlgos);
  }, []);
  useEffect(() => {
    if (x.protocol === 'serial') void api.SerialPorts().then((l) => setSerial((l ?? []).map((p) => p.name))).catch(() => {});
  }, [x.protocol]);
  const up = (p: Partial<Session>) => setX({ ...x, ...p });
  const close = () => set({ dialog: null });
  const ready = { ...x, name: x.name || x.host || x.serial.device || 'Session' };
  const save = async (connect: boolean) => {
    const s = await attempt(api.SaveSession(ready, { ...(pass !== null && { login: pass }), ...(proxyPass !== null && { proxy: proxyPass }) }));
    if (!s) return;
    close();
    if (connect) void openSession(s.id);
  };
  const net = !['serial', 'local'].includes(x.protocol);
  const ssh = ['ssh', 'ssh1', 'sftp'].includes(x.protocol);
  const row = { display: 'flex', gap: 12, flexWrap: 'wrap' } as const;
  const cols: [string, keyof AlgorithmCatalog][] = [['Key exchange', 'kex'], ['Ciphers', 'ciphers'], ['MACs', 'macs'], ['Host keys', 'hostKeys']];
  return (
    <Modal width={page === 'crypto' ? 940 : 640} title={first.id ? first.name : 'New session'} onClose={close} onSubmit={() => void save(true)}
      foot={<>
        {first.id && !first.source && <Btn onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${first.name}?`, text: 'Its saved password is removed too.', ok: 'Delete', danger: true, run: () => (close(), void attempt(api.DeleteSessions([first.id]))) } })}>Delete</Btn>}
        <span style={{ flex: 1 }} /><Btn onClick={close}>Cancel</Btn>
        {!first.id && <Btn onClick={() => (close(), void openSession(ready))}>Connect without saving</Btn>}
        <Btn onClick={() => void save(false)}>Save</Btn><Btn pri type="submit">Save and connect</Btn>
      </>}>
      <Seg label="Page" value={page} onChange={setPage} options={[['main', 'Connection'], ...(ssh ? [['crypto', 'Encryption'] as ['crypto', string]] : []), ['terminal', 'Terminal'], ['steps', 'After login']]} />
      {from && <span className="g">{from.name} keeps this session up to date. What you change here stays.</span>}
      {page === 'main' && <>
        <div style={row}>
          <Field label="Protocol" style={{ flex: '0 0 170px' }}><Select value={x.protocol} options={protocols} onChange={(protocol) => up({ protocol, port: undefined })} /></Field>
          {net && <Field label="Address" style={{ flex: '1 1 200px' }}><Text mono auto value={x.host ?? ''} onChange={(host) => up({ host })} /></Field>}
          {net && <Field label="Port" style={{ flex: '0 0 86px' }}><Text mono value={x.port ? String(x.port) : ''} placeholder={String(ports[x.protocol] ?? '')} onChange={(p) => up({ port: +p.replace(/\D/g, '') || undefined })} /></Field>}
          {x.protocol === 'serial' && <>
            <Field label="Device" style={{ flex: '1 1 160px' }}><Text mono list="ports" value={x.serial.device ?? ''} onChange={(device) => up({ serial: { ...x.serial, device } })} /><datalist id="ports">{serial.map((p) => <option key={p} value={p} />)}</datalist></Field>
            <Field label="Speed" style={{ flex: '0 0 120px' }}><Select value={String(x.serial.baud ?? 9600)} options={[1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600].map((b) => [String(b), String(b)])} onChange={(b) => up({ serial: { ...x.serial, baud: +b } })} /></Field>
            <Field label="Flow control" style={{ flex: '0 0 130px' }}><Select value={x.serial.flow ?? ''} options={[['', 'None'], ['xonxoff', 'XON/XOFF']]} onChange={(flow) => up({ serial: { ...x.serial, flow } })} /></Field>
          </>}
          {x.protocol === 'local' && <Field label="Program, empty for the login shell" style={{ flex: '1 1 200px' }}><Text mono value={x.local.command ?? ''} onChange={(command) => up({ local: { ...x.local, command } })} /></Field>}
        </div>
        <div style={row}>
          <Field label="Name" style={{ flex: '1 1 180px' }}><Text value={x.name} placeholder={x.host} onChange={(name) => up({ name })} /></Field>
          <Field label="Folder" style={{ flex: '1 1 180px' }}><Text list="folders" value={x.folder ?? ''} placeholder="Campus/Core" onChange={(folder) => up({ folder })} /><datalist id="folders">{cfg.folders?.map((f) => <option key={f} value={f} />)}</datalist></Field>
        </div>
        {net && x.protocol !== 'raw' && (cfg.credentials?.length ?? 0) > 0 && <Field label="Login"><Select value={x.credentialId ?? ''} options={[['', 'Its own user name and password'], ...cfg.credentials!.map((c): [string, string] => [c.id, `${c.name}, ${c.username}`])]} onChange={(id) => up({ credentialId: id || undefined })} /></Field>}
        {net && x.protocol !== 'raw' && !x.credentialId && <div style={row}>
          <Field label="User name" style={{ flex: '1 1 180px' }}><Text mono value={x.username ?? ''} onChange={(username) => up({ username })} /></Field>
          <Field label="Password" style={{ flex: '1 1 180px' }}><Text type="password" value={pass ?? ''} placeholder={has && pass === null ? 'Saved' : 'Asked when needed'} onChange={setPass} /></Field>
        </div>}
        {ssh && <div style={{ display: 'flex', gap: 12, alignItems: 'flex-end' }}>
          <Field label="Key files" style={{ flex: 1 }}><Text mono value={(x.ssh.identityFiles ?? []).join(', ')} placeholder="The usual ones and the key agent" onChange={(v) => up({ ssh: { ...x.ssh, identityFiles: v ? v.split(',').map((k) => k.trim()) : undefined } })} /></Field>
          <Btn style={{ height: 31 }} onClick={() => void attempt(api.PickFiles('Key files', true)).then((p) => p?.length && up({ ssh: { ...x.ssh, identityFiles: p } }))}>Browse</Btn>
        </div>}
        {ssh && <Field label="Through these jump hosts, outermost first"><Text mono value={(x.ssh.jump ?? []).join(', ')} placeholder="user@bastion.example.com" onChange={(v) => up({ ssh: { ...x.ssh, jump: v ? v.split(',').map((k) => k.trim()) : undefined } })} /></Field>}
        {net && <div style={row}>
          <Field label="Proxy" style={{ flex: '0 0 110px' }}><Select value={x.proxy.kind ?? ''} options={[['', 'None'], ...proxyKinds]} onChange={(kind) => up({ proxy: kind ? { ...x.proxy, kind } : {} })} /></Field>
          {x.proxy.kind && <>
            <Field label="Proxy address" style={{ flex: '1 1 150px' }}><Text mono value={x.proxy.host ?? ''} onChange={(host) => up({ proxy: { ...x.proxy, host: host.trim() } })} /></Field>
            <Field label="Proxy port" style={{ flex: '0 0 86px' }}><Text mono value={x.proxy.port ? String(x.proxy.port) : ''} placeholder={x.proxy.kind === 'http' ? '8080' : '1080'} onChange={(p) => up({ proxy: { ...x.proxy, port: +p.replace(/\D/g, '') || undefined } })} /></Field>
            <Field label="Proxy user" style={{ flex: '1 1 90px' }}><Text mono value={x.proxy.username ?? ''} onChange={(username) => up({ proxy: { ...x.proxy, username } })} /></Field>
            {x.proxy.kind !== 'socks4' && x.proxy.username && <Field label="Proxy password" style={{ flex: '1 1 90px' }}><Text type="password" value={proxyPass ?? ''} placeholder={hasProxy && proxyPass === null ? 'Saved' : ''} onChange={setProxyPass} /></Field>}
          </>}
        </div>}
        <Scale value={x.criticality ?? 0} onChange={(n) => up({ criticality: n || undefined })} />
        <div style={{ display: 'flex', gap: 22, flexWrap: 'wrap' }}>
          <Switch on={!!x.production} onChange={(production) => up({ production })}>Production: mark it and ask before sending</Switch>
          <Switch on={!!x.autoReconnect} onChange={(autoReconnect) => up({ autoReconnect })}>Reconnect by itself</Switch>
        </div>
      </>}
      {page === 'crypto' && <>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(190px,1fr))', gap: 9 }}>
          {presets.map(([id, n, d]) => <button type="button" key={id} className="btn" aria-pressed={(x.ssh.algorithms ?? '') === id} onClick={() => up({ ssh: { ...x.ssh, algorithms: id } })} style={{ height: 'auto', flexDirection: 'column', alignItems: 'flex-start', gap: 4, padding: '11px 13px', whiteSpace: 'normal', ...((x.ssh.algorithms ?? '') === id && { background: 'var(--sel)', borderColor: 'var(--acc)' }) }}><strong style={{ fontWeight: 600, fontSize: 15 }}>{n}</strong><span className="g">{d}</span></button>)}
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4,minmax(0,1fr))', gap: 12 }}>
          {cols.map(([n, k]) => <section key={k}><h2 className="h" style={{ paddingBottom: 6 }}>{n}</h2><div style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r),7px)', background: 'var(--field)', maxHeight: 300, overflow: 'auto' }}>
            {algos?.[k]?.filter((g) => (x.ssh.algorithms ?? '') !== 'modern' || !g.weak).map((g) => <div key={g.name} title={g.name} style={{ display: 'flex', gap: 8, padding: '3px 9px', borderBottom: '1px solid var(--line)' }}><span className="m" style={{ flex: 1, fontSize: 11.5, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{g.name}</span>{(g.weak || g.pq) && <span className={g.weak ? 'warn' : 'good'} style={{ fontSize: 12 }}>{g.weak ? 'weak' : 'pq'}</span>}</div>)}
          </div></section>)}
        </div>
        <div style={{ display: 'flex', gap: 22, flexWrap: 'wrap' }}>
          <Switch on={!x.ssh.noAgent} onChange={(v) => up({ ssh: { ...x.ssh, noAgent: !v } })}>Use the key agent</Switch>
          <Switch on={!!x.ssh.forwardAgent} onChange={(forwardAgent) => up({ ssh: { ...x.ssh, forwardAgent } })}>Forward the agent</Switch>
          <Switch on={!!x.ssh.forwardX11} onChange={(forwardX11) => up({ ssh: { ...x.ssh, forwardX11 } })}>Forward X11</Switch>
        </div>
      </>}
      {page === 'terminal' && <>
        <div style={row}>
          <Field label="Highlighting" style={{ flex: '1 1 220px' }}><Select value={x.highlight.mode === 'sets' ? (x.highlight.sets?.[0]?.id ?? '') : x.highlight.mode === 'off' ? 'off' : ''} options={[['', 'Recognise the device'], ['off', 'Off'], ...sets.map((s) => [s.id, s.name] as [string, string])]} onChange={(v) => up({ highlight: v === '' ? {} : v === 'off' ? { mode: 'off' } : { mode: 'sets', sets: [{ id: v, level: 3 }] } })} /></Field>
          <Field label="Button bar" style={{ flex: '1 1 160px' }}><Select value={x.buttonBar ?? ''} options={[['', 'Fits the device'], ...(cfg.bars ?? []).map((b) => [b.id, b.name] as [string, string])]} onChange={(buttonBar) => up({ buttonBar })} /></Field>
        </div>
        <div style={row}>
          <Field label="Font size" style={{ flex: '0 0 100px' }}><Text value={x.terminal.fontSize ? String(x.terminal.fontSize) : ''} placeholder={String(cfg.settings.terminal.fontSize)} onChange={(v) => up({ terminal: { ...x.terminal, fontSize: +v || undefined } })} /></Field>
          <Field label="Character set" style={{ flex: '0 0 150px' }}><Select value={x.terminal.encoding ?? ''} options={[['', 'As in the settings'], ['utf-8', 'UTF-8'], ['iso-8859-1', 'Latin 1'], ['windows-1252', 'Windows 1252'], ['cp437', 'DOS 437'], ['shift_jis', 'Shift JIS'], ['gbk', 'GBK'], ['koi8-r', 'KOI8-R'], ...(first.terminal.encoding && !charsets.includes(first.terminal.encoding) ? [[first.terminal.encoding, first.terminal.encoding.toUpperCase()] as [string, string]] : [])]} onChange={(encoding) => up({ terminal: { ...x.terminal, encoding } })} /></Field>
          <Field label="Backspace sends" style={{ flex: '0 0 150px' }}><Select value={x.terminal.backspace ?? ''} options={[['', 'As in the settings'], ['del', 'Delete, 127'], ['bs', 'Ctrl+H']]} onChange={(backspace) => up({ terminal: { ...x.terminal, backspace } })} /></Field>
          <Field label="Log to a file" style={{ flex: '0 0 150px' }}><Select value={x.logging.auto ?? ''} options={[['', 'As in the settings'], ['on', 'Always'], ['off', 'Never']]} onChange={(auto) => up({ logging: { ...x.logging, auto } })} /></Field>
        </div>
        <Field label="Notes"><textarea className="f" value={x.notes ?? ''} onChange={(e) => up({ notes: e.target.value })} style={{ height: 90, padding: '7px 10px', resize: 'vertical' }} /></Field>
      </>}
      {page === 'steps' && <>
        <span className="g">Each step waits for text in the output and then sends a macro.</span>
        {(x.loginSteps ?? []).map((p, i) => {
          const edit = (v: Partial<typeof p>) => up({ loginSteps: x.loginSteps!.map((y, k) => (k === i ? { ...y, ...v } : y)) });
          return <div key={i} style={{ display: 'flex', gap: 9, alignItems: 'flex-end' }}><Field label="Wait for" style={{ flex: 1 }}><Text mono value={p.expect} onChange={(expect) => edit({ expect })} /></Field><Field label="Then send" style={{ flex: 1 }}><Text mono value={p.send} onChange={(send) => edit({ send })} /></Field><Btn style={{ height: 31 }} onClick={() => up({ loginSteps: x.loginSteps!.filter((_, k) => k !== i) })}>Remove</Btn></div>;
        })}
        <div><Btn icon="plus" onClick={() => up({ loginSteps: [...(x.loginSteps ?? []), { expect: '[>#$] ?$', send: 'terminal length 0\\r' }] })}>Step</Btn></div>
      </>}
    </Modal>
  );
}
