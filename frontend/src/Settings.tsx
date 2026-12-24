import { useEffect, useState, type ReactNode } from 'react';
import { Logins, SSHKeys } from './Access';
import { api, type KnownHost, type Settings as Values, type Trigger } from './api';
import { chord } from './chord';
import { commands, keysOf } from './commands';
import { PatternEditor } from './regex/PatternEditor';
import { attempt, saveSettings, set, toast, useApp } from './state';
import { Btn, Field, Modal, Select, Switch, Text } from './ui';

const pages = [['terminal', 'Terminal'], ['mouse', 'Mouse and paste'], ['connections', 'Connections'], ['logging', 'Logging'], ['triggers', 'Triggers'], ['snippets', 'Snippets'], ['keys', 'Shortcuts'], ['logins', 'Logins'], ['sshkeys', 'SSH keys'], ['hosts', 'Known hosts'], ['vault', 'Passwords']] as const;
const onOff = [['on', 'On'], ['off', 'Off']] as [string, string][];

export function SettingsDialog({ first }: { first: string }) {
  const cfg = useApp((s) => s.cfg);
  const [page, setPage] = useState(first);
  const v = cfg.settings;
  const put = (p: Partial<Values>) => saveSettings(p);
  const term = (p: Partial<Values['terminal']>) => put({ terminal: { ...v.terminal, ...p } });
  const log = (p: Partial<Values['logging']>) => put({ logging: { ...v.logging, ...p } });
  const Row = ({ children }: { children: ReactNode }) => <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>{children}</div>;
  return (
    <Modal title="Settings" width={880} onClose={() => set({ dialog: null })} foot={<><span className="g" style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>GigaPuTTY {cfg.version}. Everything is kept in {cfg.dir}</span><Btn pri onClick={() => set({ dialog: null })}>Done</Btn></>}>
      <div style={{ display: 'flex', gap: 16, height: 'min(520px,62vh)' }}>
        <nav aria-label="Settings" style={{ width: 150, flex: 'none' }}>
          {pages.map(([k, n]) => <button type="button" key={k} className={'nav' + (page === k ? ' y' : '')} aria-current={page === k} onClick={() => setPage(k)} style={{ height: 30 }}>{n}</button>)}
        </nav>
        <div style={{ flex: 1, minWidth: 0, overflow: 'auto', display: 'flex', flexDirection: 'column', gap: 14, padding: '2px 4px' }}>
          {page === 'terminal' && <>
            {Row({ children: <>
              <Field label="Font" style={{ flex: '1 1 200px' }}><Text list="fonts" value={v.terminal.fontFamily ?? ''} onChange={(fontFamily) => term({ fontFamily })} /><datalist id="fonts">{['JetBrains Mono', 'Cascadia Mono', 'Consolas', 'Menlo', 'SF Mono', 'DejaVu Sans Mono', 'Fira Code', 'Source Code Pro', 'Courier New'].map((f) => <option key={f} value={f} />)}</datalist></Field>
              <Field label="Size" style={{ flex: '0 0 80px' }}><Select value={String(v.terminal.fontSize ?? 13)} options={[...new Set([9, 10, 11, 12, 13, 14, 15, 16, 18, 20, 24, 28, v.terminal.fontSize ?? 13])].sort((a, b) => a - b).map((n) => [String(n), String(n)])} onChange={(n) => term({ fontSize: +n })} /></Field>
              <Field label="Line height" style={{ flex: '0 0 100px' }}><Select value={String(v.terminal.lineHeight ?? 1.15)} options={['1', '1.1', '1.15', '1.2', '1.3', '1.4'].map((n) => [n, n])} onChange={(n) => term({ lineHeight: +n })} /></Field>
            </> })}
            {Row({ children: <>
              <Field label="Cursor" style={{ flex: '1 1 120px' }}><Select value={v.terminal.cursorStyle ?? 'block'} options={[['block', 'Block'], ['bar', 'Bar'], ['underline', 'Underline']]} onChange={(cursorStyle) => term({ cursorStyle })} /></Field>
              <Field label="Cursor blinks" style={{ flex: '1 1 100px' }}><Select value={v.terminal.cursorBlink ?? 'on'} options={onOff} onChange={(cursorBlink) => term({ cursorBlink })} /></Field>
              <Field label="Lines kept" style={{ flex: '1 1 120px' }}><Select value={String(v.terminal.scrollback ?? 20000)} options={[2000, 10000, 20000, 50000, 200000].map((n) => [String(n), n.toLocaleString()])} onChange={(n) => term({ scrollback: +n })} /></Field>
              <Field label="Character set" style={{ flex: '1 1 130px' }}><Select value={v.terminal.encoding ?? 'utf-8'} options={[['utf-8', 'UTF-8'], ['iso-8859-1', 'Latin 1'], ['windows-1252', 'Windows 1252'], ['cp437', 'DOS 437']]} onChange={(encoding) => term({ encoding })} /></Field>
            </> })}
            {Row({ children: <>
              <Field label="Terminal type" style={{ flex: '1 1 150px' }}><Select value={v.terminal.type ?? 'xterm-256color'} options={['xterm-256color', 'xterm', 'vt220', 'vt100', 'linux'].map((n) => [n, n])} onChange={(type) => term({ type })} /></Field>
              <Field label="Backspace sends" style={{ flex: '1 1 130px' }}><Select value={v.terminal.backspace ?? 'del'} options={[['del', 'Delete, 127'], ['bs', 'Ctrl+H']]} onChange={(backspace) => term({ backspace })} /></Field>
              <Field label="Bell" style={{ flex: '1 1 110px' }}><Select value={v.bellStyle} options={[['visual', 'Flash'], ['sound', 'Sound'], ['none', 'Nothing']]} onChange={(bellStyle) => put({ bellStyle })} /></Field>
            </> })}
            <Switch on={v.overAnsi} onChange={(overAnsi) => put({ overAnsi })}>Highlight text that the server coloured itself, too</Switch>
          </>}
          {page === 'mouse' && <>
            {Row({ children: <>
              <Field label="Right click" style={{ flex: '1 1 200px' }}><Select value={v.rightClick} options={[['paste', 'Copies a selection, else pastes'], ['menu', 'Shows the menu']]} onChange={(rightClick) => put({ rightClick })} /></Field>
              <Field label="Look at text before it is pasted" style={{ flex: '1 1 200px' }}><Select value={v.pasteGuard} options={[['multiline', 'When it has several lines'], ['always', 'Always'], ['never', 'Never, except in production']]} onChange={(pasteGuard) => put({ pasteGuard })} /></Field>
            </> })}
            <Field label="Characters that end a word on double click"><Text mono value={v.wordChars} onChange={(wordChars) => put({ wordChars })} /></Field>
            <Switch on={v.copyOnSelect} onChange={(copyOnSelect) => put({ copyOnSelect })}>Copy as soon as text is selected</Switch>
            <Switch on={v.confirmClose} onChange={(confirmClose) => put({ confirmClose })}>Ask before a connected session is closed</Switch>
          </>}
          {page === 'connections' && <>
            {Row({ children: <>
              <Field label="Encryption for sessions without a choice of their own" style={{ flex: '2 1 280px' }}><Select value={v.algorithms} options={[['modern', 'Modern: strong algorithms only'], ['standard', 'Standard: asks before weak ones'], ['legacy', 'Everything: also DES, group1, DSA, MD5']]} onChange={(algorithms) => put({ algorithms })} /></Field>
              <Field label="Give up connecting after" style={{ flex: '1 1 150px' }}><Select value={String(v.connectSec)} options={[5, 10, 15, 30, 60].map((n) => [String(n), `${n} s`])} onChange={(n) => put({ connectSec: +n })} /></Field>
            </> })}
            {Row({ children: <>
              <Field label="Keep idle connections open" style={{ flex: '1 1 200px' }}><Select value={String(v.keepAlive.seconds ?? 0)} options={[['0', 'Off'], ['30', 'Every 30 s'], ['60', 'Every minute'], ['300', 'Every 5 minutes']]} onChange={(n) => put({ keepAlive: { ...v.keepAlive, seconds: +n } })} /></Field>
              <Field label="By sending, empty for an invisible packet" style={{ flex: '1 1 200px' }}><Text mono value={v.keepAlive.send ?? ''} onChange={(send) => put({ keepAlive: { ...v.keepAlive, send } })} /></Field>
            </> })}
          </>}
          {page === 'logging' && <>
            <Field label="Log every session" style={{ width: 200 }}><Select value={v.logging.auto ?? 'off'} options={onOff} onChange={(auto) => log({ auto })} /></Field>
            <Field label="File. %N name, %H host, %Y-%M-%D date, %h%m%s time"><Text mono value={v.logging.path ?? ''} onChange={(path) => log({ path })} /></Field>
            {Row({ children: <>
              <Field label="Content" style={{ flex: '1 1 200px' }}><Select value={v.logging.format ?? 'clean'} options={[['clean', 'Clean text'], ['raw', 'Everything, with control codes']]} onChange={(format) => log({ format })} /></Field>
              <Field label="Time before every line" style={{ flex: '1 1 160px' }}><Select value={v.logging.timestamps ?? 'off'} options={onOff} onChange={(timestamps) => log({ timestamps })} /></Field>
              <Field label="When the file exists" style={{ flex: '1 1 160px' }}><Select value={v.logging.overwrite ?? 'off'} options={[['off', 'Add to it'], ['on', 'Replace it']]} onChange={(overwrite) => log({ overwrite })} /></Field>
            </> })}
          </>}
          {page === 'triggers' && <Triggers />}
          {page === 'snippets' && <Snippets />}
          {page === 'keys' && <Keys />}
          {page === 'hosts' && <Hosts />}
          {page === 'logins' && <Logins />}
          {page === 'sshkeys' && <SSHKeys />}
          {page === 'vault' && <Passwords />}
        </div>
      </div>
    </Modal>
  );
}

