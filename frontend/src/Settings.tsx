import { Fragment, useEffect, useState, type ReactNode } from 'react';
import { Logins, SSHKeys } from './Access';
import { api, type KnownHost, type LogFile, type Logs, type RevocationList, type Settings as Values, type Trigger, type X509Authority } from './api';
import { chord } from './chord';
import { commands, keysOf } from './commands';
import { FontPick, FontSample } from './FontPick';
import { windowFonts } from './fonts';
import { openMenu } from './menu';
import { PatternEditor } from './regex/PatternEditor';
import { charsets } from './SessionDialog';
import { attempt, saveSettings, set, toast, useApp } from './state';
import { Btn, Field, Ic, Modal, Select, Switch, Text, type Icon } from './ui';
import { Passwords } from './Vault';

type Page = 'terminal' | 'mouse' | 'connections' | 'keys' | 'logging' | 'vault' | 'logins' | 'sshkeys' | 'hosts' | 'authorities' | 'triggers' | 'snippets';
const pages: ([Page, string, Icon] | null)[] = [
  ['terminal', 'Terminal', 'script'], ['mouse', 'Mouse and paste', 'copy'], ['connections', 'Connections', 'link'], ['keys', 'Shortcuts', 'edit'], ['logging', 'Logs', 'files'], null,
  ['vault', 'Passwords', 'lock'], ['logins', 'Logins', 'unlock'], ['sshkeys', 'SSH keys', 'key'], ['hosts', 'Known hosts', 'server'], ['authorities', 'Certificates', 'shield'], null,
  ['triggers', 'Triggers', 'bell'], ['snippets', 'Snippets', 'snippet'],
];
const onOff: [string, string][] = [['on', 'On'], ['off', 'Off']];
const nums = (list: number[], now: number): [string, string][] => [...new Set([...list, now])].sort((a, b) => a - b).map((n) => [String(n), n.toLocaleString()]);
const Row = ({ children }: { children: ReactNode }) => <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>{children}</div>;
const Head = ({ children, note }: { children: ReactNode; note?: ReactNode }) => <div className="sub"><h2 className="h">{children}</h2>{note && <span className="g">{note}</span>}</div>;

