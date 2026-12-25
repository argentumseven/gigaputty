import { useEffect, useState } from 'react';
import { api, type Protection, type Rating } from './api';
import type { Ask } from './bridge';
import { attempt, set, toast, useApp } from './state';
import { Btn, Field, Modal, Select, Switch, Text } from './ui';

const bothNeeded = 'Also tie it to this computer';

/** The state of the choice what protects saved passwords. */
function useProtection() {
  const [kind, setKind] = useState<'passphrase' | 'keyring'>('passphrase');
  const [pass, setPass] = useState('');
  const [again, setAgain] = useState('');
  const [made, setMade] = useState(false);
  const [bound, setBound] = useState(false);
  const [store, setStore] = useState<boolean>();
  const [rating, setRating] = useState<Rating>();
  useEffect(() => void api.VaultStore().then(setStore, () => setStore(false)), []);
  useEffect(() => {
    let old = false;
    const t = setTimeout(() => void api.RatePassphrase(pass).then((r) => old || setRating(r), () => {}), pass ? 120 : 0);
    return () => { old = true; clearTimeout(t); };
  }, [pass]);
  const clear = () => (setKind('passphrase'), setPass(''), setAgain(''), setMade(false), setBound(false));
  const suggest = () => void api.SuggestPassphrase().then((s) => (setPass(s), setAgain(''), setMade(true)));
  const ok = kind === 'keyring' ? !!store : !!pass && !!rating?.ok && pass === again;
  const value: Protection = kind === 'keyring' ? { passphrase: '', bound: false } : { passphrase: pass, bound: bound && !!store };
  return { kind, setKind, pass, setPass, again, setAgain, made, setMade, bound, setBound, store, rating, clear, suggest, ok, value };
}

function Choice({ c }: { c: ReturnType<typeof useProtection> }) {
  const card = (kind: typeof c.kind, title: string, text: string, off = false) => (
    <button type="button" role="radio" aria-checked={c.kind === kind} disabled={off} className="card" onClick={() => c.setKind(kind)}>
      <i aria-hidden="true" /><span><b>{title}</b><span className="g">{text}</span></span>
    </button>
  );
  const share = c.rating?.share ?? 0;
  return (
    <>
      <div role="radiogroup" aria-label="What protects saved passwords" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {card('passphrase', 'A passphrase', 'Recommended. Nobody can open the vault without it, not even with a copy of your disk. You enter it once each time the program starts and after it has locked itself.')}
        {card('keyring', 'The credential store of this computer', c.store === false ? 'This computer has none that works.' : 'Nothing to enter. But every program that you start can read the key there, so it does not protect against malicious software.', c.store === false)}
      </div>
      {c.kind === 'passphrase' && <>
        <div style={{ display: 'flex', gap: 8, alignItems: 'flex-end' }}>
          <Field label="New passphrase" style={{ flex: 1 }}><Text mono={c.made} type={c.made ? 'text' : 'password'} value={c.pass} onChange={(v) => (c.setPass(v), c.setMade(false))} /></Field>
          <Btn onClick={c.suggest}>Make one</Btn>
        </div>
        <div className="strength" role="meter" aria-label="Strength" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)}><i style={{ width: `${share * 100}%`, background: c.rating?.ok ? 'var(--good)' : 'var(--warn)' }} /></div>
        <span className="g" aria-live="polite">{c.made ? 'Write it down or put it into your password manager, then type it once more.' : c.rating?.text}</span>
        <Field label="The same again"><Text type="password" value={c.again} onChange={c.setAgain} /></Field>
        {c.again && !c.pass.startsWith(c.again) && <span className="warn">They differ.</span>}
        {c.store && <Switch on={c.bound} onChange={c.setBound}>{bothNeeded}</Switch>}
        {c.bound && c.store && <span className="g">A copy of the vault is of no use elsewhere, even with the passphrase. If this computer or your account on it is lost, the saved passwords are lost as well.</span>}
        <span className="g">There is no way to get the passwords back when you forget the passphrase.</span>
      </>}
    </>
  );
}

