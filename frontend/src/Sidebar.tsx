import { useState } from 'react';
import { api, type Session } from './api';
import { askCriticality } from './commands';
import { level, matches } from './filter';
import { attempt, blank, focusTab, openSession, parseAddress, set, toast, useApp } from './state';
import { Btn, Criticality, Ic, IconBtn, Led, Off, Text } from './ui';

interface Folder { name: string; path: string; folders: Folder[]; sessions: Session[] }
export function treeOf(paths: string[], sessions: Session[]): Folder {
  const root: Folder = { name: '', path: '', folders: [], sessions: [] };
  const at = (path: string): Folder => {
    let f = root;
    for (const name of path.split('/').filter(Boolean)) {
      let n = f.folders.find((x) => x.name === name);
      if (!n) f.folders.push((n = { name, path: f.path ? `${f.path}/${name}` : name, folders: [], sessions: [] }));
      f = n;
    }
    return f;
  };
  paths.forEach(at);
  sessions.forEach((s) => at(s.folder ?? '').sessions.push(s));
  const sort = (f: Folder) => {
    f.folders.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true })).forEach(sort);
    f.sessions.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
  };
  sort(root);
  return root;
}

const inside = (f: Folder): Session[] => [...f.sessions, ...f.folders.flatMap(inside)];