function Triggers() {
  const list = useApp((s) => s.cfg.triggers) ?? [];
  const [t, setT] = useState<Trigger | null>(null);
  const [piece, setPiece] = useState(0);
  if (t) return (
    <>
      <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
        <Field label="Name" style={{ flex: '1 1 160px' }}><Text auto value={t.name} onChange={(name) => setT({ ...t, name })} /></Field>
        <Field label="Then" style={{ flex: '1 1 160px' }}><Select value={t.action} options={[['notify', 'Show a message'], ['mark', 'Mark the tab'], ['bell', 'Ring the bell'], ['send', 'Send a macro']]} onChange={(action) => setT({ ...t, action })} /></Field>
        <Field label="Not again for" style={{ flex: '0 1 120px' }}><Select value={String(t.cooldownSec ?? 0)} options={[['0', 'No pause'], ['5', '5 s'], ['60', '1 minute'], ['600', '10 minutes']]} onChange={(n) => setT({ ...t, cooldownSec: +n })} /></Field>
      </div>
      {t.action !== 'mark' && t.action !== 'bell' && <Field label={t.action === 'send' ? 'Macro to send' : 'Message, empty shows the line'}><Text mono={t.action === 'send'} value={t.value ?? ''} onChange={(value) => setT({ ...t, value })} /></Field>}
      <PatternEditor value={t.pattern} onChange={(pattern) => setT({ ...t, pattern })} selected={piece} onSelect={setPiece} head={<strong style={{ fontWeight: 600 }}>When a line has</strong>} />
      <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}><Btn onClick={() => setT(null)}>Cancel</Btn><Btn pri disabled={!t.pattern || !t.name} onClick={() => void attempt(api.SaveTrigger(t)).then((ok) => ok && setT(null))}>Save trigger</Btn></div>
    </>
  );
  return (
    <>
      <span className="g">A trigger acts when a line of output matches, in every session.</span>
      {list.map((x) => <div key={x.id} style={line}><Switch label={`Use ${x.name}`} on={!x.disabled} onChange={(on) => void attempt(api.SaveTrigger({ ...x, disabled: !on }))} /><span>{x.name}</span><span className="g m" style={cut}>{x.pattern}</span><Btn onClick={() => setT(x)}>Edit</Btn><Btn onClick={() => void attempt(api.DeleteTrigger(x.id))}>Delete</Btn></div>)}
      <div><Btn icon="plus" onClick={() => setT({ id: '', name: '', pattern: '', action: 'notify', cooldownSec: 5 })}>Trigger</Btn></div>
    </>
  );
}
const line = { display: 'flex', alignItems: 'center', gap: 9, minHeight: 36, borderBottom: '1px solid var(--line)' } as const;
const cut = { flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: 12 } as const;

