// The Python that scripts use, and the libraries added for them.
import { Fragment, useEffect, useState } from 'react';
import { api, type Library, type LibraryPlan, type PythonInfo } from './api';
import { attempt, saveSettings, set, toast, useApp } from './state';
import { Btn, Field, IconBtn, Modal, Text } from './ui';

const cell = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 } as const;
const month = (m: string) => new Date(`${m}-15`).toLocaleDateString(undefined, { month: 'long', year: 'numeric' });

export function Libraries({ onClose }: { onClose: () => void }) {
  const off = useApp((s) => s.cfg.policy.off) ?? [];
  const admin = useApp((s) => s.cfg.policy);
  const [py, setPy] = useState<PythonInfo | null>(null);
  const [busy, setBusy] = useState('Looking for Python');
  const [names, setNames] = useState('');
  const [plan, setPlan] = useState<LibraryPlan | null>(null);
  const [open, setOpen] = useState('');
  const [from, setFrom] = useState(false);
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
  const look = async (what: string, l: string[], file = '', folder = '', update = false) => {
    const p = await work(what, api.PlanLibraries(l, file, folder, update));
    if (!p) return;
    if (!p.items?.length) return toast(update ? 'Everything is up to date.' : 'All of it is installed already.');
    setOpen('');
    setPlan(p);
  };
  const install = async () => {
    const n = plan!.items!.length;
    const done = await work(`Installing ${n} ${n === 1 ? 'library' : 'libraries'}`, api.InstallLibraries(plan!.id).then(() => true));
    setPlan(null);
    setOpen('');
    if (done) (setNames(''), toast(`${n} ${n === 1 ? 'library' : 'libraries'} installed`));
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
    set({ popup: { kind: 'confirm', title: 'Use another Python?', text: 'The added libraries belong to the Python that is used now and are removed. Save the list first to add them again.', ok: 'Use it', run: () => void go() } });
  };
  const flawed = (l: Library[]) => l.filter((x) => x.flaws?.length).length;

  const table = (items: Library[], planned: boolean) => (
    <div className="f libs" role="table" aria-label={planned ? 'What would be installed' : 'Installed libraries'}>
      {items.map((l) => {
        const bad = l.flaws?.length ?? 0;
        return (
          <Fragment key={l.name}>
            <div role="row" className="lib">
              <span role="cell" style={cell}><strong style={{ fontWeight: 600 }}>{l.name}</strong> <span className="g">{l.wanted ? l.summary : l.neededBy?.length ? `needed by ${l.neededBy.join(', ')}` : planned ? 'needed by the others' : l.name === 'pip' ? 'installs the others' : l.summary}</span></span>
              <span role="cell" className="m" style={{ fontSize: 12.5 }}>{l.was ? `${l.was} to ${l.version}` : l.version}</span>
              <span role="cell" style={cell}>
                {bad > 0 ? <button type="button" className="warn" aria-expanded={open === l.name} onClick={() => setOpen(open === l.name ? '' : l.name)} style={{ textDecoration: 'underline' }}>{bad} known {bad === 1 ? 'vulnerability' : 'vulnerabilities'}</button>
                  : <span className="g">{l.latest && !planned ? `${l.latest} is out` : l.checked ? 'none known' : 'not checked'}</span>}
              </span>
              <span role="cell" className={planned ? 'g m' : ''} title={planned ? `SHA-256 ${l.hash}` : undefined} style={planned ? { fontSize: 12, textAlign: 'right' } : { textAlign: 'right' }}>{planned ? l.hash?.slice(0, 10) : l.wanted && !locked && <IconBtn icon="x" size={22} label={`Remove ${l.name}`} onClick={() => void work(`Removing ${l.name}`, api.RemoveLibraries([l.name]).then(() => true)).then(() => read())} />}</span>
            </div>
            {open === l.name && l.flaws?.map((f) => (
              <div key={f.id} className="flaw">
                <span style={{ display: 'flex', gap: 10 }}><strong className="m" style={{ fontWeight: 600, fontSize: 12.5 }}>{f.id}</strong><span className="g">{f.fixedIn?.length ? `fixed in ${f.fixedIn.join(', ')}` : 'not fixed yet'}</span></span>
                {f.summary && <span>{f.summary}</span>}
                {f.link && <span className="g m" style={{ fontSize: 12, userSelect: 'text' }}>{f.link}</span>}
              </div>
            ))}
          </Fragment>
        );
      })}
    </div>
  );

  if (plan) {
    const items = plan.items ?? [];
    const bad = flawed(items);
    return (
      <Modal width={760} title={items.length === 1 ? 'Install this library?' : `Install these ${items.length} libraries?`} onClose={() => !busy && setPlan(null)} onSubmit={() => !busy && void install()} foot={<><span className="g" role="status" style={{ flex: 1, alignSelf: 'center' }}>{busy && `${busy}…`}</span><Btn disabled={!!busy} onClick={() => (setPlan(null), setOpen(''))}>Back</Btn><Btn pri type="submit" disabled={!!busy}>{bad ? 'Install them anyway' : items.length === 1 ? 'Install it' : `Install all ${items.length}`}</Btn></>}>
        <span className="g">Exactly these files are installed, each one only if its SHA-256 hash is the one shown. Whoever wrote them can do with your account what you can do, so look at the names.</span>
        {bad > 0 && <span className="warn">{bad === 1 ? 'One of them has' : `${bad} of them have`} known vulnerabilities. Click the number to read about them.</span>}
        {plan.note && <span className="warn">{plan.note}</span>}
        {table(items, true)}
      </Modal>
    );
  }
  return (
    <Modal width={760} title="Python and its libraries" onClose={onClose} foot={<><span className="g" role="status" style={{ flex: 1, alignSelf: 'center' }}>{busy && `${busy}…`}</span><Btn pri onClick={onClose}>Done</Btn></>}>
      <span className="g">GigaPuTTY brings neither Python nor libraries. JavaScript is built in and cannot load any. Python scripts run with the Python of this computer, and what you add here goes into a folder of its own that only your scripts use. Nothing is looked up, installed or updated unless you press a button for it.</span>
      {py && <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
        <span style={{ flex: 1, minWidth: 0 }}>
          {py.problem ? <span className="warn">{py.problem}.</span> : <strong style={{ fontWeight: 600 }}>Python {py.version}</strong>} {!py.problem && <span className="g m" style={{ fontSize: 12.5, overflowWrap: 'anywhere' }}>{py.path}</span>}
          {py.ended && <><br /><span className="warn">This version gets no security fixes since {month(py.ended)}. Install a newer one and choose it here.</span></>}
        </span>
        <Btn disabled={!!busy} onClick={() => void python()}>Choose another…</Btn>
      </div>}
      {locked && <span className="warn">The administrator of this computer has turned this off.</span>}
      {py && !py.problem && !locked && <>
        <div style={{ display: 'flex', gap: 8 }}>
          <Text label="Libraries to add" placeholder="Names, such as netmiko or textfsm==1.1.3" value={names} onChange={setNames} style={{ flex: 1 }} />
          <Btn disabled={!!busy || !names.trim()} onClick={() => void look('Asking the package index', names.split(/[\s,]+(?![=<>!~])/).filter(Boolean))}>Look up</Btn>
          <Btn disabled={!!busy} label="From a list: names or versions, with or without hashes" onClick={() => void attempt(api.PickFiles('Choose a list of libraries', false)).then((f) => void (f?.[0] && look('Reading the list', [], f[0])))}>From a list…</Btn>
          <Btn disabled={!!busy || !names.trim()} label="From a folder: for computers without a connection" onClick={() => void attempt(api.PickDir('Choose the folder with the files')).then((d) => void (d && look('Looking into the folder', names.split(/[\s,]+(?![=<>!~])/).filter(Boolean), '', d)))}>From a folder…</Btn>
        </div>
        {list.length > 0 && <>
          {table(list, false)}
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <Btn disabled={!!busy || !py.data} onClick={() => void work('Looking for updates and known vulnerabilities', api.CheckLibraries()).then((l) => { if (!l) return; setPy({ ...py, packages: l }); const n = flawed(l); toast(n ? `${n} of ${l.length} have known vulnerabilities` : `No known vulnerabilities in ${l.length} libraries`); })}>Check all</Btn>
            <Btn disabled={!!busy} onClick={() => void look('Asking for newer versions', list.filter((l) => l.wanted || l.name === 'pip' || l.flaws?.length).map((l) => l.name), '', '', true)}>Update…</Btn>
            <Btn disabled={!!busy} onClick={() => void attempt(api.PickSave('Save the list of libraries', 'libraries.txt')).then((p) => void (p && attempt(api.SaveLibraryList(p).then(() => toast(`Saved as ${p}`)))))}>Save the list…</Btn>
            <span style={{ flex: 1 }} />
            <Btn disabled={!!busy} onClick={() => set({ popup: { kind: 'confirm', title: 'Remove all added libraries?', text: `This deletes ${py.dir}. Python itself stays.`, ok: 'Remove them', danger: true, run: () => void work('Removing', api.ResetLibraries()).then(read) } })}>Remove all…</Btn>
          </div>
          {py.data && <span className="g">Check all sends the names and versions of these libraries to {new URL(py.data).host}. Nothing else is sent.</span>}
        </>}
        <button type="button" aria-expanded={from} onClick={() => setFrom(!from)} style={{ alignSelf: 'flex-start', textDecoration: 'underline' }} className="g">Where libraries come from</button>
        {from && <Sources index={py.index} data={py.data} fixed={!!(admin.pythonIndex || admin.pythonData)} done={read} />}
      </>}
    </Modal>
  );
}

function Sources({ index, data, fixed, done }: { index: string; data: string; fixed: boolean; done: () => void }) {
  const [i, setI] = useState(index);
  const [d, setD] = useState(data);
  const good = (x: string) => /^https:\/\/[^\s/@]+(\/\S*)?$/.test(x);
  if (fixed) return <span className="g">The administrator of this computer decides this: {index}{data ? `, vulnerabilities from ${data}` : ''}.</span>;
  return (
    <div style={{ display: 'grid', gap: 10 }}>
      <Field label="Package index"><Text mono label="Package index" value={i} onChange={setI} placeholder="https://pypi.org/simple" /></Field>
      <Field label="Known vulnerabilities, empty to look nowhere"><Text mono label="Known vulnerabilities" value={d} onChange={setD} placeholder="https://pypi.org/pypi" /></Field>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <span className="g" style={{ flex: 1 }}>A mirror inside your network works as well. The address must start with https:// and hold no password.</span>
        <Btn disabled={!good(i) || (!!d && !good(d)) || (i === index && d === data)} onClick={() => void saveSettings({ pythonIndex: i === 'https://pypi.org/simple' ? '' : i, pythonData: d || 'off' }).then(done)}>Use these</Btn>
      </div>
    </div>
  );
}
