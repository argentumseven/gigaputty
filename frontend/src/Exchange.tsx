import { useMemo, useState } from 'react';
import { api, type Preview } from './api';
import { refreshThemes, toast } from './state';
import { Btn, Field, Switch, Text } from './ui';

const pageSize = 100;

/** Filtering only affects the review, never which changes are applied. */
export function ReviewList({ rows, conflicts = false }: { rows: string[]; conflicts?: boolean }) {
  const [query, search] = useState('');
  const [page, turn] = useState(0);
  const label = conflicts ? 'Conflicts' : 'Changes';
  const matches = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q ? rows.filter((text) => text.toLowerCase().includes(q)) : rows;
  }, [rows, query]);
  const offset = page * pageSize;
  const end = Math.min(offset + pageSize, matches.length);
  if (!rows.length) return conflicts ? null : <span>No changes to apply.</span>;
  return <>
    <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
      <strong className={conflicts ? 'warn' : undefined}>{label} ({rows.length})</strong>
      {rows.length > 10 && <Text type="search" label={'Search ' + label.toLowerCase()} placeholder="Search this list"
        style={{ flex: 1, minWidth: 120 }} value={query} onChange={(q) => { search(q); turn(0); }} />}
      {matches.length > pageSize && <>
        <Btn label={'Previous page of ' + label.toLowerCase()} disabled={!page} onClick={() => turn(page - 1)}>Previous</Btn>
        <Btn label={'Next page of ' + label.toLowerCase()} disabled={end === matches.length} onClick={() => turn(page + 1)}>Next</Btn>
      </>}
    </div>
    {(matches.length > pageSize || query) && <span role="status" className="g">
      {matches.length ? (offset + 1) + '–' + end + ' of ' + matches.length : 'No matches'}
      {query && !conflicts && ' · Search does not change what will be applied.'}
    </span>}
    {!!matches.length && <div key={page + query} role="list" aria-label={label} className={'list' + (conflicts ? ' warn' : '')}
      style={{ maxHeight: conflicts ? 125 : 215, overflowY: 'auto', overflowWrap: 'anywhere' }}>
      {matches.slice(offset, end).map((text, i) => <div role="listitem" key={i}>{text}</div>)}
    </div>}
  </>;
}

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
    setPass(''); confirm(''); include(false); review(undefined); done(false); show(''); fail('');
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
        {[false, true].map((w) => <Btn key={String(w)} disabled={busy} pri={writing === w} onClick={() => { reset(); direction(w); }}>{w ? 'Export' : 'Import'}</Btn>)}
      </div>
      <span>Includes network and serial profiles, folders, custom themes, highlighting sets, button bars, appearance and font size. Local programs, jump and proxy profiles, keys, credentials, login steps, notes, logs and histories stay here.</span>
      <Switch on={commands} onChange={include}>Include send macros on custom buttons</Switch>
      {commands && <span className="warn">Macros can contain passwords and commands. Only exchange files with people you trust. Review imported buttons before use.</span>}
      <Field label="File passphrase"><Text type="password" value={pass} onChange={setPass} /></Field>
      {writing && <Field label="Repeat passphrase"><Text type="password" value={repeat} onChange={confirm} /></Field>}
      <span className="g">{writing ? 'A new file needs at least 12 characters with an uppercase letter, a lowercase letter, a number and a symbol. To replace a file, use its present passphrase. It cannot be recovered.' : 'Existing definitions are kept when IDs conflict. Importing can change display preferences.'}</span>
      <div><Btn pri disabled={busy || !pass || (writing && (pass.length < 12 || pass !== repeat))} onClick={() => void choose()}>Choose file and preview…</Btn></div>
    </> : <>
      <strong>{applied ? 'Applied' : 'Review changes'}</strong>
      <span style={{ overflowWrap: 'anywhere' }}>{file}</span>
      <ReviewList rows={preview.conflicts ?? []} conflicts />
      <ReviewList rows={preview.items ?? []} />
      <span className="g">Stay on this page to undo. Undo expires ten minutes after preview or when the vault locks. A changed file can require a fresh preview.</span>
      <div style={{ display: 'flex', gap: 8 }}>
        <Btn disabled={busy} onClick={reset}>{applied ? 'Finish' : 'Cancel'}</Btn>
        <Btn pri disabled={busy || !preview.items?.length} onClick={() => void apply()}>{applied ? 'Undo' : writing ? 'Write encrypted snapshot' : 'Apply all changes'}</Btn>
      </div>
    </>}
    {busy && <span role="status">Working…</span>}
    {problem && <span role="alert" className="warn">{problem}</span>}
  </>;
}
