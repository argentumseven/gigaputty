import { useEffect, useState } from 'react';
import { api, type CredentialStore, type Protection, type Rating, type SavedSecret } from './api';
import type { Ask } from './bridge';
import { isOff, attempt, set, toast, useApp } from './state';
import { Btn, Field, Modal, Select, Switch, Table, Text } from './ui';

const bothNeeded = 'Also tie it to this computer';

/** The state of the choice what protects saved passwords. */
function useProtection() {
  const [kind, setKind] = useState<'passphrase' | 'keyring'>('passphrase');
  const [pass, setPass] = useState('');
  const [again, setAgain] = useState('');
  const [made, setMade] = useState(false);
  const [bound, setBound] = useState(false);
  const [store, setStore] = useState<CredentialStore>();
  const [rating, setRating] = useState<Rating>();
  useEffect(() => void api.VaultStore().then(setStore, (e) => setStore({ name: 'credential store', works: false, problem: e.message })), []);
  useEffect(() => {
    let old = false;
    setRating(undefined);
    const t = setTimeout(() => void api.RatePassphrase(pass).then((r) => old || setRating(r), () => {
      if (!old) setRating({ ok: false, share: 0, text: 'Could not check this passphrase. Try again.' });
    }), pass ? 120 : 0);
    return () => { old = true; clearTimeout(t); };
  }, [pass]);
  const clear = () => (setKind('passphrase'), setPass(''), setAgain(''), setMade(false), setBound(false));
  const suggest = () => void api.SuggestPassphrase().then((s) => (setPass(s), setAgain(''), setMade(true)));
  const ok = kind === 'keyring' ? !!store?.works : !!pass && !!rating?.ok && pass === again;
  const missing = !ok && (kind === 'keyring' ? 'The credential store does not work here.' : !pass ? 'Enter a passphrase first, or let one be made.' : !rating?.ok ? (rating?.text ?? 'Checking strength…') : again ? 'The two passphrases do not match.' : 'Repeat the passphrase to confirm it.');
  const value: Protection = kind === 'keyring' ? { passphrase: '', bound: false } : { passphrase: pass, bound: bound && !!store?.works };
  return { kind, setKind, pass, setPass, again, setAgain, made, setMade, bound, setBound, store, rating, clear, suggest, ok, missing, value };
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
        {card('keyring', c.store ? `The ${c.store.name}` : 'The credential store of this computer', c.store && !c.store.works ? `It does not work here: ${c.store.problem}.` : 'Nothing to enter: the key lies there, and your sign-in to this computer opens it. But every program that you start can read it as well, so it does not protect against malicious software.', !!c.store && !c.store.works)}
      </div>
      {c.kind === 'passphrase' && <>
        <div style={{ display: 'flex', gap: 8, alignItems: 'flex-end' }}>
          <Field label="New passphrase" style={{ flex: 1 }}><Text mono={c.made} type={c.made ? 'text' : 'password'} value={c.pass} onChange={(v) => (c.setPass(v), c.setMade(false))} /></Field>
          <Btn onClick={c.suggest}>Make one</Btn>
        </div>
        <span className="g">Use at least 15 characters with an uppercase letter, a lowercase letter, a number and a symbol. Words, names and spaces are allowed. A space does not count as a symbol.</span>
        <div className="strength" role="meter" aria-label="Strength" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)}><i style={{ width: `${share * 100}%`, background: c.rating?.ok ? 'var(--good)' : 'var(--warn)' }} /></div>
        <span className={c.pass && c.rating && !c.rating.ok ? 'warn' : 'g'} aria-live="polite">{c.made ? 'Save the suggestion in your password manager, then type it again.' : c.rating?.hint ?? c.rating?.text}</span>
        <Field label="The same again"><Text type="password" value={c.again} onChange={c.setAgain} /></Field>
        {c.again && <span className={c.pass === c.again ? 'good' : 'warn'} aria-live="polite">{c.pass === c.again ? 'Entries match.' : 'The two passphrases do not match.'}</span>}
        {c.store?.works && <Switch on={c.bound} onChange={c.setBound}>{bothNeeded}</Switch>}
        {c.bound && c.store?.works && <span className="g">A copy of the vault is of no use elsewhere, even with the passphrase. If this computer or your account on it is lost, the saved passwords are lost as well.</span>}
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
    <Modal width={520} title={a.question.why ? 'What protects the vault?' : 'What protects saved passwords?'} onClose={no} onSubmit={() => c.ok && answer(c.value)} foot={<><Btn onClick={() => answer({ no: true })}>{a.question.why ? 'Not now' : 'Do not save the password'}</Btn><Btn pri type="submit" why={c.missing}>Create the vault</Btn></>}>
      {a.question.why && <span>{a.question.why}</span>}
      {a.question.problem && <span className="bad">{a.question.problem}</span>}
      <Choice c={c} />
    </Modal>
  );
}

