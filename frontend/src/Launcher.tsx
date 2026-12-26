// The way to open anything: what an empty tile shows, and the quick connect window.
import { useEffect, useId, useRef, useState } from 'react';
import { usePorts, portOption } from './serial';
import { type Session } from './api';
import { chord } from './chord';
import { addressOf, calledBy, keysFor, newSession, protocolPorts, protocolNames, protocolsFor, recents, startShell } from './commands';
import { matches } from './filter';
import type { Side } from './layout';
import { addSpace, blank, focusTab, get, openSession, parseAddress, set, spaceOf, useApp } from './state';
import { Btn, Criticality, Ic, Led, Off, Select, Switch } from './ui';

const speeds = [1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600];

const places: [Side | 'space' | '', string][] = [['', 'Where there is room'], ['center', 'As a tab'], ['right', 'To the right'], ['down', 'Below'], ['space', 'New workspace']];
/** Connects from anywhere, over what is on screen. Escape leaves everything as it was. */
export function QuickConnect() {
  const [to, setTo] = useState<Side | 'space' | ''>('');
  const box = useRef<HTMLDivElement>(null);
  const before = useRef(document.activeElement as HTMLElement | null);
  const close = () => (set({ dialog: null }), before.current?.focus?.());
  const place = (): Side | undefined => {
    set({ dialog: null });
    if (to === 'space') addSpace();
    return to === 'space' || !to ? undefined : to;
  };
  return (
    <div
      onMouseDown={(e) => e.target === e.currentTarget && close()} style={{ position: 'fixed', inset: 0, zIndex: 40, background: 'rgba(0,0,0,.3)', display: 'flex', justifyContent: 'center', alignItems: 'flex-start', padding: '9vh 20px' }}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === 'Escape' || chord(e.nativeEvent) === keysFor('open', get())) (e.preventDefault(), close());
      }}
    >
      <div ref={box} role="dialog" aria-modal="true" aria-label="Quick connect" className="tile pop" style={{ width: 660, maxWidth: '100%', maxHeight: '80vh', position: 'relative', boxShadow: '0 24px 70px rgba(0,0,0,.6),var(--edge)' }}>
        <Launcher active place={place} />
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, padding: '10px 22px', borderTop: '1px solid var(--line)', flex: 'none' }}>
          <span className="g">Opens</span>
          <span className="seg" role="group" aria-label="Where it opens">{places.map(([k, n]) => <button type="button" key={k} className={to === k ? 'y' : ''} aria-pressed={to === k} onClick={() => (setTo(k), box.current?.querySelector('input')?.focus())} style={{ padding: '0 9px' }}>{n}</button>)}</span>
        </div>
      </div>
    </div>
  );
}

