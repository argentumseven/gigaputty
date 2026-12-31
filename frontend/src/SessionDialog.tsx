// The settings of one session.
import { useEffect, useState, type CSSProperties, type ReactNode } from 'react';
import { api, type AlgorithmCatalog, type AlgorithmSet, type CodePreview, type Passwords, type Session, type StoreCertificate } from './api';
import { usePorts, portOption } from './serial';
import { barOptions } from './Buttons';
import { ColorPick } from './ColorPick';
import { protocolPorts, protocolsFor } from './commands';
import { FontPick } from './FontPick';
import { keeps } from './History';
import { proxyKinds } from './Import';
import { attempt, get, place, set, toast, useApp } from './state';
import { Btn, Field, Ic, IconBtn, Modal, Scale, Select, Switch, Text, type Icon } from './ui';

export const charsets: [string, string][] = [['utf-8', 'UTF-8'], ['iso-8859-1', 'Latin 1'], ['windows-1252', 'Windows 1252'], ['cp437', 'DOS 437'], ['shift_jis', 'Shift JIS'], ['gbk', 'GBK'], ['koi8-r', 'KOI8-R']];
const inherit: [string, string] = ['', 'As in the settings'];
const onOff: [string, string][] = [inherit, ['on', 'On'], ['off', 'Off']];
const speeds = [300, 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600];
const row: CSSProperties = { display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end' };
const presets: [string, string, string][] = [
  ['', 'As in the settings', 'Uses the choice made for all sessions.'],
  ['modern', 'Modern', 'Strong algorithms only. Never falls back to weak ones.'],
  ['standard', 'Standard', 'Strong ones. Asks before it uses a weak one.'],
  ['legacy', 'Everything', 'For old equipment: DES, group1, DSA, MD5, SSH-1.'],
  ['custom', 'My own choice', 'Only what is ticked below, in this order.'],
];
const kinds: [string, keyof AlgorithmCatalog & keyof AlgorithmSet][] = [['Key exchange', 'kex'], ['Ciphers', 'ciphers'], ['Integrity', 'macs'], ['Host keys', 'hostKeys']];

type Page = 'main' | 'login' | 'crypto' | 'net' | 'terminal' | 'look' | 'steps';
const Head = ({ children, note }: { children: ReactNode; note?: ReactNode }) => <div className="sub"><h2 className="h">{children}</h2>{note && <span className="g">{note}</span>}</div>;

/** A list of files or addresses. */
function Several({ list, onChange, add, placeholder, label, more, name }: { list: string[]; onChange: (l: string[]) => void; add?: ReactNode; placeholder: string; label: string; more?: (add: (x: string[]) => void) => void; name?: (x: string) => string }) {
  const [text, setText] = useState('');
  const put = (x: string[]) => onChange([...new Set([...list, ...x.map((y) => y.trim()).filter(Boolean)])]);
  const enter = () => text.trim() && (put(text.split(',')), setText(''));
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <span className="g">{label}</span>
      {list.map((x, i) => (
        <div key={x} className="entry">
          <span className="m cut" title={x} style={{ flex: 1, fontSize: 12.5 }}>{name?.(x) ?? x}</span>
          {i > 0 && <IconBtn icon="up" size={24} label={`Move ${x} up`} onClick={() => onChange([...list.slice(0, i - 1), x, list[i - 1], ...list.slice(i + 1)])} />}
          <IconBtn icon="x" size={24} label={`Remove ${x}`} onClick={() => onChange(list.filter((y) => y !== x))} />
        </div>
      ))}
      <div style={{ display: 'flex', gap: 8 }}>
        <input className="f m" style={{ flex: 1 }} aria-label={label} placeholder={placeholder} value={text} spellCheck={false} onChange={(e) => setText(e.target.value)} onBlur={enter} onKeyDown={(e) => e.key === 'Enter' && text.trim() && (e.preventDefault(), enter())} />
        {more && <Btn style={{ height: 31 }} onClick={() => more(put)}>Browse…</Btn>}
        {add}
      </div>
    </div>
  );
}

/** The secret of an authenticator app, with the code it gives right now. */
export function CodeSecret({ value, saved, onChange }: { value: string | null; saved: boolean; onChange: (v: string) => void }) {
  const [now, setNow] = useState<CodePreview | null>(null);
  const [bad, setBad] = useState('');
  const [left, setLeft] = useState(0);
  useEffect(() => {
    setNow(null);
    setBad('');
    if (!value) return;
    let live = true;
    const ask = () => void api.TryCode(value).then((c) => live && (setNow(c), setBad('')), (e) => live && setBad(e.message));
    ask();
    const t = window.setInterval(() => setNow((c) => {
      const s = c ? Math.ceil(c.until - Date.now() / 1000) : 0;
      setLeft(Math.max(0, s));
      if (c && s <= 0) ask();
      return c;
    }), 250);
    return () => ((live = false), window.clearInterval(t));
  }, [value]);
  return (
    <>
      <Field label="Secret of the authenticator app, or the otpauth:// address of its QR code"><Text type="password" mono value={value ?? ''} placeholder={saved && value === null ? 'Saved' : 'Codes are asked for when none is saved'} onChange={onChange} /></Field>
      {bad && <span className="warn">{bad}</span>}
      {now && <span>The code now is <strong className="m" style={{ letterSpacing: 1.5, fontSize: 15 }}>{now.code}</strong> <span className="g">for {left} s{now.issuer || now.name ? `, ${[now.issuer, now.name].filter(Boolean).join(' ')}` : ''}. It has to be the one your app shows.</span></span>}
      {saved && value === null && <div><Btn onClick={() => onChange('')}>Remove the saved secret</Btn></div>}
    </>
  );
}