export function SettingsDialog({ first }: { first: string }) {
  const cfg = useApp((s) => s.cfg);
  const look = useApp((s) => s.look);
  const [page, setPage] = useState(first);
  const v = cfg.settings;
  const t = v.terminal;
  const put = (p: Partial<Values>) => saveSettings(p);
  const term = (p: Partial<Values['terminal']>) => put({ terminal: { ...t, ...p } });
  const log = (p: Partial<Values['logging']>) => put({ logging: { ...v.logging, ...p } });
  return (
    <Modal title="Settings" width={920} onClose={() => set({ dialog: null })} foot={<><span className="g cut" title={cfg.dir} style={{ flex: 1 }}>GigaPuTTY {cfg.version}. Everything is kept in {cfg.dir}{cfg.policy.off?.length ? <span title={`${cfg.policy.source}\n${cfg.policy.off.join('\n')}`}>. Your administrator has turned off {cfg.policy.off.length === 1 ? 'one feature' : `${cfg.policy.off.length} features`}</span> : null}</span><Btn pri onClick={() => set({ dialog: null })}>Done</Btn></>}>
      <div className="pages">
        <nav aria-label="Settings">{pages.map((p, i) => (p ? <button type="button" key={p[0]} className={'nav' + (page === p[0] ? ' y' : '')} aria-current={page === p[0]} onClick={() => setPage(p[0])}><Ic n={p[2]} s={14} />{p[1]}</button> : <div key={i} className="rule" />))}</nav>
        <div className="page" key={page}>
          {page === 'terminal' && <>
            <Row>
              <Field label="Font" style={{ flex: '1 1 220px' }}><FontPick value={t.fontFamily ?? ''} onChange={(fontFamily) => term({ fontFamily })} /></Field>
              <Field label="Size" style={{ flex: '0 0 84px' }}><Select label="Size" value={String(t.fontSize ?? 13)} options={nums([8, 9, 10, 11, 12, 13, 14, 15, 16, 18, 20, 24, 28, 36], t.fontSize ?? 13)} onChange={(n) => term({ fontSize: +n })} /></Field>
              <Field label="Line height" style={{ flex: '0 0 100px' }}><Select label="Line height" value={String(t.lineHeight ?? 1.15)} options={['1', '1.1', '1.15', '1.2', '1.3', '1.4', '1.6'].map((n) => [n, n])} onChange={(n) => term({ lineHeight: +n })} /></Field>
              <Field label="Letter spacing" style={{ flex: '0 0 110px' }}><Select label="Letter spacing" value={String(t.letterSpacing ?? 0)} options={[['0', 'Normal'], ['1', '1 pixel'], ['2', '2 pixels'], ['3', '3 pixels']]} onChange={(n) => term({ letterSpacing: +n })} /></Field>
            </Row>
            <FontSample font={t.fontFamily} size={t.fontSize} height={t.lineHeight} spacing={t.letterSpacing} />
            <Row>
              <Field label="Cursor" style={{ flex: '1 1 120px' }}><Select label="Cursor" value={t.cursorStyle ?? 'block'} options={[['block', 'Block'], ['bar', 'Bar'], ['underline', 'Underline']]} onChange={(cursorStyle) => term({ cursorStyle })} /></Field>
              <Field label="Cursor blinks" style={{ flex: '1 1 100px' }}><Select label="Cursor blinks" value={t.cursorBlink ?? 'on'} options={onOff} onChange={(cursorBlink) => term({ cursorBlink })} /></Field>
              <Field label="Bell" style={{ flex: '1 1 110px' }}><Select label="Bell" value={v.bellStyle} options={[['visual', 'Flash'], ['sound', 'Sound'], ['none', 'Nothing']]} onChange={(bellStyle) => put({ bellStyle })} /></Field>
              <Field label="Lines kept" style={{ flex: '1 1 120px' }}><Select label="Lines kept" value={String(t.scrollback ?? 20000)} options={nums([2000, 10000, 20000, 50000, 200000], t.scrollback ?? 20000)} onChange={(n) => term({ scrollback: +n })} /></Field>
            </Row>
            <Head note="A session can have its own. Old devices sometimes need that.">What the other side sees</Head>
            <Row>
              <Field label="Terminal type" style={{ flex: '1 1 150px' }}><Select label="Terminal type" value={t.type ?? 'xterm-256color'} options={['xterm-256color', 'xterm', 'vt220', 'vt100', 'linux', 'ansi'].map((n) => [n, n])} onChange={(type) => term({ type })} /></Field>
              <Field label="Character set" style={{ flex: '1 1 130px' }}><Select label="Character set" value={t.encoding ?? 'utf-8'} options={charsets} onChange={(encoding) => term({ encoding })} /></Field>
              <Field label="Backspace sends" style={{ flex: '1 1 130px' }}><Select label="Backspace sends" value={t.backspace ?? 'del'} options={[['del', 'Delete, 127'], ['bs', 'Ctrl+H, 8']]} onChange={(backspace) => term({ backspace })} /></Field>
            </Row>
            <Head>The window</Head>
            <Row>
              <Field label="Font of the window" style={{ flex: '0 1 300px' }}><Select label="Font of the window" value={look.font ?? ''} options={windowFonts.map(([id, name, css]) => [id, name, { look: { fontFamily: css } }])} onChange={(font) => set({ look: { ...look, font } })} /></Field>
            </Row>
            <Switch on={v.overAnsi} onChange={(overAnsi) => put({ overAnsi })}>Highlight text that the server colored itself, too</Switch>
            <Switch on={v.restoreTabs} onChange={(restoreTabs) => put({ restoreTabs })}>Open the sessions and workspaces of last time when the program starts. Each connects when it is first shown</Switch>
          </>}
          {page === 'mouse' && <>
            <Row>
              <Field label="Right click in a terminal" style={{ flex: '1 1 220px' }}><Select label="Right click" value={v.rightClick} options={[['menu', 'Shows a menu'], ['paste', 'Copies the selection, else pastes']]} onChange={(rightClick) => put({ rightClick })} /></Field>
              <Field label="Middle click" style={{ flex: '1 1 150px' }}><Select label="Middle click" value={v.middleClick} options={[['paste', 'Pastes'], ['none', 'Does nothing']]} onChange={(middleClick) => put({ middleClick })} /></Field>
            </Row>
            <span className="g">{v.rightClick === 'paste' ? 'Ctrl + right click shows the menu.' : 'Shift + right click pastes. The menu has a switch for this too.'}</span>
            <Field label="Look at a text before it is pasted" style={{ maxWidth: 360 }}><Select label="Look at a text before it is pasted" value={v.pasteGuard} options={[['multiline', 'When it has a line break, which runs it'], ['always', 'Always'], ['production', 'When it has a line break, only in production']]} onChange={(pasteGuard) => put({ pasteGuard })} /></Field>
            <Field label="Characters that end a word on double click" style={{ maxWidth: 360 }}><Text mono value={v.wordChars} onChange={(wordChars) => put({ wordChars })} /></Field>
            <Switch on={v.copyOnSelect} onChange={(copyOnSelect) => put({ copyOnSelect })}>Copy as soon as a text is selected</Switch>
          </>}
          {page === 'connections' && <>
            <Row>
              <Field label="Encryption for sessions without a choice of their own" style={{ flex: '2 1 300px' }}><Select label="Encryption" value={v.algorithms} options={[['modern', 'Modern: strong algorithms only'], ['standard', 'Standard: asks before weak ones'], ['legacy', 'Everything: also DES, group1, DSA, MD5']]} onChange={(algorithms) => put({ algorithms })} /></Field>
              <Field label="A server that does not answer" style={{ flex: '1 1 200px' }}><Select label="A server that does not answer" value={String(v.connectSec)} options={[['15', 'Try for 15 s'], ['30', 'Try for 30 s'], ['60', 'Try for a minute'], ['120', 'Try for 2 minutes'], ['300', 'Try for 5 minutes'], ['-1', 'Try until I stop it']]} onChange={(n) => put({ connectSec: +n })} /></Field>
            </Row>
            {v.algorithms === 'legacy' && <span className="warn">Then nothing warns you when a server offers weak encryption. Choose it for single sessions where that is possible.</span>}
            <Row>
              <Field label="Keep idle connections open" style={{ flex: '1 1 200px' }}><Select label="Keep idle connections open" value={String(v.keepAlive.seconds ?? 0)} options={[['0', 'Off'], ['30', 'Every 30 s'], ['60', 'Every minute'], ['300', 'Every 5 minutes']]} onChange={(n) => put({ keepAlive: { ...v.keepAlive, seconds: +n } })} /></Field>
              <Field label="By sending, empty for a packet nobody sees" style={{ flex: '1 1 200px' }}><Text mono value={v.keepAlive.send ?? ''} onChange={(send) => put({ keepAlive: { ...v.keepAlive, send } })} /></Field>
            </Row>
            <Field label="When a session ends" style={{ maxWidth: 360 }}><Select label="When a session ends" value={v.onEnd || 'auto'} options={[['auto', 'Close shells of this computer, keep the others'], ['stay', 'Keep its tile'], ['close', 'Close its tile']]} onChange={(onEnd) => put({ onEnd })} /></Field>
            <Switch on={v.confirmClose} onChange={(confirmClose) => put({ confirmClose })}>Ask before a connected session is closed</Switch>
          </>}
          {page === 'logging' && <>
            <Row>
              <Field label="Log every session" style={{ flex: '0 0 130px' }}><Select label="Log every session" value={v.logging.auto ?? 'off'} options={onOff} onChange={(auto) => log({ auto })} /></Field>
              <Field label="File. %N name, %H host, %Y-%M-%D date, %h%m%s time" style={{ flex: '1 1 300px' }}><Text mono value={v.logging.path ?? ''} onChange={(path) => log({ path })} /></Field>
            </Row>
            <Row>
              <Field label="Content" style={{ flex: '1 1 200px' }}><Select label="Content" value={v.logging.format ?? 'clean'} options={[['clean', 'Clean text'], ['raw', 'Everything, with control codes'], ['cast', 'Recording to play back']]} onChange={(format) => log({ format })} /></Field>
              <Field label="Time before every line" style={{ flex: '1 1 160px' }}><Select label="Time before every line" value={v.logging.timestamps ?? 'off'} options={onOff} onChange={(timestamps) => log({ timestamps })} /></Field>
              <Field label="When the file exists" style={{ flex: '1 1 160px' }}><Select label="When the file exists" value={v.logging.overwrite ?? 'off'} options={[['off', 'Add to it'], ['on', 'Replace it']]} onChange={(overwrite) => log({ overwrite })} /></Field>
            </Row>
            <LogFiles />
          </>}
          {page === 'triggers' && <Triggers />}
          {page === 'snippets' && <Snippets />}
          {page === 'keys' && <Keys />}
          {page === 'hosts' && <Hosts />}
          {page === 'authorities' && <Authorities v={v.authorities} put={(p) => put({ authorities: { ...v.authorities, ...p } })} />}
          {page === 'logins' && <Logins />}
          {page === 'sshkeys' && <SSHKeys />}
          {page === 'vault' && <Passwords minutes={v.vaultLockMin} setMinutes={(vaultLockMin) => put({ vaultLockMin })} />}
        </div>
      </div>
    </Modal>
  );
}