/** place closes the window around it and tells where the new tab goes. */
export function Launcher({ tab, active, place }: { tab?: string; active: boolean; place?: () => Side | undefined }) {
  const s = useApp((x) => x);
  const [text, setText] = useState('');
  const [protocol, setProtocol] = useState('ssh');
  const [at, setAt] = useState(-1);
  const [privateTab, privacy] = useState(false);
  const listID = useId();
  const [port, setPort] = useState('');
  const [baud, setBaud] = useState('9600');
  const box = useRef<HTMLInputElement>(null);
  const serial = protocol === 'serial';
  const here = (): Side | undefined => {
    if (place) return place();
    if (tab && spaceOf(s).focus !== tab) focusTab(tab);
  };
  const open = (x: Session | string) => {
    const side = here();
    return openSession(x, side, privateTab ? 'private' : undefined);
  };
  useEffect(() => {
    if (active && (place || !document.querySelector('[role=dialog],[role=menu]'))) box.current?.focus();
  }, [active]);
  const { ports, look, error } = usePorts(serial && active);
  useEffect(() => {
    if (ports) setPort((p) => p || (ports.length === 1 ? ports[0].name : ''));
  }, [ports]);
  const present = ports?.some((p) => p.name === port);

  const sessions = s.cfg.sessions ?? [];
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  const recent = recents(s);
  const hits = words.length ? [...sessions, ...recent.filter((x) => !x.id)].filter((x) => matches(x, words)).slice(0, 8) : [...recent, ...sessions.filter((x) => !recent.includes(x))].slice(0, 8);
  const parsed = parseAddress(text);
  const address = parsed && { ...parsed, protocol: /^\w+:\/\//.test(text.trim()) ? parsed.protocol : protocol };
  // An address goes first when it looks like one, or when no session fits.
  const first = address && (/[.@:]/.test(text) || !hits.length);
  const rows: { key: string; run: () => unknown; x?: Session }[] = [...(first ? [{ key: 'address', run: () => open(address) }] : []), ...hits.map((x) => ({ key: x.id || addressOf(x), x, run: () => open(x.id || x) })), ...(address && !first ? [{ key: 'address', run: () => open(address) }] : [])];
  const i = Math.min(words.length ? Math.max(0, at) : at, rows.length - 1);
  const go = () => {
    if (serial) return present && void open({ ...blank('serial'), name: port, serial: { device: port, baud: +baud } });
    if (i >= 0) void rows[i]?.run();
  };
  const note = (x: Session) => !x.id ? 'not saved' : [x.folder, [x.username, x.host].filter(Boolean).join('@')].filter(Boolean).join('  ');
  const shells = s.cfg.shells ?? [];
  return (
    <div className="launch" onMouseDown={(e) => e.target === e.currentTarget && setTimeout(() => box.current?.focus())}>
      <form aria-label="Connect" onSubmit={(e) => (e.preventDefault(), go())}>
        <div className="ask">
          <Select label="Protocol" value={protocol} options={protocolsFor(protocol).filter(([k]) => k !== 'local')} onChange={(p) => (setProtocol(p), setTimeout(() => box.current?.focus()))} style={{ height: 33 }} />
          {!serial && <input
            ref={box} role="combobox" aria-controls={listID} aria-expanded={!!rows.length} aria-activedescendant={i >= 0 ? listID + '-' + i : undefined} className="f m"  style={{ height: 33, flex: 1, minWidth: 0 }} aria-label="Address or name of a session" placeholder={protocolPorts[protocol] ? `user@host or host:${protocolPorts[protocol]}` : 'host:port'} value={text} spellCheck={false} autoComplete="off"
            onChange={(e) => (setText(e.target.value), setAt(-1))}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown' || e.key === 'ArrowUp') (e.preventDefault(), rows.length && setAt((Math.max(i, e.key === 'ArrowUp' ? 0 : -1) + (e.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length));
            }}
          />}
          {serial && <>
            <Select label="Port" value={port} options={[[ '', 'Choose port' ], ...(ports ?? []).map(portOption)]} onChange={setPort} style={{ flex: 1, height: 33 }} disabled={!ports?.length} />
            <Select label="Speed" value={baud} options={speeds.map((b) => [String(b), String(b)])} onChange={setBaud} style={{ width: 92, height: 33 }} />
          </>}
          <Btn pri type="submit" style={{ height: 33 }} disabled={serial ? !present : i < 0}>Connect</Btn>
        </div>
        {serial && error && <span role="alert">{error}</span>}
        {serial && ports?.length && port && !present ? <span className="warn">{port} disconnected. Reconnect it or select another port.</span> : null}
        {serial && ports && !ports.length && <span className="g" style={{ display: 'flex', gap: 8, alignItems: 'center' }}>No serial port found. Plug the adapter in and <button type="button" onClick={look} style={{ textDecoration: 'underline' }}>look again</button></span>}
        {!serial && !!rows.length && <div id={listID} role="listbox" aria-label="Sessions" className="rows">
          {!words.length && <span className="g head">{recent.length ? 'Recent' : 'Saved sessions'}</span>}
          {rows.map((r, k) => {
            const up = r.x && Object.values(s.tabs).some((t) => t.session.id === r.x!.id && (t.session.id || addressOf(t.session) === addressOf(r.x!)) && t.state === 'open');
            return (
              <button type="button" key={r.key} id={listID + '-' + k} role="option"  aria-selected={k === i} className="nav" style={{ height: 30, background: k === i ? 'var(--sel)' : undefined }} onClick={() => void r.run()}>
                {r.x ? up ? <Led c="up" /> : <Off /> : <Ic n="plus" s={12} />}
                <span style={{ flex: '0 1 auto', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{r.x ? r.x.id ? r.x.name || r.x.host : calledBy(r.x) : `Connect to ${text.trim()} with ${protocolNames.find((p) => p[0] === address!.protocol)?.[1]}`}</span>
                {r.x && <span className={r.x.id ? 'g m' : 'g'} style={{ flex: '1 10 0', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: 12 }}>{note(r.x)}</span>}
                {!!r.x?.criticality && <Criticality n={r.x.criticality} />}
              </button>
            );
          })}
        </div>}
        {!serial && words.length > 0 && !rows.length && <span className="g">No session fits, and this is no address.</span>}
        <Switch on={privateTab} onChange={privacy}>Private session · skip history, logs and restore</Switch>
      </form>
      {shells.length > 0 && <div className="rows">
        <span className="g head">On this computer</span>
        <div style={{ display: 'flex', gap: 7, flexWrap: 'wrap', padding: '2px 0' }}>{shells.map((x) => <Btn key={x.name} icon="script" onClick={() => { const side = here(); void startShell(x.name, side, privateTab); }}>{x.name}</Btn>)}</div>
      </div>}
      <div style={{ display: 'flex', gap: 7, flexWrap: 'wrap' }}>
        <Btn icon="plus" onClick={() => (here(), newSession())}>New session…</Btn>
        {!sessions.length && <Btn icon="folder" onClick={() => set({ dialog: { kind: 'import' } })}>Import sessions…</Btn>}
      </div>
    </div>
  );
}
