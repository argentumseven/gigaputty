// The settings of a connection, with the folders that it fills and the logins that it provides.
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { api, type Connection, type ConnectionView, type Explored, type Fill, type Login } from '../api';
import { openURL } from '../bridge';
import { attempt, set, toast, useApp } from '../state';
import { Btn, Criticality, Field, Ic, IconBtn, Scale, Select, Switch, Text } from '../ui';
import { nameOf, ops, readFilter, sayFilter, writeFilter, type Condition } from './filter';
import { ago, grid, Head, Prod } from './parts';

export const kinds: Record<string, { name: string; about: string; sub: string; url: string }> = {
  ansible: { name: 'Ansible', about: 'Job templates of AWX or Automation Platform, or playbooks in a folder', sub: 'Playbooks and job templates, limited to your open sessions', url: 'https://awx.example.net' },
  terraform: { name: 'Terraform', about: 'Workspaces and plans of HCP Terraform or Enterprise, or a folder with a configuration', sub: 'Workspaces, plans and outputs', url: 'https://terraform.example.net' },
  netbox: { name: 'NetBox', about: 'Devices and virtual machines become sessions', sub: 'Sessions built from an inventory and kept up to date', url: 'https://netbox.example.net' },
  aws: { name: 'AWS', about: 'EC2 instances become sessions', sub: 'Sessions built from running instances and kept up to date', url: '' },
  proxmox: { name: 'Proxmox', about: 'Virtual machines and containers become sessions', sub: 'Sessions built from machines and kept up to date', url: 'https://pve-01.example.net:8006' },
  vault: { name: 'Vault', about: 'Passwords and signed SSH certificates when a session connects', sub: 'Credentials fetched at connect time, never written to disk', url: 'https://vault.example.net:8200' },
};
export const blankConnection = (kind: string, wsl: boolean): Connection => ({ id: '', kind, name: kinds[kind].name, url: '', on: kind === 'ansible' && wsl ? 'wsl' : '', refreshMin: 0 });

