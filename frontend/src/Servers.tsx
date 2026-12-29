// File servers on this computer, for devices that fetch their images and
// drop their configurations over the network. Nothing runs until it is
// started here, and a server only sees the one folder.
import { useCallback, useEffect, useState } from 'react';
import { api, type DeviceCommand, type Options, type ServerView } from './api';
import { copy, on } from './bridge';
import { size } from './Files';
import { attempt, focused, set, toast, useApp } from './state';
import { termOf } from './term';
import { Btn, Field, IconBtn, Led, Off, Select, Switch, Text } from './ui';

const levels = ['emergency', 'alert', 'critical', 'error', 'warning', 'notice', 'info', 'debug'];
const windows = /^Win/.test(navigator.platform);

const kinds: [string, string, string, number][] = [
  ['tftp', 'TFTP', 'What most switches and routers speak. No password.', 69],
  ['ftp', 'FTP', 'Faster for large images. Not encrypted.', 21],
  ['scp', 'SCP and SFTP', 'Encrypted. No shell, only files.', 22],
  ['http', 'HTTP', 'For curl, browsers and newer systems.', 8080],
  ['syslog', 'Syslog', 'Shows log messages that devices send here.', 514],
];

export function ServersPane() {
  const panels = useApp((s) => s.panels);
  const tab = useApp(focused);
  const [v, setV] = useState<ServerView | null>(null);
  const [form, setForm] = useState<Options | null>(null);
  const [bad, setBad] = useState('');
  const addresses = (v?.addresses ?? []).map((a): [string, string] => [a.ip, a.name ? `${a.ip}, ${a.name}` : a.ip]);
  const [cmds, setCmds] = useState<Record<string, DeviceCommand[]>>({});
  const [host, setHost] = useState('');
  const [file, setFile] = useState('');
  const read = useCallback(() => void api.Servers().then(setV), []);
  useEffect(() => {
    read();
    let wait = 0;
    const soon = () => (window.clearTimeout(wait), (wait = window.setTimeout(read, 120)));
    const off = [on('server', soon), on('changed', (w) => w === 'servers' && read())];
    return () => (window.clearTimeout(wait), off.forEach((f) => f()));
  }, []);
  const running = v?.running ?? [];
  const key = running.map((r) => r.kind + r.listening + r.write).join();
  useEffect(() => {
    for (const r of running) void api.DeviceCommands(r.kind, tab?.id ?? '', host, file).then((c) => setCmds((x) => ({ ...x, [r.kind]: c ?? [] })), () => {});
  }, [key, tab?.id, tab?.detected, host, file]);
  const begin = async (kind: string, port: number) => {
    const user = kind === 'scp' || kind === 'ftp' ? 'files' : '';
    // One address is chosen already, never all of them: the one that the session is connected from, else the usual way out.
    const now = await api.Servers();
    const here = tab?.info?.local?.replace(/:\d+$/, '').replace(/^\[|\]$/g, '');
    const list = (now.addresses ?? []).map((a) => a.ip);
    const host = here && list.includes(here) ? here : (list[0] ?? '');
    const password = user ? await api.NewPassword() : '';
    setV(now);
    setBad('');
    setForm({ kind, dir: now.dir, port, user, password, minutes: 60, host });
  };
  const start = (f: Options) => {
    setBad('');
    api.StartServer(f).then(() => (setForm(null), read()), (e: Error) => setBad(e.message[0].toUpperCase() + e.message.slice(1)));
  };
  return (
    <aside className="tile" aria-label="Servers" style={{ width: Math.max(panels.paneWidth, 380), flex: 'none' }}>
      <div className="hd" style={{ height: 40, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, fontSize: 15 }}>Servers</strong>
        <span className="g" style={{ flex: 1 }}>On this computer</span>
        <IconBtn icon="right" label="Hide this pane" onClick={() => set({ panels: { ...panels, pane: null } })} />
      </div>
      <div style={{ flex: 1, overflow: 'auto', padding: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
        {kinds.map(([kind, name, about, port]) => {
          const r = running.find((x) => x.kind === kind);
          const f = form?.kind === kind ? form : null;
          return (
            <section key={kind} aria-label={name} style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r),8px)', background: 'var(--raise)', padding: '10px 11px', display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
                {r ? <Led c="up" /> : <Off />}
                <strong style={{ fontWeight: 600 }}>{name}</strong>
                <span className="g" style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{r ? `${r.listening}${r.write ? ', accepts files' : kind === 'syslog' ? '' : ', read only'}` : ''}</span>
                {r ? <Btn onClick={() => void attempt(api.StopServer(kind)).then(read)}>Stop</Btn> : !f && <Btn label={`Start ${name}`} onClick={() => void begin(kind, port)}>Start…</Btn>}
              </div>
              {!r && !f && <span className="g">{about}</span>}
              {f && (
                <form onSubmit={(e) => (e.preventDefault(), start(f))} style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
                  {kind !== 'syslog' && <div style={{ display: 'flex', gap: 7, alignItems: 'flex-end' }}><Field label="Folder, nothing outside is visible" style={{ flex: 1 }}><Text mono value={f.dir} onChange={(dir) => setForm({ ...f, dir })} /></Field><Btn style={{ height: 31 }} onClick={() => void attempt(api.PickDir('Folder to share')).then((dir) => dir && setForm({ ...f, dir }))}>Browse</Btn></div>}
                  <div style={{ display: 'flex', gap: 9 }}>
                    <Field label="Port" style={{ width: 74 }}><Text mono value={String(f.port ?? '')} onChange={(p) => setForm({ ...f, port: +p.replace(/\D/g, '') || undefined })} /></Field>
                    <Field label="Stop after" style={{ flex: 1 }}><Select value={String(f.minutes ?? 0)} options={[['15', '15 minutes'], ['60', '1 hour'], ['480', '8 hours'], ['0', 'Never']]} onChange={(m) => setForm({ ...f, minutes: +m })} /></Field>
                  </div>
                  <Field label="Listen on, the address that devices use"><Select label="Listen on" value={f.host ?? ''} options={[...addresses, ['', 'All addresses of this computer']]} onChange={(h) => setForm({ ...f, host: h })} /></Field>
                  {['ftp', 'scp', 'http'].includes(kind) && <div style={{ display: 'flex', gap: 9 }}><Field label={kind === 'scp' ? 'User' : 'User, empty for anyone'} style={{ flex: 1 }}><Text mono value={f.user ?? ''} onChange={(user) => setForm({ ...f, user })} /></Field><Field label="Password" style={{ flex: 1 }}><Text mono value={f.password ?? ''} onChange={(password) => setForm({ ...f, password })} /></Field></div>}
                  {kind !== 'syslog' && <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap' }}><Switch on={!!f.write} onChange={(write) => setForm({ ...f, write })}>Accept files</Switch>{f.write && <Switch on={!!f.overwrite} onChange={(overwrite) => setForm({ ...f, overwrite })}>Replace existing</Switch>}</div>}
                  {f.write && <Field label="Receive at most per run"><Select value={String(f.limitGB ?? 0)} options={[['1', '1 GiB'], ['0', '10 GiB'], ['50', '50 GiB'], ['200', '200 GiB']]} onChange={(m) => setForm({ ...f, limitGB: +m })} /></Field>}
                  {bad && <span className="bad" role="alert" style={{ overflowWrap: 'anywhere' }}>{bad}</span>}
                  <div style={{ display: 'flex', gap: 7, justifyContent: 'flex-end' }}><Btn onClick={() => setForm(null)}>Cancel</Btn><Btn pri type="submit">Start</Btn></div>
                </form>
              )}
              {r && <>
                {r.oldAlgorithms && <span className="warn">Legacy SSH enabled for {r.legacyPeer} only</span>}
                {(r.write || (r.kind === 'syslog' && r.dir)) && <span className="g">{size(r.remaining)} remaining for this run</span>}
                {r.dir && <span className="g m" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>{r.dir}</span>}
                {r.user && <span className="g">User <span className="m">{r.user}</span>, password <span className="m">{r.password}</span></span>}
                {windows && !v?.log?.some((e) => e.kind === kind && e.peer) && <span className="g">Nothing has come in yet. If a device gets no answer, allow this program in the Windows firewall.</span>}
                {cmds[kind]?.map((c) => (
                  <div key={c.title} style={{ background: 'var(--field)', borderRadius: 'min(var(--r),6px)', padding: '7px 9px', display: 'flex', flexDirection: 'column', gap: 5 }}>
                    <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                      <span className="g" style={{ flex: 1 }}>{c.title}</span>
                      <Btn style={{ height: 23, padding: '0 8px' }} onClick={() => void copy(c.text).then(() => toast('Copied'))}>Copy</Btn>
                      <Btn style={{ height: 23, padding: '0 8px' }} disabled={tab?.state !== 'open'} label={`Type it into ${tab?.session.name ?? 'the session'}`} onClick={() => (void attempt(api.InputAt(tab!.id, tab!.generation, c.text)), termOf(tab!.id)?.term.focus())}>Type it</Btn>
                    </div>
                    <code className="m" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>{c.text}</code>
                  </div>
                ))}
              </>}
            </section>
          );
        })}
        {running.length > 0 && (
          <div style={{ display: 'flex', gap: 9 }}>
            {running.some((r) => !r.host) && <Field label="Address devices should use" style={{ flex: 1 }}><Select value={host} options={[['', 'The one of the session'], ...addresses]} onChange={setHost} /></Field>}
            {running.some((r) => r.kind !== 'syslog') && <Field label="File for the commands" style={{ flex: 1 }}><Text mono placeholder="image.bin" value={file} onChange={setFile} /></Field>}
          </div>
        )}
        {!!v?.log?.length && (
          <section aria-label="Server log" style={{ display: 'flex', flexDirection: 'column', gap: 3, borderTop: '1px solid var(--line)', paddingTop: 10 }}>
            <strong style={{ fontWeight: 600 }}>Log</strong>
            {v.log.slice(-200).reverse().map((e, i) => (
              <div key={i} className="m" style={{ fontSize: 11.5, overflowWrap: 'anywhere' }}>
                <span className="g">{new Date(e.time).toLocaleTimeString(undefined, { hour12: false })} </span>
                <span className="address">{e.peer} </span>
                <span className={e.error ? 'bad' : ''}>{[e.kind === 'syslog' && e.action === 'message' ? levels[(e.level ?? 0) & 7] : `${e.kind} ${e.action}`, e.name, e.size ? size(e.size) : '', e.error].filter(Boolean).join(' ')}</span>
              </div>
            ))}
          </section>
        )}
      </div>
    </aside>
  );
}
