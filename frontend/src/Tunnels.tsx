import { useEffect, useState } from 'react';
import { api, type ForwardStatus, type PortForward } from './api';
import { size } from './Files';
import { attempt, focused, set, useApp } from './state';
import { Btn, Field, IconBtn, Led, Off, Select, Switch, Text } from './ui';

const kinds: [string, string][] = [['local', 'A port here leads to the server side'], ['remote', 'A port on the server leads here'], ['dynamic', 'SOCKS proxy through the server']];
export const where = (f: PortForward) => {
  const from = `${f.bindHost || 'localhost'}:${f.bindPort}`;
  return f.kind === 'dynamic' ? `SOCKS on ${from}` : f.kind === 'remote' ? `server ${from} → ${f.destHost}:${f.destPort}` : `${from} → ${f.destHost}:${f.destPort}`;
};

export function TunnelsPane() {
  const t = useApp(focused);
  const panels = useApp((s) => s.panels);
  const [list, setList] = useState<ForwardStatus[]>([]);
  const [f, setF] = useState<PortForward | null>(null);
  const [save, setSave] = useState(true);
  const ssh = t?.state === 'open' && t.session.protocol === 'ssh';
  const read = () => (ssh ? void api.Tunnels(t.id).then((l) => setList(l ?? []), () => {}) : setList([]));
  useEffect(() => {
    read();
    const i = window.setInterval(read, 1500);
    return () => window.clearInterval(i);
  }, [t?.id, ssh]);
  const idle = (t?.session.ssh.forwards ?? []).filter((x) => !list.some((y) => y.id === x.id));
  return (
    <aside className="tile" aria-label="SSH tunneling" style={{ width: Math.max(panels.paneWidth, 340), flex: 'none' }}>
      <div className="hd" style={{ height: 40, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, fontSize: 15 }}>SSH tunneling</strong>
        <span className="g" style={{ flex: 1 }}>{t?.session.name}</span>
        <IconBtn icon="right" label="Hide this pane" onClick={() => set({ panels: { ...panels, pane: null } })} />
      </div>
      <div style={{ flex: 1, overflow: 'auto', padding: 12, display: 'flex', flexDirection: 'column', gap: 9 }}>
        {!ssh && <span className="g">Tunnels need a connected SSH session.</span>}
        {[...list, ...idle.map((x) => ({ ...x, idle: true }))].map((x) => {
          const run = 'listening' in x ? (x as ForwardStatus) : null;
          return (
            <section key={x.id} style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r),8px)', background: 'var(--raise)', padding: '9px 11px', display: 'flex', flexDirection: 'column', gap: 5 }}>
              <div style={{ display: 'flex', gap: 9, alignItems: 'center' }}>
                {run ? <Led c={run.lastError ? 'alert' : 'up'} /> : <Off />}
                <strong style={{ fontWeight: 600, flex: 1 }}>{x.name || kinds.find((k) => k[0] === x.kind)?.[1]}</strong>
                {run ? <Btn onClick={() => void attempt(api.StopTunnel(t!.id, x.id)).then(read)}>Stop</Btn> : <Btn disabled={!ssh} onClick={() => void attempt(api.StartTunnel(t!.id, x, false)).then(read)}>Start</Btn>}
              </div>
              <span className="m" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>{where(x)}</span>
              {run && <span className="g">{run.open} open of {run.connections}, {size(run.bytesOut)} out, {size(run.bytesIn)} in</span>}
              {run?.lastError && <span className="warn" style={{ overflowWrap: 'anywhere' }}>{run.lastError}</span>}
            </section>
          );
        })}
        {ssh && !f && <div><Btn icon="plus" onClick={() => setF({ id: '', kind: 'local', bindPort: 8443, destHost: 'localhost', destPort: 443 })}>Tunnel</Btn></div>}
        {f && (
          <form onSubmit={(e) => (e.preventDefault(), void attempt(api.StartTunnel(t!.id, f, save && !!t!.session.id).then(() => true)).then((ok) => ok && (setF(null), read())))} style={{ display: 'flex', flexDirection: 'column', gap: 10, borderTop: '1px solid var(--line)', paddingTop: 12 }}>
            <Field label="Kind"><Select value={f.kind} options={kinds} onChange={(kind) => setF({ ...f, kind })} /></Field>
            <Field label="Name"><Text value={f.name ?? ''} placeholder="Optional" onChange={(name) => setF({ ...f, name })} /></Field>
            <div style={{ display: 'flex', gap: 9 }}><Field label={f.kind === 'remote' ? 'Listen on the server at' : 'Listen here at'} style={{ flex: 1 }}><Text mono value={f.bindHost ?? ''} placeholder="localhost" onChange={(bindHost) => setF({ ...f, bindHost })} /></Field><Field label="Port" style={{ width: 80 }}><Text mono value={String(f.bindPort || '')} onChange={(p) => setF({ ...f, bindPort: +p.replace(/\D/g, '') })} /></Field></div>
            {f.kind !== 'dynamic' && <div style={{ display: 'flex', gap: 9 }}><Field label={f.kind === 'remote' ? 'Leads to, seen from here' : 'Leads to, seen from the server'} style={{ flex: 1 }}><Text mono value={f.destHost ?? ''} onChange={(destHost) => setF({ ...f, destHost })} /></Field><Field label="Port" style={{ width: 80 }}><Text mono value={String(f.destPort || '')} onChange={(p) => setF({ ...f, destPort: +p.replace(/\D/g, '') })} /></Field></div>}
            {t?.session.id && <Switch on={save} onChange={setSave}>Keep it with the session</Switch>}
            <div style={{ display: 'flex', gap: 7, justifyContent: 'flex-end' }}><Btn onClick={() => setF(null)}>Cancel</Btn><Btn pri type="submit">Start</Btn></div>
          </form>
        )}
      </div>
    </aside>
  );
}