/** Asked when a password is to be saved for the first time. */
export function NewVault({ a, answer }: { a: Ask; answer: (v: unknown) => void }) {
  const c = useProtection();
  const no = () => answer(null);
  return (
    <Modal width={520} title="What protects saved passwords?" onClose={no} onSubmit={() => c.ok && answer(c.value)} foot={<><Btn onClick={no}>Do not save the password</Btn><Btn pri type="submit" disabled={!c.ok}>Create the vault</Btn></>}>
      {a.question.problem && <span className="bad">{a.question.problem}</span>}
      <Choice c={c} />
    </Modal>
  );
}

export function Unlock({ problem, answer }: { problem?: string; answer: (pass: string | null) => void }) {
  const [text, setText] = useState('');
  return (
    <Modal title="Unlock the vault" onClose={() => answer(null)} onSubmit={() => text && answer(text)} foot={<><Btn onClick={() => answer(null)}>Leave it locked</Btn><Btn pri type="submit" disabled={!text}>Unlock</Btn></>}>
      <span>Saved passwords are encrypted with your passphrase.</span>
      {problem && <span className="bad">{problem}</span>}
      <Field label="Passphrase"><Text auto type="password" value={text} onChange={setText} /></Field>
    </Modal>
  );
}

/** Unlocks from the button in the sidebar, and asks again after a wrong passphrase. */
export function UnlockPopup({ problem }: { problem?: string }) {
  const answer = (pass: string | null) => {
    set({ popup: null });
    if (pass !== null) api.VaultUnlock(pass).catch((e) => set({ popup: { kind: 'unlock', problem: String(e?.message ?? e) } }));
  };
  return <Unlock problem={problem} answer={answer} />;
}

/** The page in the settings. */
export function Passwords({ minutes, setMinutes }: { minutes: number; setMinutes: (n: number) => void }) {
  const v = useApp((s) => s.cfg.vault);
  const [now, setNow] = useState('');
  const [open, setOpen] = useState(false);
  const c = useProtection();
  const kept = v.mode === 'passphrase' ? `They are encrypted with your passphrase${v.bound ? ' and a key in the credential store of this computer' : ''}.` : 'They are encrypted with a key in the credential store of this computer. Every program that you start can read it.';
  const save = () => void attempt(api.VaultProtect(now, c.value).then(() => true)).then((ok) => {
    if (!ok) return;
    setNow(''); c.clear(); setOpen(false);
    toast(c.kind === 'passphrase' ? 'The passphrase is set' : 'The credential store protects the vault now');
  });
  return (
    <>
      <span>{v.mode === '' ? 'No passwords are saved yet.' : v.locked ? `The vault is locked. ${kept}` : `${v.items} ${v.items === 1 ? 'password is' : 'passwords are'} saved. ${kept}`}</span>
      {v.error && <span className="bad">{v.error}</span>}
      {v.weak && <span className="warn">Your passphrase is easy to guess. Choose a stronger one.</span>}
      {v.mode === 'passphrase' && <Field label="Lock it when the program is not used" style={{ width: 240 }}><Select value={String(minutes)} options={[['1', 'After 1 minute'], ['5', 'After 5 minutes'], ['15', 'After 15 minutes'], ['30', 'After 30 minutes'], ['60', 'After an hour'], ['0', 'Never']]} onChange={(n) => setMinutes(+n)} /></Field>}
      {!open ? <div><Btn onClick={() => setOpen(true)}>{v.mode === '' ? 'Set it up now' : 'Change the protection'}</Btn></div> : (
        <div role="group" aria-label="Protection" style={{ display: 'flex', flexDirection: 'column', gap: 12, maxWidth: 520 }}>
          {v.mode === 'passphrase' && <Field label="Passphrase in use now"><Text auto type="password" value={now} onChange={setNow} /></Field>}
          <Choice c={c} />
          <div style={{ display: 'flex', gap: 8 }}><Btn pri disabled={!c.ok || (v.mode === 'passphrase' && !now)} onClick={save}>Use this</Btn><Btn onClick={() => (setNow(''), c.clear(), setOpen(false))}>Cancel</Btn></div>
        </div>
      )}
      {v.mode !== '' && <div style={{ borderTop: '1px solid var(--line)', paddingTop: 14 }}><Btn onClick={() => set({ popup: { kind: 'confirm', title: 'Delete all saved passwords?', text: 'They cannot be brought back. Sessions stay.', ok: 'Delete', danger: true, run: () => void attempt(api.VaultReset()) } })}>Delete all passwords</Btn></div>}
    </>
  );
}