export function Unlock({ problem, why, answer }: { problem?: string; why?: string; answer: (pass: string | null) => void }) {
  const [text, setText] = useState('');
  return (
    <Modal title="Unlock the vault" onClose={() => answer(null)} onSubmit={() => text && answer(text)} foot={<><Btn onClick={() => answer(null)}>Leave it locked</Btn><Btn pri type="submit" disabled={!text}>Unlock</Btn></>}>
      <span>{why || 'Saved passwords are encrypted with your passphrase.'}</span>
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

const plural = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n} ${many}`);

/** What is in the vault, by name. The secrets themselves are never shown. */
function Saved({ count }: { count: number }) {
  const [list, setList] = useState<SavedSecret[] | null>(null);
  const [find, setFind] = useState('');
  useEffect(() => void api.SavedSecrets().then((l) => setList(l ?? []), () => setList([])), [count]);
  if (!list?.length) return null;
  const f = find.toLowerCase();
  const hits = list.filter((x) => `${x.kind} ${x.for}`.toLowerCase().includes(f));
  const gone = list.filter((x) => x.gone);
  return (
    <>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <h2 className="h" style={{ flex: 1 }}>What is saved</h2>
        {list.length > 6 && <Text label="Filter" placeholder="Filter" value={find} onChange={setFind} style={{ width: 170, height: 28 }} />}
      </div>
      <Table
        label="What is saved" rows={hits} id={(x) => x.key} first={{ col: 0 }} height={260}
        cols={[
          { name: 'Belongs to', w: 'minmax(0,1fr)', by: (x) => x.for, title: (x) => x.for, cell: (x) => x.for },
          { name: 'What it is', w: '190px', by: (x) => x.kind, cell: (x) => <span className="g">{x.kind}</span> },
          { name: '', w: '62px', cell: (x) => <span className="acts"><Btn label={`Delete ${x.kind.toLowerCase()} of ${x.for}`} onClick={() => void attempt(api.DeleteSecrets([x.key]))}>Delete</Btn></span> },
        ]}
      />
      {gone.length > 0 && <div><Btn onClick={() => void attempt(api.DeleteSecrets(gone.map((x) => x.key)))}>Delete {plural(gone.length, 'entry of something that was', 'entries of things that were')} deleted</Btn></div>}
    </>
  );
}

/** Whether the credential store works, and what it is for. */
function Store({ used }: { used: boolean }) {
  const [x, setX] = useState<CredentialStore | null>(null);
  const [busy, setBusy] = useState(false);
  const check = () => (setBusy(true), void api.VaultStore().then(setX, (e) => setX({ name: 'credential store', works: false, problem: e.message })).then(() => setBusy(false)));
  useEffect(check, []);
  if (!x) return null;
  return (
    <div className="entry" style={{ padding: '8px 10px' }}>
      <span style={{ flex: 1 }}><strong style={{ fontWeight: 600 }}>{x.name[0].toUpperCase() + x.name.slice(1)}</strong> {x.works ? <span className="good">works</span> : <span className="warn">does not work</span>}<br />
        <span className="g">{x.works ? (used ? 'A test entry was written, read and deleted. It holds one random key of the vault, never your passwords.' : 'A test entry was written, read and deleted. The vault does not use it now.') : `${x.problem}.`}</span></span>
      <Btn disabled={busy} onClick={check}>Test again</Btn>
    </div>
  );
}

/** The page in the settings. */
export function Passwords({ minutes, setMinutes }: { minutes: number; setMinutes: (n: number) => void }) {
  const v = useApp((s) => s.cfg.vault);
  const [now, setNow] = useState('');
  const [open, setOpen] = useState(false);
  const off = useApp((s) => isOff('savedPasswords', s));
  const c = useProtection();
  const where = c.store?.name ?? 'credential store of this computer';
  const kept = v.mode === 'passphrase' ? `Encrypted with your passphrase${v.bound ? ` and with a key in the ${where}` : ''}.` : `Encrypted with a key in the ${where}. Every program that you start can read that key.`;
  const save = () => void attempt(api.VaultProtect(now, c.value).then(() => true)).then((ok) => {
    if (!ok) return;
    setNow(''); c.clear(); setOpen(false);
    toast(c.kind === 'passphrase' ? 'The passphrase is set' : `The ${where} protects the vault now`);
  });
  return (
    <>
      <div className="state">
        <strong>{v.error ? 'The vault has a problem' : v.mode === '' ? 'No vault yet' : v.locked ? 'The vault is locked' : plural(v.items, 'password is saved', 'passwords are saved')}</strong>
        <span className="g">{v.mode === '' && off ? 'The administrator of this computer does not allow saving passwords. What you type is kept until the program ends.' : v.mode === '' ? 'It is made when you save the first password. You can also set it up now.' : kept}</span>
        {v.error && <span className="bad">{v.error}</span>}
        {v.weak && <span className="warn">Your passphrase does not meet the rules for a new one. Choose another.</span>}
        <span style={{ display: 'flex', gap: 8, paddingTop: 5 }}>
          {v.mode === 'passphrase' && (v.locked ? <Btn pri onClick={() => set({ popup: { kind: 'unlock' } })}>Unlock…</Btn> : <Btn icon="lock" onClick={() => void attempt(api.VaultLock())}>Lock it now</Btn>)}
          {!open && !v.error && !(off && v.mode === '') && <Btn pri={v.mode === ''} onClick={() => setOpen(true)}>{v.mode === '' ? 'Set it up…' : 'Change the protection…'}</Btn>}
        </span>
      </div>
      {open && (
        <div role="group" aria-label="Protection" style={{ display: 'flex', flexDirection: 'column', gap: 12, maxWidth: 560 }}>
          {v.mode === 'passphrase' && <Field label="Passphrase in use now"><Text auto type="password" value={now} onChange={setNow} /></Field>}
          <Choice c={c} />
          <div style={{ display: 'flex', gap: 8 }}><Btn pri why={v.mode === 'passphrase' && !now ? 'Enter the passphrase that is in use now first.' : c.missing} onClick={save}>Use this</Btn><Btn onClick={() => (setNow(''), c.clear(), setOpen(false))}>Cancel</Btn></div>
        </div>
      )}
      {v.mode === 'passphrase' && <Field label="Lock it when the program is not used" style={{ width: 240 }}><Select label="Lock it when the program is not used" value={String(minutes)} options={[['1', 'After 1 minute'], ['5', 'After 5 minutes'], ['15', 'After 15 minutes'], ['30', 'After 30 minutes'], ['60', 'After an hour'], ['0', 'Never']]} onChange={(n) => setMinutes(+n)} /></Field>}
      {!open && !(off && v.mode === '') && <Store used={v.mode === 'keyring' || !!v.bound} />}
      {v.mode !== '' && !v.locked && <Saved count={v.items} />}
      {v.mode !== '' && <div style={{ borderTop: '1px solid var(--line)', paddingTop: 14 }}><Btn onClick={() => set({ popup: { kind: 'confirm', title: 'Delete all saved passwords?', text: 'They cannot be brought back. Sessions stay.', ok: 'Delete', danger: true, run: () => void attempt(api.VaultReset()) } })}>Delete all passwords…</Btn></div>}
    </>
  );
}
