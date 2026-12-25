// The Python that scripts use, and the libraries added for them. They come
// from a folder of files, so a computer without a network works the same.
import { useEffect, useState } from 'react';
import { api, type Library, type LibraryPlan, type PythonInfo } from './api';
import { attempt, saveSettings, set, toast, useApp } from './state';
import { copy } from './bridge';
import { Btn, IconBtn, Modal } from './ui';

const cell = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 } as const;
const count = (n: number) => `${n} ${n === 1 ? 'library' : 'libraries'}`;

export function Libraries({ onClose }: { onClose: () => void }) {
  const off = useApp((s) => s.cfg.policy.off) ?? [];
  const [py, setPy] = useState<PythonInfo | null>(null);
  const [busy, setBusy] = useState('Looking for Python');
  const [plan, setPlan] = useState<LibraryPlan | null>(null);
  const work = async <T,>(what: string, p: Promise<T>) => {
    setBusy(what);
    const x = await attempt(p);
    setBusy('');
    return x;
  };
  const read = () => work('Looking for Python', api.Python()).then((x) => x && setPy(x));
  useEffect(() => void read(), []);
  const list = py?.packages ?? [];
  const locked = off.includes('python') || off.includes('libraries');
  const add = async () => {
    const dir = await attempt(api.PickDir('Choose the folder with the .whl files'));
    if (!dir) return;
    const p = await work('Reading the folder', api.PlanLibraries(dir));
    if (!p) return;
    if (p.items?.length) setPlan(p);
    else toast('Everything in this folder is installed already.');
    void read();
  };
  const install = async () => {
    const n = plan!.items!.length;
    const done = await work(`Installing ${count(n)}`, api.InstallLibraries(plan!.id).then(() => true));
    setPlan(null);
    if (done) toast(`${count(n)} installed`);
    void read();
  };
  const python = async () => {
    const p = (await attempt(api.PickFiles('Choose the Python program', false)))?.[0];
    if (!p) return;
    const go = async () => {
      if (list.length) await attempt(api.ResetLibraries());
      await saveSettings({ pythonPath: p });
      void read();
    };
    if (!list.length) return go();
    set({ popup: { kind: 'confirm', title: 'Use another Python?', text: 'The added libraries belong to the Python that is used now and are removed. Add them again from their folder afterwards.', ok: 'Use it', run: () => void go() } });
  };
  const status = <span className="g" role="status" style={{ flex: 1, alignSelf: 'center' }}>{busy && `${busy}…`}</span>;
  const table = (items: Library[], planned: boolean) => (
    <div className="f libs" role="table" aria-label={planned ? 'What would be installed' : 'Installed libraries'}>
      {items.map((l) => (
        <div key={l.name} role="row" className="lib" style={planned ? { gridTemplateColumns: 'minmax(0,1fr) auto' } : undefined}>
          <span role="cell" style={cell}><strong style={{ fontWeight: 600 }}>{l.name}</strong> <span className="g">{l.wanted ? l.summary : l.name === 'pip' ? 'installs the others' : l.neededBy?.length ? `needed by ${l.neededBy.join(', ')}` : l.summary}</span></span>
          <span role="cell" className="m" style={{ fontSize: 12.5 }}>{l.was ? `${l.was} to ${l.version}` : l.version}</span>
          {!planned && <span role="cell">{l.wanted && !locked && <IconBtn icon="x" size={22} label={`Remove ${l.name}`} onClick={() => void work(`Removing ${l.name}`, api.RemoveLibraries([l.name]).then(() => true)).then(() => read())} />}</span>}
          {planned && <span role="cell" className="g m" style={{ gridColumn: '1/-1', fontSize: 12, marginTop: -4, overflowWrap: 'anywhere', userSelect: 'text' }}>{l.hash}</span>}
        </div>
      ))}
    </div>
  );

  if (plan) {
    const n = plan.items!.length;
    return (
      <Modal width={720} title={n === 1 ? 'Install this library?' : `Install these ${n} libraries?`} onClose={() => !busy && setPlan(null)} onSubmit={() => !busy && void install()} foot={<>{status}<Btn disabled={!!busy} onClick={() => setPlan(null)}>Cancel</Btn><Btn pri type="submit" disabled={!!busy}>{n === 1 ? 'Install it' : `Install all ${n}`}</Btn></>}>
        <span className="g">Below each one is the SHA-256 hash of its file. Scripts that use a library run its code with your account.</span>
        {table(plan.items!, true)}
      </Modal>
    );
  }
  return (
    <Modal width={720} title="Python and its libraries" onClose={onClose} foot={<>{status}<Btn pri onClick={onClose}>Done</Btn></>}>
      <span className="g">JavaScript is built in. Python scripts use the Python of this computer, and the libraries you add here from a folder. None of it needs a network.</span>
      {py && (
        <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
          <span style={{ flex: 1, minWidth: 0 }}>{py.problem ? <span className="warn">{py.problem}.</span> : <><strong style={{ fontWeight: 600 }}>Python {py.version}</strong> <span className="g m" style={{ fontSize: 12.5, overflowWrap: 'anywhere' }}>{py.path}</span></>}</span>
          <Btn disabled={!!busy} onClick={() => void python()}>Choose another…</Btn>
        </div>
      )}
      {locked && <span className="warn">The administrator of this computer has turned this off.</span>}
      {py && !py.problem && !locked && <>
        {list.length > 0 && table(list, false)}
        <div style={{ display: 'flex', gap: 8 }}>
          <Btn icon="plus" disabled={!!busy} onClick={() => void add()}>Add or update from a folder…</Btn>
          <span style={{ flex: 1 }} />
          {list.length > 0 && <Btn disabled={!!busy} onClick={() => set({ popup: { kind: 'confirm', title: 'Remove all added libraries?', text: `This deletes ${py.dir}. Python itself stays.`, ok: 'Remove them', danger: true, run: () => void work('Removing', api.ResetLibraries()).then(read) } })}>Remove all…</Btn>}
        </div>
        {py.fetch && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <span className="g">To fill such a folder, run this on any computer that has a connection, then bring the folder here. Replace NAME, for example with netmiko.</span>
            <div style={{ display: 'flex', gap: 8, alignItems: 'flex-start' }}>
              <code className="f m" style={{ flex: 1, height: 'auto', padding: '8px 11px', fontSize: 12.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', userSelect: 'text' }}>{py.fetch}</code>
              <Btn onClick={() => void copy(py.fetch!)}>Copy</Btn>
            </div>
          </div>
        )}
      </>}
    </Modal>
  );
}
