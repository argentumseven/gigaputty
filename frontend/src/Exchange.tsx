import { useState } from 'react';
import { api, type Preview } from './api';
import { refreshThemes, toast } from './state';
import { Btn, Field, Switch, Text } from './ui';

export function Exchange() {
  const [pass, setPass] = useState('');
  const [repeat, confirm] = useState('');
  const [commands, include] = useState(false);
  const [writing, direction] = useState(false);
  const [busy, wait] = useState(false);
  const [file, show] = useState('');
  const [preview, review] = useState<Preview>();
  const [applied, done] = useState(false);
  const [problem, fail] = useState('');
  const reset = () => {
    setPass(''); confirm(''); review(undefined); done(false); show(''); fail('');
  };
  async function choose() {
    wait(true); fail('');
    try {
      const chosen = writing ? await api.PickSave('Save an encrypted configuration', 'team.gpsync') : (await api.PickFiles('Open an encrypted configuration (.gpsync)', false))?.[0];
      if (!chosen) return;
      const path = writing && !/\.gpsync$/i.test(chosen) ? chosen + '.gpsync' : chosen;
      show(path);
      review(await api.PreviewExchange(path, pass, writing, commands));
    } catch (e) { fail((e as Error).message); }
    finally { wait(false); setPass(''); confirm(''); }
  }
  async function apply() {
    if (!preview) return;
    wait(true); fail('');
    try {
      await api.ApplyExchange(preview.id, applied);
      if (applied) reset();
      else done(true);
      toast(applied ? 'Changes undone' : writing ? 'Encrypted configuration saved' : 'Configuration imported');
      if (!writing) await refreshThemes();
    } catch (e) { fail((e as Error).message); }
    finally { wait(false); }
  }
  return <>
    <h2 className="h">Encrypted sync</h2>
    <span>Exchange a snapshot through a local or shared folder. Each import or export runs once. The app never watches the folder.</span>
    {!preview ? <>
      <div style={{ display: 'flex', gap: 8 }}>
        {[false, true].map((w) => <Btn key={String(w)} disabled={busy} pri={writing === w} onClick={() => { reset(); direction(w); include(false); }}>{w ? 'Export' : 'Import'}</Btn>)}
      </div>
      <span>Includes network and serial profiles, folders, custom themes, highlighting sets, button bars, appearance and font size. Local programs, jump and proxy profiles, keys, credentials, login steps, notes, logs and histories stay here.</span>
      <Switch on={commands} onChange={include}>Include send macros on custom buttons</Switch>
      {commands && <span className="warn">Macros can contain passwords and commands. Only exchange files with people you trust. Review imported buttons before use.</span>}
      <Field label="File passphrase"><Text type="password" value={pass} onChange={setPass} /></Field>
      {writing && <Field label="Repeat passphrase"><Text type="password" value={repeat} onChange={confirm} /></Field>}
      <span className="g">{writing ? 'Use at least 12 characters. Keep the passphrase somewhere safe. It cannot be recovered.' : 'Existing definitions are kept when IDs conflict. Importing can change display preferences.'}</span>
      <div><Btn pri disabled={busy || !pass || (writing && (pass.length < 12 || pass !== repeat))} onClick={() => void choose()}>Choose file and preview…</Btn></div>
    </> : <>
      <strong>{applied ? 'Applied' : 'Review changes'}</strong>
      <span style={{ overflowWrap: 'anywhere' }}>{file}</span>
      {!!preview.conflicts?.length && <div className="warn" style={{ maxHeight: 125, overflowY: 'auto' }}>{preview.conflicts.map((text, i) => <div key={i}>{text}</div>)}</div>}
      <div className="list" style={{ maxHeight: 215, overflowY: 'auto' }}>
        {(preview.items ?? []).slice(0, 200).map((text, i) => <div key={i}>{text}</div>)}
        {(preview.items?.length ?? 0) > 200 && <span>Showing 200 of {preview.items?.length} changes.</span>}
        {!preview.items?.length && <span>No changes to apply.</span>}
      </div>
      <span className="g">Undo is available here for ten minutes from preview, until the vault locks or another preview is opened. Files changed since preview are protected.</span>
      <div style={{ display: 'flex', gap: 8 }}>
        <Btn disabled={busy} onClick={reset}>{applied ? 'Finish' : 'Cancel'}</Btn>
        <Btn pri disabled={busy || !preview.items?.length} onClick={() => void apply()}>{applied ? 'Undo' : writing ? 'Write encrypted snapshot' : 'Apply import'}</Btn>
      </div>
    </>}
    {busy && <span role="status">Working…</span>}
    {problem && <span role="alert" className="warn">{problem}</span>}
  </>;
}