function Snippets() {
  const list = useApp((s) => s.cfg.snippets) ?? [];
  const [x, setX] = useState<{ id: string; name: string; body: string } | null>(null);
  if (x) return (
    <>
      <Field label="Name"><Text auto value={x.name} onChange={(name) => setX({ ...x, name })} /></Field>
      <Field label="Text. The same tags as in buttons work here"><textarea className="f m" value={x.body} onChange={(e) => setX({ ...x, body: e.target.value })} spellCheck={false} style={{ height: 230, padding: '8px 10px', fontSize: 12.5, resize: 'vertical' }} /></Field>
      <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}><Btn onClick={() => setX(null)}>Cancel</Btn><Btn pri disabled={!x.name || !x.body} onClick={() => void attempt(api.SaveSnippet({ ...x, body: x.body })).then((ok) => ok && setX(null))}>Save snippet</Btn></div>
    </>
  );
  return (
    <>
      <span className="g">Snippets are longer pieces of text. Run them from the command palette.</span>
      {list.map((y) => <div key={y.id} style={line}><span>{y.name}</span><span className="g m" style={cut}>{y.body.split('\n')[0]}</span><Btn onClick={() => setX(y)}>Edit</Btn><Btn onClick={() => void attempt(api.DeleteSnippet(y.id))}>Delete</Btn></div>)}
      <div><Btn icon="plus" onClick={() => setX({ id: '', name: '', body: '' })}>Snippet</Btn></div>
    </>
  );
}