export function Certificates({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const [list, setList] = useState<StoreCertificate[] | null>(null);
  const [bad, setBad] = useState('');
  const look = () => void api.Certificates().then((l) => (setList(l ?? []), setBad('')), (e) => (setList([]), setBad(e.message)));
  useEffect(look, []);
  if (!list?.length && !value && !bad) return null; // no store on this system, or nothing in it
  return (
    <>
      <Field label="Certificate of the Windows store, also on a smart card"><Select value={value} options={[['', 'None'], ...(list ?? []).map((c): [string, string] => [c.id, `${c.subject}, ${c.keyType}${c.card ? ', smart card' : ''}, ${c.expired ? 'expired' : `until ${new Date(c.until * 1000).toLocaleDateString()}`}`])]} onChange={onChange} /></Field>
      {bad && <span className="warn">{bad}</span>}
      {value && <span className="g">The private key stays in Windows. The server has to trust the authority of the certificate, or to know its public key: <button type="button" style={{ textDecoration: 'underline' }} onClick={() => { const c = list?.find((x) => x.id === value); if (c) void navigator.clipboard.writeText(c.publicKey); }}>copy it</button>.</span>}
    </>
  );
}

function Algorithms({ x, up, catalog }: { x: Session; up: (p: Partial<Session['ssh']>) => void; catalog: AlgorithmCatalog | null }) {
  const preset = x.ssh.algorithms ?? '';
  const own = preset === 'custom';
  const on = (k: (typeof kinds)[number][1]) => (own && x.ssh.custom[k]?.length ? x.ssh.custom[k]! : (catalog?.[k] ?? []).filter((g) => preset === 'legacy' || !g.weak).map((g) => g.name));
  const change = (k: (typeof kinds)[number][1], list: string[]) => up({ algorithms: 'custom', custom: { ...x.ssh.custom, [k]: list } });
  return (
    <>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(200px,1fr))', gap: 9 }}>
        {presets.map(([id, n, d]) => <button type="button" key={id} className="btn choice" aria-pressed={preset === id} onClick={() => up({ algorithms: id })}><strong>{n}</strong><span className="g">{d}</span></button>)}
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(250px,1fr))', gap: 12 }}>
        {kinds.map(([n, k]) => {
          const use = on(k);
          const list = [...use.map((name) => catalog?.[k]?.find((g) => g.name === name) ?? { name, weak: false }), ...(catalog?.[k] ?? []).filter((g) => !use.includes(g.name))];
          return (
            <section key={k}>
              <h2 className="h" style={{ paddingBottom: 6 }}>{n}</h2>
              <div className="algos">
                {list.map((g) => {
                  const y = use.includes(g.name);
                  const i = use.indexOf(g.name);
                  return (
                    <div key={g.name} className={y ? '' : 'g'}>
                      <button type="button" role="checkbox" aria-checked={y} disabled={y && use.length === 1} onClick={() => change(k, y ? use.filter((m) => m !== g.name) : [...use, g.name])} title={g.name}><span className="tick">{y && <Ic n="check" s={12} />}</span><span className="m cut">{g.name}</span></button>
                      {(g.weak || g.pq) && <span className={g.weak ? 'warn' : 'good'} title={g.weak ? 'Obsolete, for old devices only' : 'Includes a post-quantum algorithm'} style={{ fontSize: 12 }}>{g.weak ? 'weak' : 'post-quantum'}</span>}
                      {own && i > 0 && <IconBtn icon="up" size={20} label={`Prefer ${g.name}`} onClick={() => change(k, [...use.slice(0, i - 1), g.name, use[i - 1], ...use.slice(i + 1)])} />}
                    </div>
                  );
                })}
              </div>
            </section>
          );
        })}
      </div>
      {!!x.ssh.allow?.length && <div className="entry"><span style={{ flex: 1 }}>You allowed {x.ssh.allow.join(', ')} for this server.</span><Btn onClick={() => up({ allow: undefined })}>Take that back</Btn></div>}
    </>
  );
}

