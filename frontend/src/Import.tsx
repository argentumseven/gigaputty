import { useState, type ReactNode } from 'react';
import { api, type Result, type Theme } from './api';
import { newId } from './layout';
import { attempt, get, set, toast } from './state';
import { plainOf, themeVars, type CustomTheme } from './themes';
import { Btn, Field, Modal, Text } from './ui';

type Source = [id: string, name: string, text: string, pick: '' | 'file' | 'dir'];
const sources: Source[] = [
  ['putty', 'PuTTY', 'Sessions, host keys and colours that PuTTY stored on this computer.', ''],
  ['reg', 'PuTTY, exported', 'A .reg file from another computer.', 'file'],
  ['ini', 'Configuration folder', 'The settings folder of a terminal that keeps one .ini file per session. Takes sessions, jump hosts, tunnels, buttons, highlighting sets and host keys.', 'dir'],
  ['openssh', 'OpenSSH', 'The hosts in ~/.ssh/config.', ''],
  ['csv', 'Table', 'A .csv file with the columns name, host, port, username, folder and protocol.', 'file'],
];

/** Stored terminal colours as a window theme. They go to the dark or the light side, whichever they fit. */
export function themeFrom(t: Theme, base: string): CustomTheme {
  const c = t.colours ?? {};
  const [r, g, b] = [1, 3, 5].map((i) => parseInt((c.term ?? '#000000').slice(i, i + 2), 16));
  const light = 0.299 * r + 0.587 * g + 0.114 * b > 140;
  const from = themeVars[base] ? base : 'faceplate';
  const plain = plainOf(from).colours;
  return { id: newId(), name: `Colours of ${t.name}`, from, shape: {}, colours: Object.fromEntries(Object.entries(c).map(([k, v]) => [k, light ? [plain[k][0], v] : [v, plain[k][1]]])) };
}

const box = { border: '1px solid var(--line)', borderRadius: 'min(var(--r),7px)', flex: 'none' } as const;
const row = { display: 'flex', gap: 10, alignItems: 'center', padding: '5px 10px', borderTop: '1px solid var(--line)' } as const;
const cut = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } as const;

export function ImportDialog() {
  const [r, setR] = useState<Result | null>(null);
  const [off, setOff] = useState<Set<string>>(new Set());
  const [folder, setFolder] = useState('');
  const close = () => set({ dialog: null });
  const read = async ([id, name, , pick]: Source) => {
    const path = pick === 'file' ? (await attempt(api.PickFiles(name, false)))?.[0] : pick === 'dir' ? await attempt(api.PickDir(name)) : '';
    if (pick && !path) return;
    const x = await attempt(api.ImportSessions(id, path ?? ''));
    if (x) (setR(x), setOff(new Set()));
  };
  if (!r) return (
    <Modal width={680} title="Import" onClose={close} foot={<Btn onClick={close}>Cancel</Btn>}>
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
  const names = new Map(sessions.map((s) => [s.id, s.name]));
  const every = [...sessions.map((x) => x.id), ...bars.flatMap((b, i) => (b.buttons ?? []).map((_, k) => `b${i}.${k}`)), ...rules.map((x) => x.path), ...hosts.map((x) => x.line), ...themes.map((_, i) => `t${i}`)];
  const chosen = every.filter((x) => !off.has(x)).length;

  const add = async () => {
    const list: Result = {
      ...r,
      bars: bars.map((b, i) => ({ ...b, buttons: (b.buttons ?? []).filter((_, k) => !off.has(`b${i}.${k}`)) })).filter((b) => b.buttons.length),
      rules: rules.filter((x) => !off.has(x.path)), hosts: hosts.filter((x) => !off.has(x.line)), themes: [],
    };
    // What went well stays, so that the window closes even when a part failed.
    const all = await attempt(api.AddImport(list, sessions.filter((x) => off.has(x.id)).map((x) => x.id), folder).then(() => true));
    const looks = themes.filter((_, i) => !off.has(`t${i}`)).map((t) => themeFrom(t, get().look.theme));
    if (looks.length) set((s) => ({ look: { ...s.look, custom: [...s.look.custom, ...looks] } }));
    if (all) toast(`Imported.${looks.length ? ' The colours are under Window theme.' : ''}`);
    close();
  };

  return (
    <Modal width={720} title="Import" onClose={close} onSubmit={() => void add()} foot={<><Btn onClick={() => setR(null)}>Back</Btn><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" disabled={!chosen}>Import {chosen}</Btn></>}>
      {!every.length && <span className="g">Nothing was found there.</span>}
      {sessions.length > 0 && <Field label="Put the sessions into the folder, empty for the top"><Text value={folder} onChange={setFolder} /></Field>}
      {Group('Sessions', sessions.map((x) => x.id), sessions.map((x) => (
        <label key={x.id} style={row}>
          {Check([x.id], x.name)}
          <span style={{ ...cut, flex: '0 0 190px' }}>{x.name}</span>
          <span className="g" style={{ ...cut, flex: 1 }}>{x.protocol} {[x.username, x.host || x.serial.device].filter(Boolean).join('@')}{x.port ? `:${x.port}` : ''}{x.ssh.jump?.length ? ` through ${x.ssh.jump.map((j) => names.get(j) ?? j).join(', ')}` : ''}{x.ssh.forwards?.length ? `, ${x.ssh.forwards.length} ${x.ssh.forwards.length === 1 ? 'tunnel' : 'tunnels'}` : ''}</span>
          <span className="g" style={{ ...cut, maxWidth: 150 }}>{x.folder}</span>
        </label>
      )), true)}
      {bars.map((b, i) => Group(`Buttons: ${b.name}`, (b.buttons ?? []).map((_, k) => `b${i}.${k}`), (b.buttons ?? []).map((x, k) => (
        <label key={k} style={row}>{Check([`b${i}.${k}`], x.label)}<span style={{ ...cut, flex: '0 0 190px' }}>{x.label}</span><span className="g m" style={{ ...cut, flex: 1, fontSize: 12 }}>{x.value}</span></label>
      )), true))}
      {bars.length > 0 && <span className="g">Check the text of each button. The order of its parts in the file is not documented, so a label and its text can be swapped.</span>}
      {Group('Highlighting sets', rules.map((x) => x.path), rules.map((x) => <label key={x.path} style={row}>{Check([x.path], x.name)}<span>{x.name}</span></label>))}
      {Group('Host keys', hosts.map((x) => x.line), hosts.map((x) => <label key={x.line} style={row}>{Check([x.line], x.host)}<span style={{ flex: 1 }}>{x.host}</span><span className="g">{x.type}</span></label>))}
      {Group('Terminal colours', themes.map((_, i) => `t${i}`), themes.map((x, i) => <label key={i} style={row}>{Check([`t${i}`], x.name)}<span style={{ ...cut, flex: 1 }}>{x.name}</span><span aria-hidden="true" style={{ display: 'flex' }}>{['term', 'tink', 'a1', 'a2', 'a3', 'a4', 'a5', 'a6'].map((k) => <span key={k} style={{ width: 18, height: 15, background: x.colours?.[k] }} />)}</span></label>))}
      {(r.warnings?.length ?? 0) > 0 && <details style={box}><summary className="warn" style={{ padding: '8px 10px', cursor: 'pointer' }}>{r.warnings!.length} {r.warnings!.length === 1 ? 'thing needs' : 'things need'} a look</summary><div style={{ maxHeight: 170, overflow: 'auto' }}>{r.warnings!.map((w, i) => <div key={i} style={{ ...row, overflowWrap: 'anywhere' }}>{w}</div>)}</div></details>}
    </Modal>
  );
}