function Keys() {
  const s = useApp((x) => x);
  const map = s.cfg.settings.keymap ?? {};
  const change = (id: string, k: string | null) => {
    const next = { ...map };
    if (k === null) delete next[id];
    else next[id] = k;
    saveSettings({ keymap: next });
  };
  const owner = (k: string, id: string) => k && commands.find((c) => c.id !== id && keysOf(c, s) === k);
  return (
    <div>
      <p className="g" style={{ margin: '0 0 8px' }}>Click a shortcut and press the new keys. Delete removes it. Buttons have their own hotkeys.</p>
      {commands.map((c) => {
        const k = keysOf(c, s);
        const other = owner(k, c.id);
        return (
          <div key={c.id} style={line}>
            <span style={{ flex: 1 }}>{c.name}{other && <span className="warn"> also used by {other.name}</span>}</span>
            {c.id in map && <Btn onClick={() => change(c.id, null)}>Reset</Btn>}
            <input className="f m" readOnly aria-label={`Shortcut for ${c.name}`} value={k} placeholder="None" onKeyDown={(e) => {
              if (e.key === 'Tab' || e.key === 'Escape') return;
              e.preventDefault();
              e.stopPropagation();
              if (e.key === 'Delete' || e.key === 'Backspace') return change(c.id, '');
              const n = chord(e.nativeEvent);
              if (n) change(c.id, n === c.keys ? null : n);
            }} style={{ width: 190, height: 28, fontSize: 12 }} />
          </div>
        );
      })}
    </div>
  );
}

function Hosts() {
  const [list, setList] = useState<KnownHost[] | null>(null);
  const read = () => void attempt(api.KnownHosts()).then((l) => setList(l ?? []));
  useEffect(read, []);
  return (
    <>
      <span className="g">Keys of servers you trusted. A server whose key is forgotten is shown to you again when you connect.</span>
      {list?.map((h) => <div key={h.line} style={line}><span className="m" style={{ fontSize: 12.5, width: 190, overflow: 'hidden', textOverflow: 'ellipsis' }}>{h.hosts}</span><span className="g m" style={cut}>{h.keyType} {h.sha256}</span><Btn onClick={() => void attempt(api.ForgetHost(h.line, h.sha256)).then(read)}>Forget</Btn></div>)}
      {list && !list.length && <span className="g">None yet.</span>}
    </>
  );
}

function Passwords() {
  const v = useApp((s) => s.cfg.vault);
  const [p, setP] = useState('');
  const [q, setQ] = useState('');
  return (
    <>
      <span>{v.items} passwords are saved. {v.mode === 'passphrase' ? 'They are encrypted with your passphrase.' : 'They are encrypted with a key in the keyring of this computer.'}</span>
      {v.error && <span className="bad">{v.error}</span>}
      {!v.locked && <>
        <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}><Field label={v.mode === 'passphrase' ? 'New passphrase' : 'Protect with a passphrase instead'} style={{ flex: '1 1 200px' }}><Text type="password" value={p} onChange={setP} /></Field><Field label="Again" style={{ flex: '1 1 200px' }}><Text type="password" value={q} onChange={setQ} /></Field></div>
        <div style={{ display: 'flex', gap: 8 }}><Btn pri disabled={!p || p !== q} onClick={() => void attempt(api.VaultPassphrase(p).then(() => true)).then((ok) => ok && (setP(''), setQ(''), toast('The passphrase is set')))}>Set passphrase</Btn>{p && q && p !== q && <span className="warn">They differ.</span>}</div>
      </>}
      <div style={{ borderTop: '1px solid var(--line)', paddingTop: 14 }}><Btn onClick={() => set({ popup: { kind: 'confirm', title: 'Delete all saved passwords?', text: 'They cannot be brought back. Sessions stay.', ok: 'Delete', danger: true, run: () => void attempt(api.VaultReset()) } })}>Delete all passwords</Btn></div>
    </>
  );
}