const bytes = (n: number) => (n < 1024 ? `${n} B` : n < 1024 ** 2 ? `${(n / 1024).toFixed(0)} KB` : n < 1024 ** 3 ? `${(n / 1024 ** 2).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(1)} GB`);

/** The logs that are on this computer, to delete some or all of them. */
function LogFiles() {
  const [all, setAll] = useState<Logs | null>(null);
  const [marked, setMarked] = useState<string[]>([]);
  const [find, setFind] = useState('');
  const read = () => void attempt(api.Logs()).then((l) => l && (setAll(l), setMarked([])));
  useEffect(read, []);
  if (!all) return null;
  const list = all.files ?? [];
  const f = find.toLowerCase();
  const hits = list.filter((x) => `${x.session} ${x.path}`.toLowerCase().includes(f));
  const free = hits.filter((x) => !x.open);
  const picked = free.filter((x) => marked.includes(x.path));
  const wipe = (files: LogFile[]) => {
    const size = files.reduce((n, x) => n + x.size, 0);
    set({ popup: { kind: 'confirm', title: files.length === 1 ? 'Delete this log?' : `Delete ${files.length} logs?`, text: `${bytes(size)} on this computer. They cannot be brought back.`, ok: 'Delete', danger: true, run: () => void attempt(api.DeleteLogs(files.map((x) => x.path))).then((n) => (n && toast(n === 1 ? 'One log is deleted' : `${n} logs are deleted`), read())) } });
  };
  return (
    <>
      <Head note={list.length ? `${list.length === 1 ? 'One file' : `${list.length} files`}, ${bytes(list.reduce((n, x) => n + x.size, 0))}. New ones go to ${all.folder}` : `None yet. They go to ${all.folder}`}>Logs on this computer</Head>
      {list.length > 0 && <>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          <Text label="Filter" placeholder="Filter" value={find} onChange={setFind} style={{ flex: '0 1 220px', height: 29 }} />
          <span style={{ flex: 1 }} />
          {picked.length > 0 && <Btn onClick={() => wipe(picked)}>Delete the {picked.length === 1 ? 'chosen one' : `${picked.length} chosen`}…</Btn>}
          <Btn disabled={!free.length} onClick={() => wipe(free)}>{f ? `Delete the ${free.length} shown…` : 'Delete all…'}</Btn>
        </div>
        <div className="list" role="list" aria-label="Logs">
          {hits.map((x) => (
            <label key={x.path} role="listitem" title={x.path}>
              <input type="checkbox" disabled={x.open} checked={marked.includes(x.path)} onChange={(e) => setMarked(e.target.checked ? [...marked, x.path] : marked.filter((p) => p !== x.path))} />
              <span className="cut" style={{ flex: '0 1 170px' }}>{x.session}</span><span className="g m cut" style={{ flex: 1, fontSize: 12 }}>{x.path.startsWith(all.folder) ? x.path.slice(all.folder.length + 1) : x.path}</span>
              <span className="g" style={{ whiteSpace: 'nowrap' }}>{x.open ? 'being written' : new Date(x.time).toLocaleDateString()}</span><span className="g" style={{ width: 62, textAlign: 'right' }}>{bytes(x.size)}</span>
            </label>
          ))}
          {!hits.length && <div className="g">Nothing fits.</div>}
        </div>
      </>}
      <div className="entry"><span style={{ flex: 1 }}>Record of what was done with other tools <span className="g">{all.activity ? bytes(all.activity) : 'is empty'}</span></span><Btn disabled={!all.activity} onClick={() => set({ popup: { kind: 'confirm', title: 'Empty the record?', text: 'Who started which job, plan or change from here is forgotten.', ok: 'Empty it', danger: true, run: () => void attempt(api.ClearActivity()).then(read) } })}>Empty it…</Btn></div>
      <span className="g">Deleting removes the files from the disk. It does not overwrite what lay there: on a disk that is not encrypted, special tools can sometimes still find parts of it.</span>
    </>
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
  const [find, setFind] = useState('');
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const order = ['Sessions', 'Terminal', 'Tiles', 'Window'];
  const hits = [...commands].sort((a, b) => order.indexOf(a.group) - order.indexOf(b.group)).filter((c) => words.every((w) => `${c.name} ${keysOf(c, s)}`.toLowerCase().includes(w)));
  return (
    <div>
      <p className="g" style={{ margin: '0 0 8px' }}>Click a shortcut and press the new keys. Delete removes it. A key that is used here does not reach the server: press Esc and then the letter when a program there needs Alt with that letter. Alt+B, Alt+F and Alt+D stay free, because shells move and delete by words with them.</p>
      <Text label="Find a shortcut" placeholder="Find a command or a key" value={find} onChange={setFind} />
      {!hits.length && <p className="g">Nothing found.</p>}
      {hits.map((c, n) => {
        const k = keysOf(c, s);
        const other = owner(k, c.id);
        return (
          <Fragment key={c.id}>{c.group !== hits[n - 1]?.group && <h3 className="h" style={{ margin: '16px 0 2px' }}>{c.group}</h3>}<div style={line}>
            <span style={{ flex: 1 }}>{c.name}{c.also && !(c.id in map) && <span className="g"> also {c.also.join(', ')}</span>}{other && <span className="warn"> also used by {other.name}</span>}</span>
            {c.id in map && <Btn onClick={() => change(c.id, null)}>Reset</Btn>}
            <input className="f m" readOnly aria-label={`Shortcut for ${c.name}`} value={k} placeholder="None" onKeyDown={(e) => {
              if ((e.key === 'Tab' && !e.ctrlKey) || e.key === 'Escape') return;
              e.preventDefault();
              e.stopPropagation();
              if (e.key === 'Delete' || e.key === 'Backspace') return change(c.id, '');
              const n = chord(e.nativeEvent);
              if (n) change(c.id, n === c.keys ? null : n);
            }} style={{ width: 190, height: 28, fontSize: 12 }} />
          </div></Fragment>
        );
      })}
    </div>
  );
}

const onDay = (t: number) => new Date(t * 1000).toLocaleDateString();

function Authorities({ v, put }: { v: Values['authorities']; put: (p: Partial<Values['authorities']>) => void }) {
  const [list, setList] = useState<X509Authority[] | null>(null);
  const [lists, setLists] = useState<RevocationList[]>([]);
  const [bad, setBad] = useState('');
  const [path, setPath] = useState(v.lists ?? '');
  const read = () => void attempt(api.X509Authorities()).then((l) => setList(l ?? []));
  useEffect(read, []);
  useEffect(() => {
    let live = true;
    setBad('');
    if (!v.lists) return setLists([]);
    api.RevocationLists(v.lists).then((l) => live && setLists(l ?? []), (e) => live && (setLists([]), setBad(e.message)));
    return () => void (live = false);
  }, [v.lists]);
  const use = (lists: string) => (setPath(lists), put({ lists: lists.trim() || undefined }));
  if (!list) return null;
  return (
    <>
      <span className="g">A server with an X.509 certificate needs no question when an authority that you trust has signed it, and it is for the name or address you connect to. All of it is checked on this computer, nothing is fetched.</span>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}><h2 className="h" style={{ flex: 1 }}>Authorities that you trust</h2><Btn icon="plus" onClick={() => void attempt(api.PickFiles('Certificates of authorities', false)).then(async (p) => {
        if (!p?.[0]) return;
        const n = await attempt(api.AddX509Authority(p[0]));
        if (n !== undefined) (toast(n === 0 ? 'You trust it already' : n === 1 ? 'You trust this authority now' : `You trust ${n} more authorities now`), read());
      })}>Add from a file…</Btn></div>
      {list.length ? <div className="list" role="list" aria-label="Authorities">
        {list.map((a) => (
          <div key={a.id} role="listitem" title={`SHA-256 ${a.id}`}>
            <span className="cut" style={{ flex: 1 }}>{a.subject}{a.issuer !== a.subject && <span className="g">, signed by {a.issuer}</span>}</span>
            <span className={a.expired ? 'warn' : 'g'} style={{ whiteSpace: 'nowrap', fontSize: 12.5 }}>{a.expired ? 'expired' : 'until'} {onDay(a.until)}</span>
            <Btn label={`Forget ${a.subject}`} onClick={() => set({ popup: { kind: 'confirm', title: `Stop trusting ${a.subject}?`, text: 'Servers that it vouches for show their key again at the next connection.', ok: 'Stop trusting it', danger: true, run: () => void attempt(api.ForgetX509Authority(a.id)).then(read) } })}>Forget</Btn>
          </div>
        ))}
      </div> : <span className="g">None yet. PEM, DER and P7B files do.</span>}
      <Switch on={!!v.system} onChange={(system) => put({ system: system || undefined })}>Also trust the authorities of this computer</Switch>
      {v.system && <span className="g">These are the ones your organization installed, and the public ones that vouch for websites.</span>}
      <Head note="The files your authority publishes. They are read again when they change.">Revoked certificates</Head>
      <div style={{ display: 'flex', gap: 8, alignItems: 'flex-end' }}>
        <Field label="A revocation list, or a folder with .crl files" style={{ flex: 1 }}><input className="f m" value={path} placeholder="None" spellCheck={false} onChange={(e) => setPath(e.target.value)} onBlur={() => path !== (v.lists ?? '') && use(path)} onKeyDown={(e) => e.key === 'Enter' && use(path)} /></Field>
        <Btn style={{ height: 31 }} onClick={() => void attempt(api.PickFiles('Revocation list', false)).then((p) => p?.[0] && use(p[0]))}>File…</Btn>
        <Btn style={{ height: 31 }} onClick={() => void attempt(api.PickDir('Folder with revocation lists')).then((p) => p && use(p))}>Folder…</Btn>
      </div>
      {bad && <span className="bad">{bad}. Until this works, servers with certificates are refused.</span>}
      {v.lists && !bad && !lists.length && <span className="warn">There is no revocation list in it.</span>}
      {lists.length > 0 && <div className="list" role="list" aria-label="Revocation lists">
        {lists.map((l) => (
          <div key={l.file} role="listitem">
            <span className="cut" title={l.file} style={{ flex: 1 }}>{l.issuer ?? l.file}{l.issuer && <span className="g">, {l.entries === 0 ? 'nothing revoked' : l.entries === 1 ? 'one certificate revoked' : `${l.entries.toLocaleString()} certificates revoked`}</span>}</span>
            {l.problem && <span className={l.issuer ? 'warn' : 'bad'}>{l.issuer ? l.problem : `${l.problem}. Servers with certificates are refused.`}</span>}
            {l.until && l.issuer && <span className={l.old ? 'warn' : 'g'} style={{ whiteSpace: 'nowrap', fontSize: 12.5 }}>{l.old ? 'the next one was due' : 'next one due'} {onDay(l.until)}</span>}
          </div>
        ))}
      </div>}
      <Switch on={!!v.needList} onChange={(needList) => put({ needList: needList || undefined })}>Trust a certificate only when a current list covers it and the authorities above it</Switch>
    </>
  );
}