export function Sidebar() {
  const s = useApp((x) => x);
  const [find, setFind] = useState('');
  const [closed, setClosed] = useState<Record<string, boolean>>({});
  const sessions = s.cfg.sessions ?? [];
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const hits = sessions.filter((x) => matches(x, words));
  const address = words.some((w) => level.test(w)) ? null : parseAddress(find);
  const tree = treeOf(words.length ? [] : (s.cfg.folders ?? []), words.length ? hits : sessions);
  const open = Object.values(s.tabs);
  const go = () => {
    if (hits.length === 1 && words.length) return void openSession(hits[0].id).then(() => setFind(''));
    if (address) void openSession(address).then(() => setFind(''));
    else toast(hits.length ? 'Several sessions fit. Choose one.' : `"${find}" is no address and no saved session.`);
  };
  const Row = ({ x, d }: { x: Session; d: number }) => {
    const tabs = open.filter((t) => t.session.id === x.id);
    return (
      <div className="row" style={{ display: 'flex', alignItems: 'center', borderRadius: 'min(var(--r),6px)', background: tabs.length ? 'var(--sel)' : undefined }}>
        <button
          title={`${x.name}\n${[x.username, x.host].filter(Boolean).join('@')}`} onClick={() => tabs.length && focusTab(tabs[0].id)} onDoubleClick={() => tabs.length || void openSession(x.id)}
          onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), tabs.length ? focusTab(tabs[0].id) : void openSession(x.id))}
          onContextMenu={(e) => (e.preventDefault(), set({ dialog: { kind: 'session', session: x } }))}
          style={{ display: 'flex', alignItems: 'center', gap: 9, flex: 1, minWidth: 0, height: 27, paddingLeft: 12 + d * 14, whiteSpace: 'nowrap', overflow: 'hidden' }}
        >
          {tabs.some((t) => t.state === 'open') ? <Led c="up" /> : <Off />}
          <span style={{ flex: 1, textAlign: 'left', overflow: 'hidden', textOverflow: 'ellipsis' }}>{x.name || x.host}</span>
          {!!x.criticality && <span style={{ paddingRight: 6, display: 'flex' }}><Criticality n={x.criticality} /></span>}
        </button>
        <span className="rowtools"><IconBtn icon="edit" size={22} label={`Settings of ${x.name}`} onClick={() => set({ dialog: { kind: 'session', session: x } })} /><IconBtn icon="chevr" size={22} label={`Open ${x.name}`} onClick={() => void openSession(x.id)} /></span>
      </div>
    );
  };
  const Dir = ({ f, d }: { f: Folder; d: number }) => {
    const shut = closed[f.path] && !words.length;
    return (
      <>
        <div className="row" style={{ display: 'flex', alignItems: 'center', borderRadius: 'min(var(--r),6px)' }}>
          <button aria-expanded={!shut} onClick={() => setClosed({ ...closed, [f.path]: !shut })} style={{ display: 'flex', alignItems: 'center', gap: 7, flex: 1, minWidth: 0, height: 27, paddingLeft: 8 + d * 14, color: 'var(--sub)', whiteSpace: 'nowrap', overflow: 'hidden' }}>
            <Ic n={shut ? 'chevr' : 'chev'} s={11} />
            <Ic n="folder" s={14} />
            {f.name}
          </button>
          {inside(f).length > 0 && <span className="rowtools"><IconBtn icon="gauge" size={22} label={`Set the criticality of everything in ${f.path}`} onClick={() => askCriticality(inside(f), f.path)} /></span>}
        </div>
        {!shut && <Inside f={f} d={d + 1} />}
      </>
    );
  };
  const Inside = ({ f, d }: { f: Folder; d: number }) => <>{f.folders.map((x) => <Dir key={x.path} f={x} d={d} />)}{f.sessions.map((x) => <Row key={x.id} x={x} d={d} />)}</>;
  const loose = open.filter((t) => !t.session.id);
  return (
    <aside className="tile" aria-label="Sessions" style={{ width: s.panels.sideWidth, flex: 'none' }}>
      <form onSubmit={(e) => (e.preventDefault(), find && go())} style={{ display: 'flex', gap: 4, padding: 9, alignItems: 'center' }}>
        <Text label="Filter sessions or connect to an address" placeholder="Filter or user@host" value={find} onChange={setFind} style={{ height: 29 }} />
        <Btn icon="plus" label="New session" style={{ padding: '0 8px' }} onClick={() => set({ dialog: { kind: 'session', session: blank() } })} />
        <IconBtn icon="left" label="Hide the session list" onClick={() => set({ panels: { ...s.panels, side: false } })} />
      </form>
      <div style={{ flex: 1, overflow: 'auto', padding: '0 6px' }}>
        {Inside({ f: tree, d: 0 })}
        {!sessions.length && <p className="g" style={{ padding: '4px 8px' }}>Saved sessions appear here. Type an address above and press Enter to connect right away.</p>}
        {!sessions.length && <div style={{ padding: '0 8px' }}><Btn icon="folder" onClick={() => set({ dialog: { kind: 'import' } })}>Import sessions</Btn></div>}
        {words.length > 0 && !hits.length && <p className="g" style={{ padding: '4px 8px' }}>{address ? `Enter connects to ${find}.` : 'Nothing found.'}</p>}
        {loose.length > 0 && (
          <>
            <div className="g" style={{ padding: '9px 8px 3px' }}>Not saved</div>
            {loose.map((t) => (
              <div key={t.id} className="row" style={{ display: 'flex', alignItems: 'center', borderRadius: 'min(var(--r),6px)', background: 'var(--sel)', marginBottom: 1 }}>
                <button onClick={() => focusTab(t.id)} style={{ display: 'flex', alignItems: 'center', gap: 9, flex: 1, minWidth: 0, height: 27, paddingLeft: 12 }}>{t.state === 'open' ? <Led c="up" /> : <Off />}{t.session.name}</button>
                <span className="rowtools"><IconBtn icon="plus" size={22} label={`Save ${t.session.name} as a session`} onClick={() => set({ dialog: { kind: 'session', session: t.session } })} /></span>
              </div>
            ))}
          </>
        )}
      </div>
      <Vault />
    </aside>
  );
}

function Vault() {
  const v = useApp((s) => s.cfg.vault);
  const own = v.mode === 'passphrase';
  const text = v.error ? 'Vault has a problem' : !v.mode ? 'No saved passwords' : v.locked ? 'Vault locked' : own ? 'Vault unlocked' : 'Vault open on this computer';
  const click = () => {
    if (v.error || !own) set({ dialog: { kind: 'settings', page: 'vault' } });
    else if (v.locked) set({ popup: { kind: 'unlock' } });
    else void attempt(api.VaultLock());
  };
  return (
    <button className="g" title={v.error || (v.locked ? 'Unlock it' : own ? `${v.items} saved passwords. Click to lock` : 'Settings of the vault')} onClick={click} style={{ borderTop: '1px solid var(--line)', padding: '9px 13px', display: 'flex', gap: 8, alignItems: 'center' }}>
      <Ic n={v.locked || !v.mode ? 'lock' : 'unlock'} s={14} />
      {text}
      {v.weak && <span className="warn">weak passphrase</span>}
    </button>
  );
}
