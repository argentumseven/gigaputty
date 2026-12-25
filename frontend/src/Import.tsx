import { useEffect, useState, type ReactNode } from 'react';
import { api, type Button, type ProxyOptions, type Result, type Session, type Theme } from './api';
import { newId } from './layout';
import { attempt, get, set, toast, useApp } from './state';
import { plainOf, themeVars, type CustomTheme } from './themes';
import { Btn, Field, Modal, Select, Switch, Text } from './ui';

type Source = [id: string, name: string, text: string, pick: '' | 'file' | 'dir'];
const sources: Source[] = [
  ['putty', 'PuTTY', 'Sessions, host keys and colors that PuTTY stored on this computer.', ''],
  ['reg', 'PuTTY, exported', 'A .reg file from another computer.', 'file'],
  ['ini', 'Configuration folder', 'The settings folder of a terminal that keeps one .ini file per session. Takes sessions, jump hosts, tunnels, buttons, colors, highlighting sets and host keys.', 'dir'],
  ['xml', 'Exported settings', 'The .xml file such a terminal writes when it exports its settings.', 'file'],
  ['openssh', 'OpenSSH', 'The hosts in ~/.ssh/config.', ''],
  ['csv', 'Table', 'A .csv file with the columns name, host, port, username, folder and protocol.', 'file'],
];

const themeName = (t: Theme) => `Colors of ${t.name}`;

/** Stored terminal colors as a window theme. They go to the dark or the light side, whichever they fit. */
export function themeFrom(t: Theme, base: string): CustomTheme {
  const c = t.colors ?? {};
  const [r, g, b] = [1, 3, 5].map((i) => parseInt((c.term ?? '#000000').slice(i, i + 2), 16));
  const light = 0.299 * r + 0.587 * g + 0.114 * b > 140;
  const from = themeVars[base] ? base : 'faceplate';
  const plain = plainOf(from).colors;
  return { id: newId(), name: themeName(t), from, shape: {}, colors: Object.fromEntries(Object.entries(c).map(([k, v]) => [k, light ? [plain[k][0], v] : [v, plain[k][1]]])) };
}

/** Answers the prompts of a device that has no login of its own, as Telnet and serial lines. */
export const loginSteps = [
  { expect: String.raw`(?i)(user ?name|login|user): *$`, send: String.raw`{{username}}\r`, timeoutSec: 15, optional: true },
  { expect: String.raw`(?i)pass(word|code): *$`, send: String.raw`{{password}}\r`, timeoutSec: 30 },
];

export const proxyKinds: [string, string][] = [['socks5', 'SOCKS 5'], ['socks4', 'SOCKS 4'], ['http', 'HTTP'], ['https', 'HTTPS']];
const same = (a: Button[], b: Button[]) => a.length === b.length && a.every((x, i) => x.label === b[i].label && x.value === b[i].value);

const box = { border: '1px solid var(--line)', borderRadius: 'min(var(--r),7px)', flex: 'none' } as const;
const row = { display: 'flex', gap: 10, alignItems: 'center', padding: '5px 10px', borderTop: '1px solid var(--line)' } as const;
const cut = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } as const;