function Hosts() {
  const [list, setList] = useState<KnownHost[] | null>(null);
  const [find, setFind] = useState('');
  const [own, setOwn] = useState<{ hosts: string; key: string } | null>(null);
  const read = () => void attempt(api.KnownHosts()).then((l) => setList(l ?? []));
  useEffect(read, []);
  if (!list) return null;
  const f = find.toLowerCase();
  const hits = list.filter((h) => `${h.hosts} ${h.keyType} ${h.sha256}`.toLowerCase().includes(f));
  const servers = list.filter((h) => !h.authority && !h.revoked).length;
  const authorities = list.filter((h) => h.authority).length;
  const wipe = (all: boolean) => set({ popup: { kind: 'confirm', title: all ? 'Forget all of them, also the authorities?' : servers === 1 ? 'Forget the only known server?' : `Forget all ${servers} servers?`, text: 'At the next connection each server shows its key again. Compare it then: at that moment nothing else tells you that it is the right server.', ok: 'Forget all', danger: true, run: () => void attempt(api.ForgetHosts(all)).then((n) => (n !== undefined && toast(n === 1 ? 'One key is forgotten' : `${n} keys are forgotten`), read())) } });
  return (
    <>
      <span className="g">The keys of servers that you trusted. When a server shows another one, you get a warning.</span>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <Text label="Filter" placeholder="Filter by name, address or key" value={find} onChange={setFind} style={{ flex: '0 1 260px', height: 29 }} />
        <span className="g" style={{ flex: 1 }}>{f ? `${hits.length} of ${list.length}` : ''}</span>
        <Btn icon="plus" onClick={() => setOwn({ hosts: '', key: '' })}>Authority</Btn>
        <Btn disabled={!list.length} onClick={(e) => (authorities ? openMenu(e.currentTarget, 'Forget', [{ name: servers ? `The ${servers} servers` : 'No servers', off: !servers, run: () => wipe(false) }, { name: 'The authorities as well', danger: true, run: () => wipe(true) }]) : wipe(false))}>Forget all…</Btn>
      </div>
      {own && (
        <div className="box" role="group" aria-label="Authority">
          <span className="g">An SSH authority signs the keys of servers. Trust it once and its servers need no question of their own.</span>
          <Field label="Servers it may vouch for"><Text auto mono value={own.hosts} placeholder="*.example.com,10.20.*" onChange={(hosts) => setOwn({ ...own, hosts })} /></Field>
          <Field label="Its public key"><Text mono value={own.key} placeholder="ssh-ed25519 AAAA…" onChange={(key) => setOwn({ ...own, key })} /></Field>
          <div style={{ display: 'flex', gap: 8 }}><Btn pri disabled={!own.hosts.trim() || !own.key.trim()} onClick={() => void attempt(api.AddAuthority(own.hosts.trim(), own.key.trim()).then(() => true)).then((ok) => ok && (setOwn(null), read()))}>Trust it</Btn><Btn onClick={() => setOwn(null)}>Cancel</Btn></div>
        </div>
      )}
      {list.length > 0 && <div className="list grow" role="list" aria-label="Known hosts">
        {hits.map((h) => (
          <div key={h.line} role="listitem">
            <span className="m cut" title={h.hosts} style={{ fontSize: 12.5, flex: '0 1 270px' }}>{h.hosts}</span>
            <span className="g" style={{ whiteSpace: 'nowrap', fontSize: 12.5 }}>{h.authority ? 'authority, ' : h.revoked ? 'revoked, ' : ''}{h.keyType}</span>
            <span className="g m cut" title={h.sha256} style={{ flex: 1, fontSize: 12 }}>{h.sha256}</span>
            <Btn onClick={() => void attempt(api.ForgetHost(h.line, h.sha256)).then(read)}>Forget</Btn>
          </div>
        ))}
        {!hits.length && <div className="g">Nothing fits.</div>}
      </div>}
      {!list.length && <span className="g">None yet.</span>}
    </>
  );
}