export function SessionDialog({ first }: { first: Session }) {
  const cfg = useApp((s) => s.cfg);
  const sets = useApp((s) => s.rules.sets) ?? [];
  const from = useApp((s) => s.automation?.connections?.find((c) => c.id === first.source));
  const [x, setX] = useState<Session>(() => structuredClone(first));
  const [secrets, setSecrets] = useState<Passwords>({});
  const [has, setHas] = useState<Record<string, boolean>>({});
  const [page, setPage] = useState<Page>('main');
  const [catalog, setCatalog] = useState<AlgorithmCatalog | null>(null);
  const { ports: devices, error: portError } = usePorts(x.protocol === 'serial');
  useEffect(() => {
    if (first.id) void api.HasPassword(first).then((h) => setHas(h ?? {}), () => {});
    void api.Algorithms().then(setCatalog, () => {});
  }, []);
  const up = (p: Partial<Session>) => setX((o) => ({ ...o, ...p }));
  const ssh = (p: Partial<Session['ssh']>) => setX((o) => ({ ...o, ssh: { ...o.ssh, ...p } }));
  const policyOff = cfg.policy.off ?? [];
  const pauses = !!(x.terminal.lineDelayMs || x.terminal.charDelayMs || x.terminal.promptPattern);
  const term = (p: Partial<Session['terminal']>) => setX((o) => ({ ...o, terminal: { ...o.terminal, ...p } }));
  const serial = (p: Partial<Session['serial']>) => setX((o) => ({ ...o, serial: { ...o.serial, ...p } }));
  const secret = (p: Partial<Passwords>) => setSecrets((o) => ({ ...o, ...p }));
  const close = () => set({ dialog: null });
  const [begun] = useState(() => JSON.stringify(x));
  const leave = () => (JSON.stringify(x) === begun && !Object.keys(secrets).length ? close() : set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: `What you changed here${first.id ? ` for ${first.name}` : ''} is not saved.`, ok: 'Discard', danger: true, run: close } }));
  const ready = { ...x, name: x.name.trim() || x.host || x.serial.device || 'Session', host: x.host?.trim() };
  const net = !['serial', 'local'].includes(x.protocol);
  const isSSH = ['ssh', 'sftp'].includes(x.protocol);
  const files = ['sftp', 'ftp', 'ftps'].includes(x.protocol);
  const named = net && x.protocol !== 'raw';
  const missing = net && !ready.host ? 'The address is missing' : x.protocol === 'serial' && !x.serial.device ? 'The port is missing' : '';
  // Making a session never connects to it. It is shown in the list, from where it can be opened.
  const save = async () => {
    if (missing) return setPage('main');
    const s = await attempt(api.SaveSession(ready, secrets));
    if (!s) return;
    if (first.id) return close();
    const { tabs, panels } = get();
    const there = Object.values(tabs).some((t) => t.session.id === s.id || (!t.session.id && t.session.host === s.host && t.session.username === s.username && s.protocol !== 'local'));
    set({ dialog: null, reveal: panels.side ? s.id : null });
    toast(there ? `${s.name} is saved.` : panels.side ? `${s.name} is created. Double-click it to connect.` : `${s.name} is created. Quick connect finds it.`);
  };
  const once = async (privateTab = false) => {
    if (missing) return setPage('main');
    const tab = await attempt(api.ConnectOnce(ready, secrets, privateTab));
    if (tab) { close(); place(tab); }
  };
  const g = cfg.settings.terminal;
  const pages: [Page, string, Icon, boolean][] = [['main', 'Connection', 'link', true], ['login', 'Sign-in', 'key', named], ['crypto', 'Encryption', 'shield', isSSH], ['net', 'Jump hosts, proxy', 'tunnel', net], ['terminal', 'Terminal', 'script', !files], ['look', 'Look and logs', 'eye', true], ['steps', 'After sign-in', 'chevr', !files]];
  const now = pages.find((p) => p[0] === page)![3] ? page : 'main';
  const sessions = (cfg.sessions ?? []).filter((s) => s.protocol === 'ssh' && s.id !== x.id);
  const jumpName = (j: string) => cfg.sessions?.find((s) => s.id === j)?.name ?? j;
  return (
    <Modal width={900} title={first.id ? first.name : 'New session'} onClose={leave} onSubmit={() => void save()}
      foot={<>
        {first.id && !first.source && <Btn onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${first.name}?`, text: 'Its saved password is removed too.', ok: 'Delete', danger: true, run: () => (close(), void attempt(api.DeleteSessions([first.id]))) } })}>Delete…</Btn>}
        <span className="warn" style={{ flex: 1 }}>{missing && page !== 'main' ? missing : ''}</span><Btn onClick={leave}>Cancel</Btn>
        <Btn label="No workspace, recent connections, session logging, command history or password saves" onClick={() => void once(true)}>Connect privately</Btn>
        {!first.id && <Btn onClick={() => void once()}>Connect without saving</Btn>}
        <Btn pri type="submit">{first.id ? 'Save' : 'Create'}</Btn>
      </>}>
      <div className="pages">
        <nav aria-label="Pages">{pages.filter((p) => p[3]).map(([k, n, icon]) => <button type="button" key={k} className={'nav' + (now === k ? ' y' : '')} aria-current={now === k} onClick={() => setPage(k)}><Ic n={icon} s={14} />{n}</button>)}</nav>
        <div className="page">
          {from && <span className="g">{from.name} keeps this session up to date. What you change here stays.</span>}
          {now === 'main' && <>
            <div style={row}>
              <Field label="Protocol" style={{ flex: '0 0 170px' }}><Select label="Protocol" value={x.protocol} options={protocolsFor(x.protocol)} onChange={(protocol) => up({ protocol, port: undefined })} /></Field>
              {net && <Field label="Address" style={{ flex: '1 1 200px' }}><Text mono auto value={x.host ?? ''} placeholder="Name or IP address" onChange={(host) => up({ host })} /></Field>}
              {net && <Field label="Port" style={{ flex: '0 0 86px' }}><Text mono value={x.port ? String(x.port) : ''} placeholder={String(protocolPorts[x.protocol] ?? '')} onChange={(p) => up({ port: Math.min(65535, +p.replace(/\D/g, '')) || undefined })} /></Field>}
              {x.protocol === 'serial' && <>
                <Field label="Port" style={{ flex: '1 1 160px' }}><Select label="Port" value={x.serial.device ?? ''} options={[['', 'Choose port'], ...(x.serial.device && !devices?.some((d) => d.name === x.serial.device) ? [[x.serial.device, x.serial.device + ' (not listed)'] as [string, string]] : []), ...(devices ?? []).map(portOption)]} onChange={(device) => serial({ device })} /></Field>
                <Btn style={{ height: 31 }} onClick={() => set({ popup: { kind: 'text', title: 'Serial port', label: 'Name of the port', value: x.serial.device ?? '', run: (device) => serial({ device: device.trim() }) } })}>Another…</Btn>
              </>}
              {x.protocol === 'local' && <Field label="Program, empty for the usual shell" style={{ flex: '1 1 200px' }}><Text mono value={x.local.command ?? ''} onChange={(command) => up({ local: { ...x.local, command } })} /></Field>}
            </div>
            {x.protocol === 'serial' && <div style={row}>
              <Field label="Speed" style={{ flex: '1 1 110px' }}><Select label="Speed" value={String(x.serial.baud ?? 9600)} options={speeds.map((b) => [String(b), String(b)])} onChange={(b) => serial({ baud: +b })} /></Field>
              <Field label="Data bits" style={{ flex: '1 1 80px' }}><Select label="Data bits" value={String(x.serial.dataBits ?? 8)} options={['5', '6', '7', '8'].map((b) => [b, b])} onChange={(b) => serial({ dataBits: +b })} /></Field>
              <Field label="Parity" style={{ flex: '1 1 90px' }}><Select label="Parity" value={x.serial.parity || 'none'} options={[['none', 'None'], ['even', 'Even'], ['odd', 'Odd'], ['mark', 'Mark'], ['space', 'Space']]} onChange={(parity) => serial({ parity })} /></Field>
              <Field label="Stop bits" style={{ flex: '1 1 80px' }}><Select label="Stop bits" value={x.serial.stopBits || '1'} options={[['1', '1'], ['1.5', '1.5'], ['2', '2']]} onChange={(stopBits) => serial({ stopBits })} /></Field>
              <Field label="Flow control" style={{ flex: '1 1 110px' }}><Select label="Flow control" value={x.serial.flow || 'none'} options={[['none', 'None'], ['xonxoff', 'XON/XOFF'], ['rtscts', 'RTS/CTS'], ['rtscts+xonxoff', 'RTS/CTS + XON/XOFF']]} onChange={(flow) => serial({ flow, noRts: flow.startsWith('rtscts') ? false : x.serial.noRts })} /></Field>
            </div>}
            {x.protocol === 'serial' && <>
              {portError && <span role="alert">{portError}</span>}
              <Switch on={!x.serial.noDtr} onChange={(on) => serial({ noDtr: !on })}>Assert DTR on open</Switch>
              {x.serial.flow?.startsWith('rtscts') ? <span className="g">The driver controls RTS during handshaking.</span> : <Switch on={!x.serial.noRts} onChange={(on) => serial({ noRts: !on })}>Assert RTS on open</Switch>}
            </>}
            {x.protocol === 'local' && <div style={row}>
              <Field label="Its arguments, one in each line" style={{ flex: '1 1 200px' }}><textarea className="f m" value={(x.local.args ?? []).join('\n')} onChange={(e) => up({ local: { ...x.local, args: e.target.value ? e.target.value.split('\n') : undefined } })} spellCheck={false} style={{ height: 62, padding: '6px 10px', resize: 'vertical', fontSize: 12.5 }} /></Field>
              <Field label="Start in this folder" style={{ flex: '1 1 200px' }}><Text mono value={x.local.dir ?? ''} placeholder="Your home folder" onChange={(dir) => up({ local: { ...x.local, dir } })} /></Field>
            </div>}
            <div style={row}>
              <Field label="Name" style={{ flex: '1 1 180px' }}><Text value={x.name} placeholder={x.host} onChange={(name) => up({ name })} /></Field>
              <Field label="Folder" style={{ flex: '1 1 180px' }}><Text list="folders" value={x.folder ?? ''} placeholder="Campus/Core" onChange={(folder) => up({ folder })} /><datalist id="folders">{cfg.folders?.map((f) => <option key={f} value={f} />)}</datalist></Field>
              <Field label="Color" style={{ flex: '0 0 122px' }}><ColorPick label="Color" value={x.color ?? ''} onChange={(color) => up({ color })} /></Field>
            </div>
            <Scale value={x.criticality ?? 0} onChange={(n) => up({ criticality: n || undefined })} />
            <Switch on={!!x.production} onChange={(production) => up({ production })}>Production: mark it, and ask before buttons and before pastes with a line break</Switch>
            <Switch on={!!x.autoReconnect} onChange={(autoReconnect) => up({ autoReconnect })}>Connect again by itself when the connection breaks</Switch>
            <Field label="Notes"><textarea className="f" value={x.notes ?? ''} onChange={(e) => up({ notes: e.target.value })} style={{ height: 66, padding: '7px 10px', resize: 'vertical' }} /></Field>
          </>}

          {now === 'login' && <>
            {(cfg.credentials?.length ?? 0) > 0 && <Field label="Login"><Select label="Login" value={x.credentialId ?? ''} options={[['', 'Its own user name and password'], ...cfg.credentials!.map((c): [string, string] => [c.id, `${c.name}, ${c.username}`])]} onChange={(id) => up({ credentialId: id || undefined })} /></Field>}
            {!x.credentialId && <div style={row}>
              <Field label="User name" style={{ flex: '1 1 180px' }}><Text mono value={x.username ?? ''} placeholder="Asked for when empty" onChange={(username) => up({ username })} /></Field>
              <Field label="Password" style={{ flex: '1 1 180px' }}><Text type="password" value={secrets.login ?? ''} placeholder={has.login && secrets.login === undefined ? 'Saved' : 'Asked for when needed'} onChange={(login) => secret({ login })} /></Field>
              {has.login && secrets.login === undefined && <Btn style={{ height: 31 }} onClick={() => secret({ login: '' })}>Forget it</Btn>}
            </div>}
            {!files && <Field label="Enable password, for the macro tag {{enable}}" style={{ maxWidth: 330 }}><Text type="password" value={secrets.enable ?? ''} placeholder={has.enable && secrets.enable === undefined ? 'Saved' : 'None'} onChange={(enable) => secret({ enable })} /></Field>}
            {isSSH && <>
              <Head note="They are tried before the password. Files of keys on a security key work as well.">Keys and certificates</Head>
              <Several label="Key files" list={x.ssh.identityFiles ?? []} onChange={(l) => ssh({ identityFiles: l.length ? l : undefined })} placeholder="The usual ones in ~/.ssh, or a path" more={(put) => void attempt(api.PickFiles('Key files', true)).then((p) => p && put(p))} />
              <Several label="Certificates for them, X.509 or made by ssh-keygen -s" list={x.ssh.certificates ?? []} onChange={(l) => ssh({ certificates: l.length ? l : undefined })} placeholder="A file that ends in -cert.pub beside the key is found by itself" more={(put) => void attempt(api.PickFiles('Certificates', true)).then((p) => p && put(p))} />
              <Certificates value={x.ssh.storeKey ?? ''} onChange={(storeKey) => ssh({ storeKey: storeKey || undefined })} />
              {(x.ssh.storeKey || !!x.ssh.certificates?.length || !!x.ssh.x509) && <Field label="An X.509 certificate signs in" style={{ maxWidth: 420 }}><Select label="An X.509 certificate signs in" value={x.ssh.x509 ?? ''} options={[['', 'As a certificate, then as a plain key'], ['only', 'Only as a certificate'], ['never', 'Only as a plain key']]} onChange={(v) => ssh({ x509: v || undefined })} /></Field>}
              <div style={{ display: 'flex', gap: '10px 22px', flexWrap: 'wrap' }}>
                <Switch on={!x.ssh.noAgent} onChange={(v) => ssh({ noAgent: !v })}>Use the key agent</Switch>
                <Switch on={!x.ssh.noPublicKey} onChange={(v) => ssh({ noPublicKey: !v })}>Offer keys at all</Switch>
              </div>
              <Head note="For servers that ask for a code after the password or the key.">Second factor</Head>
              <CodeSecret value={secrets.code ?? null} saved={!!has.code} onChange={(code) => secret({ code })} />
              {(secrets.code || (has.code && secrets.code === undefined)) && <Switch on={!!x.ssh.sendCodes} onChange={(sendCodes) => ssh({ sendCodes })}>Answer with the code by itself</Switch>}
              {(secrets.code || (has.code && secrets.code === undefined)) && <span className="warn">With the password and this secret in one vault, whoever opens the vault has both factors. Where that matters, leave the secret in the app on your phone.</span>}
            </>}
          </>}

          {now === 'crypto' && <>
            <Algorithms x={x} up={ssh} catalog={catalog} />
            <div style={{ display: 'flex', gap: '10px 22px', flexWrap: 'wrap' }}>
              <Switch on={!!x.ssh.forwardAgent} onChange={(forwardAgent) => ssh({ forwardAgent })}>Forward the key agent</Switch>
              <Switch on={!!x.ssh.forwardX11} onChange={(forwardX11) => ssh({ forwardX11 })}>Forward X11</Switch>
            </div>
            {x.ssh.forwardAgent && <span className="warn">An administrator of the server can sign in elsewhere with your keys while you are connected. A jump host does the same job without that risk.</span>}
            {x.ssh.forwardX11 && <Field label="X11 display, empty for the usual one" style={{ width: 280 }}><Text mono value={x.ssh.x11Display ?? ''} placeholder="localhost:0" onChange={(x11Display) => ssh({ x11Display })} /></Field>}
          </>}

          {now === 'net' && <>
            {isSSH && <>
              <Head note="The connection goes through them, the outermost first. None of them can read it.">Jump hosts</Head>
              <Several label="Saved sessions or addresses" list={x.ssh.jump ?? []} name={jumpName} onChange={(l) => ssh({ jump: l.length ? l : undefined })} placeholder="user@bastion.example.com"
                add={sessions.length > 0 && <Select label="Add a saved session" value="" options={[['', 'Saved session…'], ...sessions.map((s): [string, string] => [s.id, s.name])]} onChange={(id) => id && ssh({ jump: [...new Set([...(x.ssh.jump ?? []), id])] })} style={{ width: 170, flex: 'none' }} />} />
            </>}
            <Head>Proxy</Head>
            <div style={row}>
              <Field label="Kind" style={{ flex: '0 0 120px' }}><Select label="Kind of proxy" value={x.proxy.kind ?? ''} options={[['', 'None'], ...proxyKinds]} onChange={(kind) => up({ proxy: kind ? { ...x.proxy, kind } : {} })} /></Field>
              {x.proxy.kind && <>
                <Field label="Address" style={{ flex: '1 1 160px' }}><Text mono value={x.proxy.host ?? ''} onChange={(host) => up({ proxy: { ...x.proxy, host: host.trim() } })} /></Field>
                <Field label="Port" style={{ flex: '0 0 86px' }}><Text mono value={x.proxy.port ? String(x.proxy.port) : ''} placeholder={{ http: '8080', https: '443' }[x.proxy.kind] ?? '1080'} onChange={(p) => up({ proxy: { ...x.proxy, port: +p.replace(/\D/g, '') || undefined } })} /></Field>
                <Field label="User" style={{ flex: '1 1 100px' }}><Text mono value={x.proxy.username ?? ''} onChange={(username) => up({ proxy: { ...x.proxy, username } })} /></Field>
                {x.proxy.kind !== 'socks4' && x.proxy.username && <Field label="Password" style={{ flex: '1 1 100px' }}><Text type="password" value={secrets.proxy ?? ''} placeholder={has.proxy && secrets.proxy === undefined ? 'Saved' : ''} onChange={(proxy) => secret({ proxy })} /></Field>}
              </>}
            </div>
            {x.proxy.username && ['http', 'socks5'].includes(x.proxy.kind ?? '') && <span className="warn">This kind of proxy gets its password without encryption. HTTPS encrypts it, if the proxy offers that.</span>}
            <Head note="Some firewalls and devices drop connections that are idle.">Keep the connection open</Head>
            <div style={row}>
              <Field label="When it is idle" style={{ flex: '1 1 180px' }}><Select label="When it is idle" value={x.keepAlive.seconds ? String(x.keepAlive.seconds) : ''} options={[inherit, ['30', 'Send something every 30 s'], ['60', 'Every minute'], ['300', 'Every 5 minutes'], ['-1', 'Do nothing']]} onChange={(n) => up({ keepAlive: { ...x.keepAlive, seconds: +n || undefined } })} /></Field>
              {!files && <Field label="Send this, empty for a packet nobody sees" style={{ flex: '1 1 220px' }}><Text mono value={x.keepAlive.send ?? ''} onChange={(send) => up({ keepAlive: { ...x.keepAlive, send } })} /></Field>}
            </div>
            {x.protocol === 'telnet' && <Switch on={!!x.telnet.passive} onChange={(passive) => up({ telnet: { ...x.telnet, passive } })}>Wait until the server begins to negotiate</Switch>}
            {['telnets', 'ftps'].includes(x.protocol) && !policyOff.includes('oldEncryption') && <>
              <Switch on={!!x.telnet.legacyTls} onChange={(legacyTls) => up({ telnet: { ...x.telnet, legacyTls } })}>Allow obsolete TLS versions and ciphers for old equipment</Switch>
              <Switch on={!!x.telnet.noTlsAuth} onChange={(noTlsAuth) => up({ telnet: { ...x.telnet, noTlsAuth } })}>Accept any certificate</Switch>{x.telnet.noTlsAuth && <span className="warn">Then nobody checks that this is the right server.</span>}</>}
          </>}

          {now === 'terminal' && <>
            <div style={row}>
              <Field label="Terminal type" style={{ flex: '1 1 150px' }}><Select label="Terminal type" value={x.terminal.type ?? ''} options={[inherit, ...['xterm-256color', 'xterm', 'vt220', 'vt100', 'linux', 'ansi'].map((n): [string, string] => [n, n])]} onChange={(type) => term({ type })} /></Field>
              <Field label="Character set" style={{ flex: '1 1 150px' }}><Select label="Character set" value={x.terminal.encoding ?? ''} options={[inherit, ...charsets]} onChange={(encoding) => term({ encoding })} /></Field>
              <Field label="Lines kept" style={{ flex: '1 1 130px' }}><Select label="Lines kept" value={x.terminal.scrollback ? String(x.terminal.scrollback) : ''} options={[inherit, ...[2000, 10000, 20000, 50000, 200000].map((n): [string, string] => [String(n), n.toLocaleString()])]} onChange={(n) => term({ scrollback: +n || undefined })} /></Field>
            </div>
            <Head note="Old devices sometimes need other ones.">Keys</Head>
            <div style={row}>
              <Field label="Backspace sends" style={{ flex: '1 1 150px' }}><Select label="Backspace sends" value={x.terminal.backspace ?? ''} options={[inherit, ['del', 'Delete, 127'], ['bs', 'Ctrl+H, 8']]} onChange={(backspace) => term({ backspace })} /></Field>
              <Field label="Enter sends" style={{ flex: '1 1 150px' }}><Select label="Enter sends" value={x.terminal.enterSends ?? ''} options={[['', 'What fits'], ['cr', 'CR'], ['lf', 'LF'], ['crlf', 'CR LF']]} onChange={(enterSends) => term({ enterSends })} /></Field>
              <Field label="Show what is typed" style={{ flex: '1 1 150px' }}><Select label="Show what is typed" value={x.terminal.localEcho ?? ''} options={[['', 'When the server does not'], ['on', 'Always'], ['off', 'Never']]} onChange={(localEcho) => term({ localEcho })} /></Field>
              <Field label="LF also returns" style={{ flex: '1 1 130px' }}><Select label="LF also returns" value={x.terminal.implicitCr ?? ''} options={onOff} onChange={(implicitCr) => term({ implicitCr })} /></Field>
            </div>
            <Head note="Consoles lose characters when a text comes too fast.">Pasting and macros</Head>
            <Field label="Texts of several lines" style={{ maxWidth: 360 }}><Select label="Texts of several lines" value={x.terminal.pace || (pauses ? 'fixed' : '')} options={[['', 'As in the settings'], ['strict', 'Strict'], ['echo', 'Best effort'], ['fixed', 'With pauses'], ['fast', 'All at once']]} onChange={(pace) => term(pace === 'fixed' ? { pace } : { pace, lineDelayMs: undefined, charDelayMs: undefined, promptPattern: '' })} /></Field>
            {(x.terminal.pace || (pauses ? 'fixed' : '')) === 'fixed' && <div style={row}>
              <Field label="Pause after a line" style={{ flex: '1 1 130px' }}><Select label="Pause after a line" value={String(x.terminal.lineDelayMs ?? 0)} options={[0, 20, 50, 100, 250, 500, 1000].map((n) => [String(n), n ? `${n} ms` : 'None'])} onChange={(n) => term({ lineDelayMs: +n || undefined })} /></Field>
              <Field label="Pause after a character" style={{ flex: '1 1 130px' }}><Select label="Pause after a character" value={String(x.terminal.charDelayMs ?? 0)} options={[0, 1, 2, 5, 10, 25, 50].map((n) => [String(n), n ? `${n} ms` : 'None'])} onChange={(n) => term({ charDelayMs: +n || undefined })} /></Field>
              <Field label="Wait for this before the next line, a pattern" style={{ flex: '2 1 240px' }}><Text mono value={x.terminal.promptPattern ?? ''} placeholder="[>#] ?$" onChange={(promptPattern) => term({ promptPattern })} /></Field>
            </div>}
            <Head note="What you type into network devices. Linux and Windows keep their own.">Command history</Head>
            {policyOff.includes('commandHistory') ? <span className="g">The administrator of this computer has turned this off.</span> : <Field label="Keep the commands" style={{ maxWidth: 360 }}><Select label="Keep the commands" value={x.terminal.commands ?? ''} options={[inherit, ...(policyOff.includes('savedPasswords') ? keeps.filter(([k]) => k !== 'saved') : keeps)]} onChange={(commands) => term({ commands })} /></Field>}
          </>}

          {now === 'look' && <>
            {!files && <>
              <div style={row}>
                <Field label="Highlighting" style={{ flex: '1 1 220px' }}><Select label="Highlighting" value={x.highlight.mode === 'sets' ? (x.highlight.sets?.[0]?.id ?? '') : x.highlight.mode === 'off' ? 'off' : ''} options={[['', 'Recognize the device'], ['off', 'Off'], ...sets.map((s): [string, string] => [s.id, s.name])]} onChange={(v) => up({ highlight: v === '' ? {} : v === 'off' ? { mode: 'off' } : { mode: 'sets', sets: [{ id: v, level: 3 }] } })} /></Field>
                <Field label="Button bar" style={{ flex: '1 1 160px' }}><Select label="Button bar" value={x.buttonBar ?? ''} options={[['', 'Fits the device'], ...barOptions(cfg.bars ?? [])]} onChange={(buttonBar) => up({ buttonBar })} /></Field>
              </div>
              <div style={row}>
                <Field label="Font" style={{ flex: '1 1 220px' }}><FontPick value={x.terminal.fontFamily ?? ''} inherit={g.fontFamily || 'JetBrains Mono'} onChange={(fontFamily) => term({ fontFamily: fontFamily || undefined })} /></Field>
                <Field label="Size" style={{ flex: '0 0 150px' }}><Select label="Size" value={x.terminal.fontSize ? String(x.terminal.fontSize) : ''} options={[['', `As in the settings, ${g.fontSize ?? 13}`], ...[8, 9, 10, 11, 12, 13, 14, 15, 16, 18, 20, 24, 28].map((n): [string, string] => [String(n), String(n)])]} onChange={(n) => term({ fontSize: +n || undefined })} /></Field>
              </div>
            </>}
            <Head>Log</Head>
            <div style={row}>
              <Field label="Log to a file" style={{ flex: '1 1 130px' }}><Select label="Log to a file" value={x.logging.auto ?? ''} options={[inherit, ['on', 'Always'], ['off', 'Never by itself']]} onChange={(auto) => up({ logging: { ...x.logging, auto } })} /></Field>
              <Field label="Content" style={{ flex: '1 1 160px' }}><Select label="Content" value={x.logging.format ?? ''} options={[inherit, ['clean', 'Clean text'], ['raw', 'Everything, with control codes'], ['cast', 'Recording to play back']]} onChange={(format) => up({ logging: { ...x.logging, format } })} /></Field>
              <Field label="Time before every line" style={{ flex: '1 1 140px' }}><Select label="Time before every line" value={x.logging.timestamps ?? ''} options={onOff} onChange={(timestamps) => up({ logging: { ...x.logging, timestamps } })} /></Field>
            </div>
            <Field label="File, empty for the one in the settings"><Text mono value={x.logging.path ?? ''} placeholder={cfg.settings.logging.path} onChange={(path) => up({ logging: { ...x.logging, path } })} /></Field>
          </>}

          {now === 'steps' && <>
            <Head note={x.protocol === 'local' ? 'This shell asks before sending each step. Declining stops the remaining steps.' : 'Steps wait for output before sending a macro. Keep passwords out of these plain-text fields. Use templates only with the matching device.'}>Steps</Head>
            {x.protocol !== 'local' && <div style={row}>
              {([['Cisco IOS', 'terminal length 0'], ['Junos', 'set cli screen-length 0'], ['Huawei VRP', 'screen-length 0 temporary']] as const).map(([vendor, command]) =>
                <Btn key={vendor} label={vendor + " · " + command} onClick={() => up({ loginSteps: [...(x.loginSteps ?? []), { expect: '[>#] ?$', send: command + '\\r' }] })}>Add {vendor} paging step</Btn>)}
            </div>}
            {(x.loginSteps ?? []).map((p, i) => {
              const edit = (v: Partial<typeof p>) => up({ loginSteps: x.loginSteps!.map((y, k) => (k === i ? { ...y, ...v } : y)) });
              return <div key={i} style={{ display: 'flex', gap: 9, alignItems: 'flex-end' }}><Field label="Wait for, a pattern" style={{ flex: 1 }}><Text mono value={p.expect} onChange={(expect) => edit({ expect })} /></Field><Field label="Then send" style={{ flex: 1 }}><Text mono value={p.send} onChange={(send) => edit({ send })} /></Field><Btn style={{ height: 31 }} onClick={() => up({ loginSteps: x.loginSteps!.filter((_, k) => k !== i) })}>Remove</Btn></div>;
            })}
            <div><Btn icon="plus" onClick={() => up({ loginSteps: [...(x.loginSteps ?? []), { expect: '[>#$] ?$', send: x.protocol === 'local' ? '' : 'terminal length 0\\r' }] })}>Step</Btn></div>
            {isSSH && <>
              <Head>On the server</Head>
              <Field label="Run this in place of the shell"><Text mono value={x.ssh.command ?? ''} placeholder="tmux new -A -s main" onChange={(command) => ssh({ command })} /></Field>
              {(!x.ssh.command || x.ssh.command === 'tmux new -A -s main') && <Switch on={!!x.ssh.command} onChange={(on) => ssh({ command: on ? 'tmux new -A -s main' : '', noPty: on ? false : x.ssh.noPty })}>Create or reattach to tmux session “main” on this server</Switch>}
              <Several label="Environment variables, if the server accepts them" list={x.ssh.env ?? []} onChange={(l) => ssh({ env: l.length ? l : undefined })} placeholder="NAME=value" />
            </>}
          </>}
        </div>
      </div>
    </Modal>
  );
}