export function ImportDialog() {
  const [r, setR] = useState<Result | null>(null);
  const [off, setOff] = useState<Set<string>>(new Set());
  const [folder, setFolder] = useState('');
  const [found, setFound] = useState<string[]>([]);
  const [proxies, setProxies] = useState<Record<string, ProxyOptions>>({});
  const [login, setLogin] = useState(false);
  const [as, setAs] = useState('');
  const [user, setUser] = useState('');
  const cfg = useApp((s) => s.cfg);
  useEffect(() => void api.ImportFolders().then((l) => setFound(l ?? [])).catch(() => {}), []);
  const close = () => set({ dialog: null });
  const show = async (id: string, path: string) => {
    const x = await attempt(api.ImportSessions(id, path));
    if (!x) return;
    // What an earlier import has brought is left out, unless it is wanted again.
    const known = Object.keys(x.known ?? {}).map((k) => k.replace(/^file:/, ''));
    const bars = (x.bars ?? []).flatMap((b, i) => cfg.bars?.some((c) => c.name === b.name && same(c.buttons ?? [], b.buttons ?? [])) ? (b.buttons ?? []).map((_, k) => `b${i}.${k}`) : []);
    const looks = (x.themes ?? []).flatMap((t, i) => (get().look.custom.some((c) => c.name === themeName(t)) ? [`t${i}`] : []));
    setR(x); setOff(new Set([...known, ...bars, ...looks])); setProxies({}); setLogin(false);
  };
  const read = async ([id, name, , pick]: Source) => {
    const path = pick === 'file' ? (await attempt(api.PickFiles(name, false)))?.[0] : pick === 'dir' ? await attempt(api.PickDir(name)) : '';
    if (!pick || path) await show(id, path ?? '');
  };
  if (!r) return (
    <Modal width={680} title="Import" onClose={close} foot={<Btn onClick={close}>Cancel</Btn>}>
      {found.map((f) => <button type="button" key={f} className="btn" onClick={() => void show('ini', f)} style={{ height: 'auto', padding: '10px 13px', gap: 12, textAlign: 'left', borderColor: 'var(--acc)' }}><strong style={{ fontWeight: 600, width: 150, flex: 'none' }}>On this computer</strong><span className="g m" style={{ whiteSpace: 'normal', overflowWrap: 'anywhere', fontSize: 12.5 }}>{f}</span></button>)}
      {sources.map((x) => <button type="button" key={x[0]} className="btn" onClick={() => void read(x)} style={{ height: 'auto', padding: '10px 13px', gap: 12, textAlign: 'left' }}><strong style={{ fontWeight: 600, width: 150, flex: 'none' }}>{x[1]}</strong><span className="g" style={{ whiteSpace: 'normal' }}>{x[2]}</span></button>)}
      <span className="g">You see what was found before anything is added. Saved passwords are not read, enter them when you connect.</span>
    </Modal>
  );

  const flip = (ids: string[], on: boolean) => {
    const n = new Set(off);
    for (const id of ids) on ? n.delete(id) : n.add(id);
    setOff(n);
  };
  const Check = (ids: string[], label: ReactNode, key?: string) => (
    <input key={key} type="checkbox" aria-label={typeof label === 'string' ? label : undefined} checked={ids.some((i) => !off.has(i))} ref={(e) => void (e && (e.indeterminate = ids.some((i) => off.has(i)) && ids.some((i) => !off.has(i))))} onChange={(e) => flip(ids, e.target.checked)} style={{ width: 15, height: 15, flex: 'none', accentColor: 'var(--acc)' }} />
  );
  /** One kind of thing, folded unless it needs a look. */
  const Group = (name: string, ids: string[], rows: ReactNode[], open = false) =>
    ids.length > 0 && (
      <details key={name} open={open} style={box}>
        <summary style={{ display: 'flex', gap: 10, alignItems: 'center', padding: '8px 10px', cursor: 'pointer' }}>
          {Check(ids, `All ${name.toLowerCase()}`)}
          <strong style={{ fontWeight: 600, flex: 1 }}>{name}</strong>
          <span className="g">{ids.filter((i) => !off.has(i)).length} of {ids.length}</span>
        </summary>
        <div style={{ maxHeight: 230, overflow: 'auto' }}>{rows}</div>
      </details>
    );
  const sessions = r.sessions ?? [];
  const bars = r.bars ?? [];
  const rules = r.rules ?? [];
  const hosts = r.hosts ?? [];
  const themes = r.themes ?? [];
  const there = (id: string) => !!r.known?.[id];
  const logins = sessions.filter((x) => r.logins?.includes(x.id) && !off.has(x.id));
  const nameless = logins.filter((x) => !x.username).length;
  const names = new Map(sessions.map((s) => [s.id, s.name]));
  const every = [...sessions.map((x) => x.id), ...bars.flatMap((b, i) => (b.buttons ?? []).map((_, k) => `b${i}.${k}`)), ...rules.map((x) => x.path), ...hosts.map((x) => x.line), ...themes.map((_, i) => `t${i}`)];
  const chosen = every.filter((x) => !off.has(x)).length;

  const swap = () => setR({ ...r, bars: bars.map((b) => ({ ...b, buttons: (b.buttons ?? []).map((x) => ({ ...x, label: x.value, value: x.label })) })) });
  const add = async () => {
    const through = new Map((r.proxies ?? []).flatMap((p) => (proxies[p.name]?.host ? (p.sessions ?? []).map((id) => [id, { kind: 'socks5', ...proxies[p.name] }] as const) : [])));
    const ready = (x: Session): Session => ({
      ...x, ...(through.has(x.id) && { proxy: through.get(x.id)! }),
      ...(login && logins.includes(x) && (as ? { loginSteps, credentialId: as } : { loginSteps: loginSteps.slice(x.username || user.trim() ? 0 : 1), username: x.username || user.trim() || undefined })),
    });
    const list: Result = {
      ...r, sessions: sessions.map(ready),
      bars: bars.map((b, i) => ({ ...b, buttons: (b.buttons ?? []).filter((_, k) => !off.has(`b${i}.${k}`)) })).filter((b) => b.buttons.length),
      rules: rules.filter((x) => !off.has(x.path)), hosts: hosts.filter((x) => !off.has(x.line)), themes: [],
    };
    // What went well stays, so that the window closes even when a part failed.
    const all = await attempt(api.AddImport(list, sessions.filter((x) => off.has(x.id)).map((x) => x.id), folder).then(() => true));
    const looks = themes.filter((_, i) => !off.has(`t${i}`)).map((t) => themeFrom(t, get().look.theme));
    if (looks.length) set((s) => ({ look: { ...s.look, custom: [...s.look.custom, ...looks] } }));
    if (all) toast(`Imported.${looks.length ? ' The colors are under Window theme.' : ''}`);
    close();
  };

  return (
    <Modal width={720} title="Import" onClose={close} onSubmit={() => void add()} foot={<><Btn onClick={() => setR(null)}>Back</Btn><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" disabled={!chosen}>Import {chosen || ''}</Btn></>}>
      {!every.length && <span className="g">Nothing was found there.</span>}
      {every.length > 0 && !chosen && <span className="g">Everything found there is already here. Tick what you want to add once more.</span>}
      {sessions.length > 0 && <Field label="Put the sessions into the folder, empty for the top"><Text value={folder} onChange={setFolder} /></Field>}
      {Group('Sessions', sessions.map((x) => x.id), sessions.map((x) => (
        <label key={x.id} style={row}>
          {Check([x.id], x.name)}
          <span style={{ ...cut, flex: '0 0 190px' }}>{x.name}</span>
          <span className="g" style={{ ...cut, flex: 1 }}>{x.protocol} {[x.username, x.host || x.serial.device].filter(Boolean).join('@')}{x.port ? `:${x.port}` : ''}{x.ssh.jump?.length ? ` through ${x.ssh.jump.map((j) => names.get(j) ?? j).join(', ')}` : ''}{x.ssh.forwards?.length ? `, ${x.ssh.forwards.length} ${x.ssh.forwards.length === 1 ? 'tunnel' : 'tunnels'}` : ''}</span>
          <span className="g" style={{ ...cut, flex: '0 0 130px' }}>{there(x.id) ? 'already here' : x.folder}</span>
        </label>
      )), true)}
      {(r.proxies ?? []).filter((p) => p.sessions?.some((id) => !off.has(id))).map((p) => {
        const v = proxies[p.name] ?? {};
        const up = (n: ProxyOptions) => setProxies({ ...proxies, [p.name]: { ...v, ...n } });
        const n = p.sessions?.length ?? 0;
        return <section key={p.name} aria-label={`Proxy ${p.name}`} style={{ ...box, padding: 10, display: 'flex', flexDirection: 'column', gap: 8 }}>
          <span><strong style={{ fontWeight: 600 }}>Proxy {p.name}</strong> <span className="g">is used by {n} {n === 1 ? 'session' : 'sessions'}. Only its name was found, so enter it once here or later in each session.</span></span>
          <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
            <Field label="Kind" style={{ flex: '0 0 110px' }}><Select value={v.kind ?? 'socks5'} options={proxyKinds} onChange={(kind) => up({ kind })} /></Field>
            <Field label="Address" style={{ flex: '1 1 180px' }}><Text mono value={v.host ?? ''} onChange={(host) => up({ host: host.trim() })} /></Field>
            <Field label="Port" style={{ flex: '0 0 80px' }}><Text mono value={v.port ? String(v.port) : ''} placeholder={{ http: '8080', https: '443' }[v.kind ?? ''] ?? '1080'} onChange={(t) => up({ port: +t.replace(/\D/g, '') || undefined })} /></Field>
            <Field label="User name, if any" style={{ flex: '1 1 130px' }}><Text mono value={v.username ?? ''} onChange={(username) => up({ username })} /></Field>
          </div>
        </section>;
      })}
      {logins.length > 0 && <section aria-label="Steps after login" style={{ ...box, padding: 10, display: 'flex', flexDirection: 'column', gap: 8 }}>
        <span><strong style={{ fontWeight: 600 }}>{logins.length} {logins.length === 1 ? 'session' : 'sessions'}</strong> <span className="g">logged in by steps. Those are stored encrypted, because they can hold passwords, and are not read.</span></span>
        <Switch on={login} onChange={setLogin}>Answer the user name and password prompts there</Switch>
        {login && <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
          {(cfg.credentials?.length ?? 0) > 0 && <Field label="With" style={{ flex: '1 1 220px' }}><Select value={as} options={[['', 'The user name of each session'], ...cfg.credentials!.map((c): [string, string] => [c.id, `${c.name}, ${c.username}`])]} onChange={setAs} /></Field>}
          {!as && nameless > 0 && <Field label={`User name for the ${nameless} without one`} style={{ flex: '1 1 220px' }}><Text mono value={user} onChange={setUser} /></Field>}
          <span className="g" style={{ flex: '1 1 100%' }}>The password is asked for once and can be saved then.</span>
        </div>}
      </section>}
      {bars.map((b, i) => Group(`Buttons: ${b.name}`, (b.buttons ?? []).map((_, k) => `b${i}.${k}`), (b.buttons ?? []).map((x, k) => (
        <label key={k} style={row}>{Check([`b${i}.${k}`], x.label)}<span style={{ ...cut, flex: '0 0 190px' }}>{x.label}</span><span className="g m" style={{ ...cut, flex: 1, fontSize: 12 }}>{x.value}</span></label>
      )), true))}
      {bars.length > 0 && <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}><span className="g" style={{ flex: 1 }}>The name of each button is on the left, the text it sends on the right.</span><Btn onClick={swap}>Swap them</Btn></div>}
      {Group('Highlighting sets', rules.map((x) => x.path), rules.map((x) => <label key={x.path} style={row}>{Check([x.path], x.name)}<span style={{ flex: 1 }}>{x.name}</span>{there(`file:${x.path}`) && <span className="g">already here</span>}</label>))}
      {Group('Host keys', hosts.map((x) => x.line), hosts.map((x) => <label key={x.line} style={row}>{Check([x.line], x.host)}<span style={{ flex: 1 }}>{x.host}</span><span className="g">{x.type}</span></label>))}
      {Group('Terminal colors', themes.map((_, i) => `t${i}`), themes.map((x, i) => <label key={i} style={row}>{Check([`t${i}`], x.name)}<span style={{ ...cut, flex: 1 }}>{x.name}</span><span aria-hidden="true" style={{ display: 'flex' }}>{['term', 'tink', 'a1', 'a2', 'a3', 'a4', 'a5', 'a6'].map((k) => <span key={k} style={{ width: 18, height: 15, background: x.colors?.[k] }} />)}</span></label>))}
      {(r.warnings?.length ?? 0) > 0 && <details style={box}><summary className="warn" style={{ padding: '8px 10px', cursor: 'pointer' }}>{r.warnings!.length} {r.warnings!.length === 1 ? 'thing needs' : 'things need'} a look</summary><div style={{ maxHeight: 170, overflow: 'auto' }}>{r.warnings!.map((w, i) => <div key={i} style={{ ...row, overflowWrap: 'anywhere' }}>{w}</div>)}</div></details>}
    </Modal>
  );
}
