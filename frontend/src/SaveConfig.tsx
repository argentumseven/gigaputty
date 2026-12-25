// Saves the configuration of the device of an open session, over that session.
import { useEffect, useMemo, useState } from 'react';
import { api, type ConfigPlan, type ConfigSaved } from './api';
import { copy, when } from './bridge';
import { Code } from './Dialogs';
import { compare, keyFor, linesOf } from './diff';
import { attempt, get, set, toast, useApp, type Sample } from './state';
import { Btn, Field, Modal, Part, Seg, Text } from './ui';

export function SaveConfig({ tab }: { tab: string }) {
  const t = get().tabs[tab];
  const name = t?.session.name || t?.session.host || 'this session';
  const [p, setP] = useState<ConfigPlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [done, setDone] = useState<ConfigSaved | null>(null);
  const job = useApp((s) => s.jobs.find((j) => j.tab === tab && j.kind === 'config'));
  useEffect(() => void attempt(api.PlanConfig(tab)).then((x) => x && setP(x)), [tab]);
  const differ = useMemo(() => {
    if (!done?.beforeAt) return -1;
    return compare(linesOf(done.before ?? ''), linesOf(done.text), keyFor({ spaces: false, pattern: done.ignore })!).filter((x) => !x.same).length;
  }, [done]);
  if (!p || !t) return null;

  const close = () => (busy ? job && void api.StopJob(job.id) : set({ popup: null }));
  const go = async () => {
    setBusy(true);
    setProblem('');
    try {
      setDone(await api.SaveConfig(tab, p));
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
    setBusy(false);
  };
  const browse = async () => {
    const path = await attempt(api.PickSave('Save the configuration', p.path.split(/[\\/]/).at(-1)!));
    if (path) setP({ ...p, path });
  };
  if (done) {
    const last = done.beforeAt ? when(+new Date(done.beforeAt)) : '';
    const sides = (): [Sample, Sample] => [{ id: 'config-before', name: `${name}, ${last}`, text: done.before ?? '' }, { id: 'config-now', name: `${name}, now`, text: done.text }];
    return (
      <Modal width={620} title={`The configuration of ${name} is saved`} onClose={close} onSubmit={close} foot={<>
        <Btn onClick={() => void copy(done.path).then(() => toast('The path is in the clipboard'))}>Copy the path</Btn>
        {differ > 0 && <Btn onClick={() => set({ popup: null, dialog: { kind: 'compare', sides: sides(), pattern: done.ignore } })}>Show what changed</Btn>}
        <Btn pri type="submit">Done</Btn>
      </>}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
          <strong>{differ < 0 ? 'The first copy of this device' : !differ ? 'Nothing has changed' : differ === 1 ? 'One line has changed' : `${differ.toLocaleString()} lines have changed`}</strong>
          <span className="g">{differ < 0 ? 'The next one is compared with it.' : `Compared with the last copy, ${last}. Lines that devices write anew by themselves, such as the time of the last change, do not count.`}</span>
        </div>
        {done.lines <= 6 && <><span className="warn">The device answered only this:</span><Code>{done.text}</Code></>}
        <span>{done.lines === 1 ? 'One line is' : `${done.lines.toLocaleString()} lines are`} in <span className="m" style={{ overflowWrap: 'anywhere' }}>{done.path}</span></span>
      </Modal>
    );
  }
  return (
    <Modal width={620} title={`Save the configuration of ${name}`} onClose={close} onSubmit={() => !busy && void go()} foot={busy ? <Btn onClick={close}>Stop</Btn> : <><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" disabled={!p.commands.trim() || !p.path.trim()}>Save</Btn></>}>
      <Field label="Command that shows it, or several, one in each line"><textarea className="f m" rows={Math.min(6, p.commands.split('\n').length + 1)} aria-label="Command" value={p.commands} disabled={busy} spellCheck={false} onChange={(e) => setP({ ...p, commands: e.target.value })} style={{ resize: 'vertical', padding: '6px 10px', height: 'auto' }} /></Field>
      <Field label="File"><span style={{ display: 'flex', gap: 7 }}><Text mono label="File" value={p.path} onChange={(path) => setP({ ...p, path })} style={{ flex: 1, minWidth: 0 }} /><Btn disabled={busy} onClick={() => void browse()}>Browse…</Btn></span></Field>
      <Part label="When the file exists" style={{ alignItems: 'flex-start' }}><Seg label="When the file exists" value={p.exists} options={[['both', 'Keep both'], ['replace', 'Replace it'], ['add', 'Add to it']]} onChange={(exists) => setP({ ...p, exists })} /></Part>
      <span role="status" className={problem ? 'bad' : 'g'}>
        {busy ? `Reading, ${(job?.done ?? 0).toLocaleString()} lines so far. Do not type into the session until it is done.`
          : problem ? `Not saved: ${problem.replace(/\.$/, '')}.`
          : 'The command is typed into this session, as you would do it. Nothing else is connected, and no password is used. Configurations hold passwords and keys, and the file is not encrypted.'}
      </span>
    </Modal>
  );
}
