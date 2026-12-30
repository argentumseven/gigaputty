// Files on this computer and on the server of a tab, side by side. Works the
// same over SFTP, FTP and FTPS. Devices without them get SCP, TFTP and the
// transfers through the terminal.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, type Entry, type Listing, type TabInfo } from './api';
import { copy, when } from './bridge';
import { attempt, focused, get, set, toast, useApp } from './state';
import { Btn, Field, Ic, IconBtn, Modal, Select, Text } from './ui';

export const filesOnly = (t?: TabInfo | null) => !!t && ['sftp', 'ftp', 'ftps'].includes(t.session.protocol);
const canBrowse = (t?: TabInfo | null) => t?.state === 'open' && (filesOnly(t) || t.session.protocol === 'ssh');

/** A connection, which is another one after the next sign-in. */
const connection = (t: TabInfo) => `${t.id} ${t.since ?? 0}`;
/** Asks a server for its files. A terminal session never does that by itself: some devices log it, refuse it or hang up. */
export function browse(t?: TabInfo | null) {
  if (t && canBrowse(t) && !get().browsing.includes(connection(t))) set((s) => ({ browsing: [...s.browsing, connection(t)].slice(-200) }));
}

export const size = (n: number) => {
  if (n < 1000) return `${n} B`;
  const i = Math.min(4, Math.floor(Math.log10(n) / 3));
  const v = n / 1000 ** i;
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${['', 'KB', 'MB', 'GB', 'TB'][i]}`;
};

interface Side { list: Listing | null; error: string; busy: boolean; picked: string[]; open: (dir: string) => void; pick: (names: string[]) => void }
function useSide(read: ((dir: string) => Promise<Listing>) | null, key: string): Side {
  const [list, setList] = useState<Listing | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [picked, pick] = useState<string[]>([]);
  const latest = useRef(0);
  const open = useCallback((dir: string) => {
    if (!read) return;
    const n = ++latest.current;
    setBusy(true);
    read(dir).then((l) => {
      if (n !== latest.current) return;
      setList((old) => {
        if (old?.path !== l.path) pick([]);
        return l;
      });
      setError('');
    }, (e: Error) => n === latest.current && setError(e.message)).finally(() => n === latest.current && setBusy(false));
  }, [key]);
  useEffect(() => {
    setList(null);
    setError('');
    open('');
  }, [key]);
  return { list, error, busy, picked, open, pick };
}

/** As in the styles. */
const rowHeight = 27;
const drawn = 180;

function Column({ name, side, activate, onDrop, mine }: { name: string; side: Side; activate: (e: Entry) => void; onDrop: () => void; mine: 'local' | 'remote' }) {
  const [path, setPath] = useState('');
  const [over, setOver] = useState(false);
  const last = useRef(0);
  const { list, picked } = side;
  useEffect(() => setPath(list?.path ?? ''), [list?.path]);
  const [sort, setSort] = useState<{ by: 'name' | 'size' | 'time'; down: boolean }>({ by: 'name', down: false });
  // Folders stay on top, whatever the order.
  const entries = useMemo(() => (list?.entries ?? []).toSorted((a, b) => Number(b.dir) - Number(a.dir) || (sort.by === 'name' ? a.name.localeCompare(b.name, undefined, { numeric: true }) : a[sort.by] - b[sort.by]) * (sort.down ? -1 : 1)), [list, sort]);
  // Only the rows near what is seen are drawn: a folder of logs can hold thousands of files.
  const [from, setFrom] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => { box.current?.scrollTo(0, 0); setFrom(0); }, [list?.path, sort]);
  // The first click on a size or a time shows the largest or the newest.
  const heading = (by: typeof sort.by, text: string) => (
    <button type="button" className={by === 'size' ? 'num' : undefined} aria-label={`Sort by ${text.toLowerCase()}`} aria-pressed={sort.by === by} onClick={() => (setSort({ by, down: sort.by === by ? !sort.down : by !== 'name' }), (last.current = 0))}>{text}{sort.by === by && <i className={sort.down ? 'down' : 'up'} />}</button>
  );
  const click = (e: React.MouseEvent, i: number) => {
    const n = entries[i].name;
    if (e.shiftKey) side.pick(entries.slice(Math.min(last.current, i), Math.max(last.current, i) + 1).map((x) => x.name));
    else if (e.ctrlKey || e.metaKey) side.pick(picked.includes(n) ? picked.filter((x) => x !== n) : [...picked, n]);
    else side.pick([n]);
    if (!e.shiftKey) last.current = i;
  };
  const foreign = (e: React.DragEvent) => e.dataTransfer.types.includes(mine === 'local' ? 'x-gp/remote' : 'x-gp/local');
  return (
    <section
      aria-label={name} onDragOver={(e) => foreign(e) && (e.preventDefault(), setOver(true))} onDragLeave={() => setOver(false)} onDrop={(e) => (setOver(false), foreign(e) && (e.preventDefault(), onDrop()))}
      style={{ flex: 1, minWidth: 0, minHeight: 0, display: 'flex', flexDirection: 'column', outline: over ? '2px dashed var(--acc)' : undefined, outlineOffset: -3 }}
    >
      <form onSubmit={(e) => (e.preventDefault(), side.open(path))} style={{ display: 'flex', gap: 6, padding: '9px 10px', alignItems: 'center' }}>
        <strong style={{ fontWeight: 600, flex: 'none', maxWidth: '35%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{name}</strong>
        <IconBtn icon="up" size={27} label={`${name}: folder above`} onClick={() => list && side.open(list.parent || list.path)} />
        <Text mono label={`Folder on ${name}`} value={path} onChange={setPath} style={{ height: 28, fontSize: 12.5 }} />
        <IconBtn icon="again" size={27} label={`${name}: read again`} onClick={() => side.open(list?.path ?? '')} />
      </form>
      <div ref={box} className="filelist" onScroll={(e) => setFrom(Math.max(0, Math.floor(e.currentTarget.scrollTop / rowHeight / 20) * 20 - 40))} style={{ opacity: side.busy ? 0.6 : 1 }}>
        <div className="heads"><span />{heading('name', 'Name')}{heading('size', 'Size')}{heading('time', 'Changed')}<span className="mode">Mode</span></div>
        <div role="listbox" aria-multiselectable aria-label={`Files on ${name}`} style={{ paddingTop: from * rowHeight, paddingBottom: Math.max(0, entries.length - from - drawn) * rowHeight }}>
        {side.error && <p className="bad" style={{ padding: '4px 12px', overflowWrap: 'anywhere' }}>{side.error}</p>}
        {entries.slice(from, from + drawn).map((e, k) => (
          <div
            key={e.name} role="option" aria-selected={picked.includes(e.name)} tabIndex={0} draggable
            aria-posinset={from + k + 1} aria-setsize={entries.length} onClick={(v) => click(v, from + k)} onDoubleClick={() => activate(e)} onKeyDown={(v) => v.key === 'Enter' && activate(e)}
            onDragStart={(v) => (v.dataTransfer.setData(`x-gp/${mine}`, '1'), (v.dataTransfer.effectAllowed = 'copy'), picked.includes(e.name) || side.pick([e.name]))}
            style={{ background: picked.includes(e.name) ? 'var(--sel)' : undefined }}
          >
            <span className={e.dir ? 'info' : 'g'} style={{ display: 'flex' }}><Ic n={e.dir ? 'folder' : 'files'} s={13} /></span>
            <span title={e.name} style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{e.name}{e.link && <span className="g"> →</span>}</span>
            <span className="g num">{e.dir ? '' : size(e.size)}</span>
            <span className="g" style={{ overflow: 'hidden' }}>{when(e.time)}</span>
            <span className="g m mode" style={{ fontSize: 11.5 }}>{e.mode}</span>
          </div>
        ))}
        </div>
        {list && !entries.length && !side.error && <p className="g" style={{ padding: '4px 12px' }}>Empty folder.</p>}
      </div>
    </section>
  );
}

export function Files({ tab }: { tab: TabInfo }) {
  const jobs = useApp((s) => s.jobs);
  const history = useApp((s) => s.history);
  const [policy, setPolicy] = useState('rename');
  const [edit, setEdit] = useState<{ generation: number; path: string; old: string; text: string } | null>(null);
  const local = useSide((d) => api.ListLocal(d), 'local');
  const asked = useApp((s) => s.browsing).includes(connection(tab)) || filesOnly(tab);
  const can = canBrowse(tab) && asked;
  const none = canBrowse(tab) ? `Open the files of ${tab.session.name} first.` : 'There is no connection with file access.';
  const remote = useSide(can ? (d) => api.ListRemote(tab.id, d) : null, `${tab.id} ${can}`);
  const seen = useRef(0);
  // A finished transfer changes one of the lists.
  useEffect(() => {
    if (history.length && seen.current !== history.length) {
      if (local.list) local.open(local.list.path);
      if (remote.list) remote.open(remote.list.path);
    }
    seen.current = history.length;
  }, [history]);
  const join = (dir: string, n: string) => (dir.endsWith('/') ? dir + n : `${dir}/${n}`);
  const there = () => remote.picked.map((n) => join(remote.list!.path, n));
  const here = () => Promise.all(local.picked.map((n) => api.JoinLocal(local.list!.path, n)));
  const upload = async () => local.picked.length && remote.list && attempt(api.Upload(tab.id, await here(), remote.list.path, policy));
  const download = () => remote.picked.length && local.list && attempt(api.Download(tab.id, there(), local.list.path, policy));
  const again = () => remote.list && remote.open(remote.list.path);
  const ask = (title: string, label: string, value: string, run: (v: string) => void) => set({ popup: { kind: 'text', title, label, value, run: (v) => v && run(v) } });
  const one = remote.picked.length === 1 ? remote.list?.entries?.find((e) => e.name === remote.picked[0]) : undefined;
  const openEdit = (p: string) => void attempt(api.ReadRemote(tab.id, p)).then((text) => text !== undefined && setEdit({ generation: tab.generation, path: p, old: text, text }));
  const mine = [...jobs.filter((j) => j.kind === 'transfer'), ...history].slice(0, 30);
  return (
    <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }} className="filepair">
        <Column mine="local" name="This computer" side={local} onDrop={() => void download()} activate={(e) => (e.dir ? void api.JoinLocal(local.list!.path, e.name).then(local.open) : void upload())} />
        <div style={{ flex: '0 0 1px', background: 'var(--line)' }} />
        {can ? <Column mine="remote" name={tab.session.name} side={remote} onDrop={() => void upload()} activate={(e) => (e.dir ? remote.open(join(remote.list!.path, e.name)) : void download())} />
          : canBrowse(tab) ? (
            <div style={{ flex: 1, padding: 14, display: 'flex', flexDirection: 'column', gap: 12, alignItems: 'flex-start' }}>
              <span className="g">{tab.session.name} was not asked for its files. Opening them starts SFTP inside the SSH connection that is there, without a second sign-in.</span>
              <Btn pri onClick={() => browse(tab)}>Open its files</Btn>
            </div>
          )
          : <div style={{ flex: 1, padding: 14 }} className="g">{tab.state !== 'open' ? 'Not connected.' : 'This connection has no file access of its own. Use the transfers below.'}</div>}
      </div>
      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', padding: '9px 10px', borderTop: '1px solid var(--line)', alignItems: 'center' }}>
        <Btn pri why={!can ? none : !local.picked.length && 'Choose files under This computer first.'} onClick={() => void upload()}>Upload</Btn>
        <Btn pri why={!can ? none : !remote.picked.length && `Choose files under ${tab.session.name} first.`} onClick={() => void download()}>Download</Btn>
        <Select label="When a file exists" value={policy} options={[['rename', 'Keep both'], ['overwrite', 'Replace'], ['skip', 'Skip']]} onChange={setPolicy} style={{ width: 108, height: 29 }} />
        <Btn disabled={!can} onClick={() => ask(`New folder on ${tab.session.name}`, 'Name', '', (n) => void attempt(api.MakeRemoteDir(tab.id, join(remote.list!.path, n))).then(again))}>New folder</Btn>
        <Btn disabled={!one} onClick={() => ask(`Rename ${one!.name}`, 'New name', one!.name, (n) => void attempt(api.RenameRemote(tab.id, there()[0], join(remote.list!.path, n))).then(again))}>Rename</Btn>
        <Btn disabled={!one || one.dir} onClick={() => openEdit(there()[0])}>Edit</Btn>
        <Btn disabled={!one} onClick={() => ask(`Permissions of ${one!.name}`, 'Octal, for example 644', '', (n) => void attempt(api.ChmodRemote(tab.id, there()[0], n)).then(again))}>Permissions</Btn>
        <Btn disabled={!remote.picked.length} onClick={() => void copy(there().join('\n')).then(() => toast('Path copied'))}>Copy path</Btn>
        <Btn disabled={!remote.picked.length} onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${remote.picked.length === 1 ? remote.picked[0] : `${remote.picked.length} entries`}?`, text: `On ${tab.session.name}. Folders are deleted with everything in them.`, ok: 'Delete', danger: true, run: () => void attempt(api.DeleteRemote(tab.id, there())).then(again) } })}>Delete</Btn>
        <span style={{ flex: 1 }} />
        <Other tab={tab} />
      </div>
      {mine.length > 0 && (
        <div aria-label="Transfers" role="log" style={{ borderTop: '1px solid var(--line)', maxHeight: '26%', overflow: 'auto', padding: '4px 12px 9px', flex: 'none' }}>
          {mine.map((j) => {
            const part = j.size ? Math.min(1, (j.done ?? 0) / j.size) : 0;
            return (
              <div key={j.id} style={{ padding: '5px 0' }}>
                <div style={{ display: 'flex', gap: 9, whiteSpace: 'nowrap' }}>
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{j.name}</span>
                  <span className="g" style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>{j.state === 'running' ? j.file : ''}</span>
                  {j.state === 'running' ? <><span className="g">{size(j.done ?? 0)}{j.size ? ` of ${size(j.size)}` : ''}</span><button type="button" onClick={() => void api.StopJob(j.id)} style={{ color: 'var(--acc)' }}>Stop</button></>
                    : <span className={j.state === 'done' ? 'good' : 'bad'} title={j.error} style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{j.state === 'done' ? `Done${j.size ? `, ${size(j.size)}` : ''}` : j.error || 'Stopped'}</span>}
                </div>
                {j.state === 'running' && <div role="progressbar" aria-valuenow={Math.round(part * 100)} aria-label={j.name} style={{ height: 4, borderRadius: 2, background: 'var(--line)', marginTop: 4 }}><div style={{ height: 4, borderRadius: 2, width: `${part * 100}%`, background: 'var(--acc)' }} /></div>}
              </div>
            );
          })}
        </div>
      )}
      {edit && (
        <Modal width={820} title={edit.path} onClose={() => (edit.text === edit.old ? setEdit(null) : set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: `${edit.path} is not saved.`, ok: 'Discard', danger: true, run: () => setEdit(null) } }))}
          foot={<><Btn onClick={() => setEdit(null)}>Discard</Btn><Btn pri disabled={edit.text === edit.old} onClick={() => void attempt(api.WriteRemoteAt(tab.id, edit.generation, edit.path, edit.old, edit.text).then(() => true)).then((ok) => ok && (setEdit(null), again(), toast('Saved')))}>Save on {tab.session.name}</Btn></>}>
          <textarea className="f m" aria-label="Content of the file" value={edit.text} onChange={(e) => setEdit({ ...edit, text: e.target.value })} spellCheck={false} style={{ height: '56vh', padding: '9px 11px', fontSize: 12.5, lineHeight: 1.5, resize: 'none', whiteSpace: 'pre' }} />
        </Modal>
      )}
    </div>
  );
}