type Up = (p: Partial<Connection>) => void;
const wide = { flex: '1 1 210px' } as const;
const row = { display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end' } as const;
/** Ways to reach a tool: over the network, or through its program. */
const ways: Record<string, [server: string, tool: string]> = { ansible: ['A controller', 'Command line'], terraform: ['A server', 'Command line'], aws: ['An access key', 'The aws program'] };

function Fields({ x, up, way, setWay, secret, setSecret, stored, refresh }: { refresh?: ReactNode; x: Connection; up: Up; way: string; setWay: (w: string) => void; secret: string | null; setSecret: (v: string) => void; stored: boolean }) {
  const s = useApp((y) => y);
  const T = (key: keyof Connection, label: string, more: { mono?: boolean; hint?: string; style?: object } = {}) => (
    <Field label={label} style={more.style ?? wide}><Text mono={more.mono ?? true} value={String(x[key] ?? '')} placeholder={more.hint} onChange={(v) => up({ [key]: v })} /></Field>
  );
  const hidden = (label: string) => <Field label={label} style={wide}><Text type="password" value={secret ?? ''} placeholder={stored && secret === null ? 'In the vault' : 'Asked when needed'} onChange={setSecret} /></Field>;
  const on = (
    <Field label="Runs on" style={wide}><Select value={x.on ?? ''} options={[['', 'This computer'], ...(s.automation?.wsl || x.on === 'wsl' ? [['wsl', 'Linux on this computer'] as [string, string]] : []), ...(s.cfg.sessions ?? []).filter((y) => y.protocol === 'ssh').map((y): [string, string] => [y.id, [y.folder, y.name].filter(Boolean).join('/')])]} onChange={(v) => up({ on: v })} /></Field>
  );
  const k = x.kind;
  const tool = way === 'tool';
  return (
    <div style={{ padding: '13px 14px', display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={row}>
        {T('name', 'Name', { mono: false, style: { flex: '1 1 150px' } })}
        {ways[k] && <Field label="Works through" style={{ flex: '0 1 180px' }}><Select value={way} options={[['server', ways[k][0]], ['tool', ways[k][1]]]} onChange={setWay} /></Field>}
        {!tool && k !== 'aws' && T('url', 'Address', { hint: kinds[k].url, style: { flex: '2 1 260px' } })}
        {tool && on}
      </div>
      {!tool && <div style={row}>
        {k === 'ansible' && <>{T('username', 'User name, empty for a token')}{hidden(x.username ? 'Password' : 'Token')}</>}
        {k === 'terraform' && <>{T('org', 'Organization', { hint: 'example-net' })}{hidden('Token')}</>}
        {k === 'netbox' && hidden('Token, read only is enough')}
        {k === 'proxmox' && <>{T('username', 'Token ID', { hint: 'user@pam!name' })}{hidden('Secret')}</>}
        {k === 'aws' && <>{T('username', 'Access key ID')}{hidden('Secret access key')}{T('regions', 'Regions', { hint: 'eu-central-1, us-east-1' })}</>}
        {k === 'vault' && <>
          <Field label="Signs in with" style={{ flex: '0 1 170px' }}><Select value={x.method ?? ''} options={[['', 'A token'], ['userpass', 'Name and password'], ['ldap', 'LDAP']]} onChange={(method) => up({ method, username: method ? x.username : '' })} /></Field>
          {x.method && T('username', 'User name')}
          {hidden(x.method ? 'Password' : 'Token')}
          {T('namespace', 'Namespace, optional')}
        </>}
        {refresh}
      </div>}
      {tool && <div style={row}>
        {k === 'ansible' && <>{T('dir', 'Folder with the playbooks', { hint: '~/ansible' })}{T('inventory', 'Inventory, optional', { hint: 'inventory/hosts.yml' })}{T('tool', 'Folder of the programs, optional', { hint: '~/venv/bin' })}</>}
        {k === 'terraform' && <>{T('dir', 'Folder with the configuration', { hint: '~/infra' })}{T('tool', 'Program', { hint: 'terraform' })}</>}
        {k === 'aws' && <>{T('profile', 'Profile, optional', { hint: 'default' })}{T('regions', 'Regions', { hint: 'eu-central-1, us-east-1' })}{T('tool', 'Program', { hint: 'aws' })}</>}
        {refresh}
      </div>}
    </div>
  );
}

// ---- folders

const addresses: Record<string, [string, string][]> = {
  netbox: [['', 'Primary address'], ['ipv4', 'Primary IPv4'], ['ipv6', 'Primary IPv6'], ['console', 'Out-of-band address'], ['name', 'Name']],
  aws: [['', 'Public, or else private'], ['private', 'Private address'], ['public', 'Public address'], ['ipv6', 'IPv6'], ['name', 'DNS name']],
};
const four = '1.2fr 1.5fr 84px 1fr 26px';

function Folders({ x, up, id, known }: { x: Connection; up: Up; id: string; known: number[] }) {
  const s = useApp((y) => y);
  const [open, setOpen] = useState(-1);
  const [e, setE] = useState<Explored | null>(null);
  const [state, setState] = useState('');
  const fills = x.fills ?? [];
  const wanted = fills.map((f) => f.filter).join('\n');
  const look = (fresh: boolean) => {
    if (fresh) setState('Reading the list of devices…');
    return api.Explore(id, fills, fresh).then((r) => (setE(r), setState('')), (err: Error) => setState(err.message));
  };
  useEffect(() => {
    // Previewing a live inventory is an explicit action. Once loaded, update
    // the matches while editing its filters.
    if (!e) return;
    const t = window.setTimeout(() => void look(false), 250);
    return () => window.clearTimeout(t);
  }, [id, wanted]);
  const edit = (i: number, p: Partial<Fill>) => up({ fills: fills.map((f, k) => (k === i ? { ...f, ...p } : f)) });
  const move = (i: number, by: number) => {
    const l = [...fills];
    l.splice(i + by, 0, l.splice(i, 1)[0]);
    (up({ fills: l }), setOpen(i + by));
  };
  const look2 = (f: Fill) => [f.ruleSet ? s.rules.sets?.find((r) => r.id === f.ruleSet)?.name ?? f.ruleSet : 'Recognized', f.buttonBar && s.cfg.bars?.find((b) => b.id === f.buttonBar)?.name].filter(Boolean).join(', ');
  return (
    <section className="tile" aria-label="Folders" style={{ flex: 1, display: 'block', overflow: 'auto' }}>
      <div className="g" style={{ ...grid(four), padding: '9px 14px', borderBottom: '1px solid var(--line)' }}><span>Folder</span><span>Filled with devices where</span><span>Sessions</span><span>Rules and buttons</span></div>
      {fills.map((f, i) => (
        <div key={i} style={{ borderBottom: '1px solid var(--line)' }}>
          <button type="button" aria-expanded={open === i} className="row" onClick={() => setOpen(open === i ? -1 : i)} style={{ ...grid(four), width: '100%', padding: '9px 14px' }}>
            <span style={{ display: 'flex', gap: 8, alignItems: 'center', minWidth: 0 }}><Ic n="folder" s={14} /><span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{f.folder || 'New folder'}</span>{f.production && <Prod />}{!!f.criticality && <Criticality n={f.criticality} />}</span>
            <span>{sayFilter(f.filter, i === 0)}</span><span>{e?.counts?.[i] ?? known[i] ?? ''}</span><span>{look2(f)}</span><Ic n={open === i ? 'chev' : 'chevr'} s={12} />
          </button>
          {open === i && <FillEditor kind={x.kind} f={f} e={e} samples={e?.samples?.[i] ?? []} edit={(p) => edit(i, p)}>
            {i > 0 && <Btn onClick={() => move(i, -1)}>Earlier</Btn>}
            {i < fills.length - 1 && <Btn onClick={() => move(i, 1)}>Later</Btn>}
            <Btn onClick={() => (up({ fills: fills.filter((_, k) => k !== i) }), setOpen(-1))}>Remove</Btn>
          </FillEditor>}
        </div>
      ))}
      <div style={{ padding: '12px 14px', display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
        <Btn icon="plus" onClick={() => (up({ fills: [...fills, { folder: x.name, filter: '' }] }), setOpen(fills.length))}>Folder</Btn>
        <span className="g" style={{ flex: '1 1 300px' }}>{fills.length > 1 ? 'A device goes into the first folder that fits. ' : ''}Generated folders are read only. Your notes and overrides on a session survive a refresh.</span>
        {state && <span className={state.endsWith('…') ? 'g' : 'warn'} role="status">{state}</span>}
        {e && <span className="g">{e.total} devices</span>}
        <Btn icon="again" disabled={state.endsWith('…')} onClick={() => void look(true)}>{e ? 'Reload preview' : 'Preview live inventory'}</Btn>
      </div>
    </section>
  );
}

function FillEditor({ kind, f, e, samples, edit, children }: { kind: string; f: Fill; e: Explored | null; samples: string[]; edit: (p: Partial<Fill>) => void; children: ReactNode }) {
  const s = useApp((x) => x);
  // Unfinished conditions exist only here.
  const [list, setList] = useState<Condition[]>(() => readFilter(f.filter));
  const change = (l: Condition[]) => (setList(l), edit({ filter: writeFilter(l) }));
  const at = (i: number, p: Partial<Condition>) => change(list.map((c, k) => (k === i ? { ...c, ...p } : c)));
  const names = (e?.attributes ?? []).map((a) => a.name);
  const ssm = f.protocol === 'ssm';
  return (
    <div style={{ padding: '4px 14px 14px', display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
        {list.map((c, i) => (
          <div key={i} style={{ display: 'flex', gap: 7, alignItems: 'center' }}>
            <Select label="Attribute" value={c.key} options={[...(names.includes(c.key) ? [] : [[c.key, nameOf(c.key)] as [string, string]]), ...names.map((n): [string, string] => [n, nameOf(n)])]} onChange={(key) => at(i, { key, value: '' })} style={{ width: 180 }} />
            <Select label="Comparison" value={c.op} options={ops} onChange={(op) => at(i, { op })} style={{ width: 140 }} />
            <Text label="Value" mono value={c.value} list={`values-${i}`} placeholder="Several with | between them" onChange={(value) => at(i, { value: value.replace(/,/g, '') })} style={{ flex: 1, maxWidth: 380 }} />
            <datalist id={`values-${i}`}>{e?.attributes?.find((a) => a.name === c.key)?.values?.map((v) => <option key={v} value={v} />)}</datalist>
            <IconBtn icon="x" size={24} label="Remove the condition" onClick={() => change(list.filter((_, k) => k !== i))} />
          </div>
        ))}
        <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
          <Btn icon="plus" onClick={() => change([...list, { key: names.includes('role') ? 'role' : names[0] ?? 'name', op: '=', value: '' }])}>Condition</Btn>
          <span className="g">{samples.length ? `Finds ${samples.join(', ')}${samples.length === 5 ? ' …' : ''}` : e ? 'Finds nothing yet' : ''}</span>
        </div>
      </div>
      <div style={row}>
        <Field label="Folder" style={wide}><Text value={f.folder} onChange={(folder) => edit({ folder })} /></Field>
        <Field label="Protocol" style={{ flex: '0 1 170px' }}><Select value={f.protocol ?? ''} options={[['', 'SSH'], ['telnet', 'Telnet'], ['telnets', 'Telnet over TLS'], ['sftp', 'SFTP, files only'], ...(kind === 'aws' ? [['ssm', 'Session Manager'] as [string, string]] : [])]} onChange={(protocol) => edit({ protocol, port: undefined })} /></Field>
        {!ssm && <>
          <Field label="Address" style={{ flex: '0 1 190px' }}><Select value={f.address ?? ''} options={addresses[kind] ?? [['', 'Its address'], ['name', 'Name']]} onChange={(address) => edit({ address })} /></Field>
          <Field label="Port" style={{ flex: '0 0 76px' }}><Text mono value={f.port ? String(f.port) : ''} placeholder="Usual" onChange={(v) => edit({ port: +v.replace(/\D/g, '') || undefined })} /></Field>
        </>}
      </div>
      <div style={row}>
        {!ssm && <>
          {(s.cfg.credentials?.length ?? 0) > 0 && <Field label="Login" style={wide}><Select value={f.credentialId ?? ''} options={[['', 'Asked, or from a vault rule'], ...s.cfg.credentials!.map((c): [string, string] => [c.id, `${c.name}, ${c.username}`])]} onChange={(id) => edit({ credentialId: id || undefined })} /></Field>}
          {!f.credentialId && <Field label="User name" style={{ flex: '1 1 130px' }}><Text mono value={f.username ?? ''} onChange={(username) => edit({ username })} /></Field>}
        </>}
        <Field label="Highlighting" style={wide}><Select value={f.ruleSet ?? ''} options={[['', 'Recognize the device'], ...(s.rules.sets ?? []).map((r): [string, string] => [r.id, r.name])]} onChange={(ruleSet) => edit({ ruleSet })} /></Field>
        <Field label="Button bar" style={{ flex: '1 1 150px' }}><Select value={f.buttonBar ?? ''} options={[['', 'Fits the device'], ...(s.cfg.bars ?? []).map((b): [string, string] => [b.id, b.name])]} onChange={(buttonBar) => edit({ buttonBar })} /></Field>
      </div>
      <Scale value={f.criticality ?? 0} onChange={(n) => edit({ criticality: n || undefined })} />
      <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}><Switch on={!!f.production} onChange={(production) => edit({ production })}>Production</Switch><span style={{ flex: 1 }} />{children}</div>
    </div>
  );
}

// ---- logins from a vault server

const keep: [string, string][] = [['0', 'Fetched each time'], ['60', 'Kept for an hour'], ['480', 'Kept for 8 hours'], ['1440', 'Asked once per day']];
const rules = '1fr 1.2fr 1.3fr 1fr 26px';

function Logins({ x, up, id }: { x: Connection; up: Up; id: string }) {
  const folders = useApp((s) => s.cfg.folders) ?? [];
  const [open, setOpen] = useState(-1);
  const [tried, setTried] = useState<[number, string, boolean] | null>(null);
  const list = x.logins ?? [];
  const edit = (i: number, p: Partial<Login>) => (setTried(null), up({ logins: list.map((l, k) => (k === i ? { ...l, ...p } : l)) }));
  const test = (i: number) => {
    setTried([i, 'Asking…', true]);
    void api.TryLogin(id, list[i]).then((t) => setTried([i, t, true]), (e: Error) => setTried([i, e.message, false]));
  };
  return (
    <section className="tile" aria-label="Rules" style={{ flex: 1, display: 'block', overflow: 'auto' }}>
      <div className="g" style={{ ...grid(rules), padding: '9px 14px', borderBottom: '1px solid var(--line)' }}><span>Sessions in</span><span>Sign in with</span><span>From</span><span>For how long</span></div>
      {list.map((l, i) => (
        <div key={i} style={{ borderBottom: '1px solid var(--line)' }}>
          <button type="button" aria-expanded={open === i} className="row" onClick={() => setOpen(open === i ? -1 : i)} style={{ ...grid(rules), width: '100%', padding: '9px 14px' }}>
            <strong style={{ fontWeight: 600 }}>{l.folder || 'All folders'}</strong><span>{l.kind === 'certificate' ? 'Signed SSH certificate' : 'Password'}</span><span className="m" style={{ fontSize: 12.5, overflowWrap: 'anywhere' }}>{l.path}</span>
            <span className="g">{l.kind === 'certificate' ? (l.valid ? `Valid for ${l.valid}` : 'As the server decides') : keep.find(([k]) => +k === (l.keepMin ?? 0))?.[1] ?? `Kept for ${l.keepMin} minutes`}</span><Ic n={open === i ? 'chev' : 'chevr'} s={12} />
          </button>
          {open === i && (
            <div style={{ padding: '4px 14px 14px', display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={row}>
                <Field label="Folder, with everything below it" style={wide}><Text value={l.folder} list="login-folders" placeholder="All folders" onChange={(folder) => edit(i, { folder })} /><datalist id="login-folders">{folders.map((f) => <option key={f} value={f} />)}</datalist></Field>
                <Field label="Sign in with" style={{ flex: '0 1 210px' }}><Select value={l.kind} options={[['password', 'Password'], ['certificate', 'Signed SSH certificate']]} onChange={(kind) => edit(i, { kind })} /></Field>
                <Field label="Path" style={{ flex: '2 1 240px' }}><Text mono value={l.path} placeholder={l.kind === 'certificate' ? 'ssh/sign/ops' : 'kv/network/tacacs'} onChange={(path) => edit(i, { path })} /></Field>
              </div>
              <div style={row}>
                {l.kind === 'password' && <Field label="Field with the password" style={wide}><Text mono value={l.field ?? ''} placeholder="password" onChange={(field) => edit(i, { field })} /></Field>}
                <Field label="User name" style={wide}><Text mono value={l.username ?? ''} placeholder={l.kind === 'certificate' ? 'The one of the session' : 'From there, or the one of the session'} onChange={(username) => edit(i, { username })} /></Field>
                {l.kind === 'password' ? <Field label="For how long" style={{ flex: '0 1 190px' }}><Select value={String(l.keepMin ?? 0)} options={keep} onChange={(v) => edit(i, { keepMin: +v })} /></Field>
                  : <Field label="Valid for" style={{ flex: '0 1 190px' }}><Text mono value={l.valid ?? ''} placeholder="As the server decides" onChange={(valid) => edit(i, { valid })} /></Field>}
              </div>
              <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
                <Btn disabled={!id || !l.path} onClick={() => test(i)}>Try it</Btn>
                <span className={tried?.[0] === i && !tried[2] ? 'warn' : 'g'} role="status" style={{ flex: 1 }}>{tried?.[0] === i ? tried[1] : id ? '' : 'Save the connection to try it.'}</span>
                <Btn onClick={() => (up({ logins: list.filter((_, k) => k !== i) }), setOpen(-1))}>Remove</Btn>
              </div>
            </div>
          )}
        </div>
      ))}
      <div style={{ padding: '12px 14px', display: 'flex', gap: 10, alignItems: 'center' }}>
        <Btn icon="plus" onClick={() => (up({ logins: [...list, { folder: '', kind: 'password', path: '' }] }), setOpen(list.length))}>Rule</Btn>
        <span className="g">The rule of the closest folder counts. A login chosen in a session comes first.</span>
      </div>
    </section>
  );
}

// ---- the page

const refreshes: [string, string][] = [['0', 'By hand'], ['15', 'Every 15 minutes'], ['60', 'Every hour'], ['360', 'Every 6 hours'], ['1440', 'Every day']];

/** Edits a connection. show says which of its parts. */
export function ConnectionPage({ c, view, show, tabs, dirty, onSaved }: { c: Connection; view?: ConnectionView; show: 'all' | 'settings' | 'folders'; tabs?: ReactNode; dirty: (v: boolean) => void; onSaved: (id: string) => void }) {
  const kind = kinds[c.kind];
  const [x, setX] = useState<Connection>(() => structuredClone(c));
  const [way, setWay] = useState(() => (c.id && ways[c.kind] && (c.kind === 'aws' ? !c.username : !c.url) ? 'tool' : 'server'));
  const [secret, setSecret] = useState<string | null>(null);
  const [changed, setChanged] = useState(false);
  const [busy, setBusy] = useState('');
  const alive = useRef(true);
  useEffect(() => ((alive.current = true), () => ((alive.current = false), dirty(false))), []);
  const mark = () => (setChanged(true), dirty(true));
  const up: Up = (p) => (setX((o) => ({ ...o, ...p })), mark());
  const inventory = c.kind !== 'vault';
  const fields = show !== 'folders';
  const folders = inventory && show !== 'settings';
  const reload = async (id: string) => {
    setBusy('Refreshing…');
    const n = await attempt(api.Refresh(id));
    if (alive.current) setBusy('');
    if (n !== undefined) toast(`${x.name}: ${n} ${n === 1 ? 'session' : 'sessions'}`);
  };
  const save = async () => {
    const { ...y } = x;
    if (way === 'tool') Object.assign(y, { url: '', username: '' });
    else Object.assign(y, { on: '', dir: '', ...(c.kind !== 'aws' && { tool: '' }), profile: '' });
    const s = await attempt(api.SaveConnection(y, way === 'tool' ? null : secret));
    if (!s) return;
    (setX(structuredClone(s)), setSecret(null), setChanged(false), dirty(false));
    if (fields) {
      setBusy('Connecting…');
      const text = await api.CheckConnection(s.id, false).catch(() => undefined); // the header tells why
      if (alive.current) setBusy('');
      if (text !== undefined) toast(`${s.name}: ${text}`);
      else return onSaved(s.id);
    }
    if (inventory && (s.fills?.length || view?.found)) await reload(s.id);
    onSaved(s.id);
  };
  const refresh = <Field label="Refresh" style={{ flex: '0 0 170px' }}><Select value={String(x.refreshMin ?? 0)} options={refreshes} onChange={(v) => up({ refreshMin: +v })} /></Field>;
  const status = useMemo(() => {
    if (busy) return busy;
    if (view?.health.state === 'failed') return <span className="warn">{view.health.text}</span>;
    const parts = [view?.health.text || kind.sub, folders && ago(view?.looked) && `refreshed ${ago(view?.looked)}`].filter(Boolean);
    return parts.join(', ');
  }, [busy, view]);
  return (
    <form onSubmit={(e) => (e.preventDefault(), changed && void save())} style={{ display: 'contents' }}>
      <section className="tile" style={{ flex: 'none' }}>
        <Head title={x.name || kind.name} sub={status}>
          {tabs}
          {c.url && <Btn onClick={() => openURL(c.url!)}>Open in browser</Btn>}
          {c.id && show !== 'folders' && <Btn onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${c.name}?`, text: view?.found ? `The ${view.found} sessions in its folders go with it.` : 'Its token is removed too.', ok: 'Delete', danger: true, run: () => void attempt(api.DeleteConnection(c.id).then(() => onSaved(''))) } })}>Delete</Btn>}
          {c.id && fields && <Btn disabled={!!busy || changed} onClick={async () => {
            setBusy('Checking…');
            const text = await attempt(api.CheckConnection(c.id, false));
            if (alive.current) setBusy('');
            if (text) toast(text);
          }}>Check connection</Btn>}
          {c.id && folders && <Btn disabled={!!busy || changed || !c.fills?.length} onClick={() => void reload(c.id)}>Refresh now</Btn>}
          <Btn pri type="submit" disabled={!!busy || (!changed && !!c.id)}>{!c.id ? 'Connect' : fields ? 'Save and test' : 'Save and refresh'}</Btn>
        </Head>
        {fields && <Fields x={x} up={up} way={way} setWay={(w) => (setWay(w), mark())} secret={secret} setSecret={(v) => (setSecret(v), mark())} stored={!!view?.secret} refresh={folders && refresh} />}
        {folders && !fields && <div style={{ ...row, padding: '13px 14px' }}>{refresh}</div>}
      </section>
      {folders && (c.id ? <Folders x={x} up={up} id={c.id} known={view?.counts ?? []} /> : <section className="tile" style={{ flex: 1, padding: '13px 14px' }}><span className="g">Once it is connected, you choose here which devices go into which folder.</span></section>)}
      {!inventory && show !== 'folders' && <Logins x={x} up={up} id={c.id} />}
    </form>
  );
}