/** SCP, TFTP and the transfers through the terminal. */
function Other({ tab }: { tab: TabInfo }) {
  const [form, setForm] = useState<{ kind: string; get: boolean } | null>(null);
  const [host, setHost] = useState('');
  const [remote, setRemote] = useState('');
  const start = async (v: string) => {
    const [kind, dir] = v.split(' ');
    if (kind === 'scp' || kind === 'tftp') return setHost(tab.session.host ?? ''), setRemote(''), setForm({ kind, get: dir === 'get' });
    if (dir === 'get') {
      const d = kind === 'xmodem' ? await attempt(api.PickSave('Save the received file as', 'received.bin')) : await attempt(api.PickDir('Save files in'));
      if (d) void attempt(api.ReceiveFiles(tab.id, kind, d));
    } else {
      const p = await attempt(api.PickFiles('Send files', kind !== 'xmodem'));
      if (p?.length) void attempt(api.SendFiles(tab.id, kind, p));
    }
  };
  const run = async () => {
    if (!form) return;
    const name = remote.split(/[/:]/).pop() || 'file';
    if (form.get) {
      const to = await attempt(api.PickSave('Save as', name));
      if (to) void attempt(form.kind === 'scp' ? api.ScpDownload(tab.id, remote, to) : api.TFTPGet(host, remote, to));
    } else {
      const from = (await attempt(api.PickFiles('File to send', false)))?.[0];
      const to = remote || (from ?? '').split(/[/\\]/).pop()!;
      if (from) void attempt(form.kind === 'scp' ? api.ScpUpload(tab.id, from, to) : api.TFTPPut(host, from, to));
    }
    setForm(null);
  };
  const ssh = tab.session.protocol === 'ssh';
  const term = !filesOnly(tab) && tab.state === 'open';
  const pairs: [string, string][] = [...(ssh ? [['scp', 'SCP'] as [string, string]] : []), ['tftp', 'TFTP'], ...(term ? [['zmodem', 'ZMODEM'], ['ymodem', 'YMODEM'], ['xmodem', 'XMODEM']] as [string, string][] : [])];
  return (
    <>
      <Select label="Other ways to copy a file" value="" options={[['', 'Other ways…'], ...pairs.flatMap(([k, n]) => [[`${k} put`, `Send with ${n}`], [`${k} get`, `Fetch with ${n}`]] as [string, string][])]} onChange={(v) => v && void start(v)} style={{ width: 128, height: 29 }} />
      {form && (
        <Modal title={`${form.get ? 'Fetch' : 'Send'} with ${form.kind.toUpperCase()}`} onClose={() => setForm(null)} onSubmit={() => void run()} foot={<><Btn onClick={() => setForm(null)}>Cancel</Btn><Btn pri type="submit" why={form.get && !remote && 'Enter the file on the device first.'}>{form.get ? 'Save as…' : 'Choose file…'}</Btn></>}>
          {form.kind === 'tftp' && <Field label="Address of the device"><Text mono value={host} onChange={setHost} /></Field>}
          <Field label={form.get ? 'File on the device' : 'Name on the device, empty keeps the name'}><Text mono auto placeholder={form.kind === 'scp' ? 'flash:image.bin' : 'startup-config'} value={remote} onChange={setRemote} /></Field>
        </Modal>
      )}
    </>
  );
}

export function FilesPane() {
  const t = useApp(focused);
  const panels = useApp((s) => s.panels);
  return (
    <aside className="tile" aria-label="Files" style={{ width: 'min(46%,760px)', flex: 'none' }}>
      <div className="hd" style={{ height: 40, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, fontSize: 15 }}>Files</strong>
        <span className="g" style={{ flex: 1 }}>{t?.session.name}</span>
        <IconBtn icon="right" label="Hide this pane" onClick={() => set({ panels: { ...panels, pane: null } })} />
      </div>
      {t ? <Files key={t.id} tab={t} /> : <p className="g" style={{ padding: '0 13px' }}>Open a session to see its files.</p>}
    </aside>
  );
}
