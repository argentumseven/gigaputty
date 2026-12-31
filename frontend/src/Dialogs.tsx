import { Automation } from './automation/Automation';
import { useEffect, useState } from 'react';
import { api, type LogStart, type Question } from './api';
import { copy, type Ask } from './bridge';
import { securityRows } from './security';
import { ButtonEditor } from './Buttons';
import { ImportDialog } from './Import';
import { QuickConnect } from './Launcher';
import { Palette } from './Palette';
import { RuleEditor } from './Rules';
import { SettingsDialog } from './Settings';
import { startLog } from './commands';
import { attempt, get, set, useApp, type Popup } from './state';
import { Appearance } from './Appearance';
import { Swatches } from './ColorPick';
import { Player } from './Player';
import { SaveConfig } from './SaveConfig';
import { Scripts } from './Scripts';
import { CompareDialog } from './Compare';
import { PurgeDialog } from './History';
import { PasteDialog, SendDialog, ShareDialog, WrongLine } from './Send';
import { SessionDialog } from './SessionDialog';
import { termOf } from './term';
import { Btn, Field, Modal, Part, Scale, Seg, Select, Switch, Text } from './ui';
import { NewVault, Unlock, UnlockPopup } from './Vault';

function ConnectionDetails({ tab }: { tab: string }) {
  const t = useApp((s) => s.tabs[tab]);
  const sharing = useApp((s) => s.broadcast.includes(tab));
  const close = () => set({ dialog: null });
  const security = t?.state === 'open' ? securityRows(t.info) : [];
  const fingerprint = security.length ? t?.info.hostKeySha256 : undefined;
  const rows = t ? [
    ['Session', t.session.name],
    ['Status', t.state + ' · connection ' + t.generation],
    ['Protocol', t.info.protocol || t.session.protocol],
    ['Destination', t.endpoint],
    ['Connected peer', t.info.peer],
    ['Remote', t.info.remote !== t.info.peer && t.info.remote !== t.endpoint && t.info.remote],
    ...security,
    ['Classification', t.productionCheck || (t.session.production ? 'Production' : 'Not marked production')],
    ['Privacy', t.private ? 'Private' : t.temporary ? 'Connect without saving' : 'Standard'],
    ['Logging', t.logging || 'Off'],
    ['Recording', t.recording ? 'On' : 'Off'],
    ['Broadcast', sharing ? 'Sharing keys' : 'Off'],
  ] : [];
  return (
    <Modal title="Connection details" width={620} onClose={close} onSubmit={close}
      foot={<>
        {security.length > 0 && <Btn icon="copy" onClick={() => void copy(security.map(([k, v]) => k + ': ' + v).join('\n'))}>Copy security details</Btn>}
        {fingerprint && <Btn icon="key" onClick={() => void copy(fingerprint)}>Copy fingerprint</Btn>}
        <Btn pri type="submit">Done</Btn>
      </>}>
      {t ? <>
        <dl style={{ display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '8px 16px', margin: 0 }}>
          {rows.map(([label, value]) => value && <div key={String(label)} style={{ display: 'contents' }}>
            <dt className="g">{label}</dt><dd style={{ margin: 0, overflowWrap: 'anywhere' }}>{value}</dd>
          </div>)}
        </dl>
        {t.info.peer && <span className="g">A proxy or jump host may be the connected peer.</span>}
        {t.deleted && <span className="warn">The saved session was removed.</span>}
        {t.pending && <span className="warn" style={{ overflowWrap: 'anywhere' }}>
          Pending reconnect · {[t.pending.name, t.pending.protocol, t.pending.host || t.pending.serial.device, t.pending.port, t.pending.production ? 'Production' : 'Not marked production'].filter(Boolean).join(' · ')}
        </span>}
      </> : <span>This tab has closed.</span>}
    </Modal>
  );
}

export function Dialogs() {
  const d = useApp((s) => s.dialog);
  const q = useApp((s) => s.popup);
  const ask = useApp((s) => s.asks[0]);
  return (
    <>
      {d?.kind === 'connection' && <ConnectionDetails tab={d.tab} />}
      {d?.kind === 'session' && <SessionDialog key={d.session.id} first={d.session} />}
      {d?.kind === 'buttons' && <ButtonEditor bar={d.bar} button={d.button} />}
      {d?.kind === 'rules' && <RuleEditor first={d.set} />}
      {d?.kind === 'paste' && <PasteDialog {...d} />}
      {d?.kind === 'palette' && <Palette />}
      {d?.kind === 'quick' && <QuickConnect />}
      {d?.kind === 'compare' && <CompareDialog first={d.sides} ignore={d.pattern} />}
      {d?.kind === 'settings' && <SettingsDialog first={d.page} />}
      {d?.kind === 'import' && <ImportDialog />}
      {d?.kind === 'appearance' && <Appearance />}
      {d?.kind === 'automation' && <Automation first={d.at} />}
      {d?.kind === 'scripts' && <Scripts first={d.path} />}
      {d?.kind === 'play' && <Player path={d.path} />}
      {q?.kind === 'confirm' && (
        <Modal title={q.title} onClose={() => set({ popup: null })} onSubmit={() => (set({ popup: null }), q.run())} foot={<><Btn onClick={() => set({ popup: null })}>Cancel</Btn><Btn pri type="submit" style={q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.ok}</Btn></>}>
          <span style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{q.text}</span>
          {q.code && <Code>{q.code}</Code>}
        </Modal>
      )}
      {q?.kind === 'unlock' && <UnlockPopup key={q.problem} problem={q.problem} />}
      {q?.kind === 'purge' && <PurgeDialog tab={q.tab} />}
      {q?.kind === 'criticality' && <CriticalityDialog key={q.title} q={q} />}
      {q?.kind === 'send' && <SendDialog q={q} />}
      {q?.kind === 'share' && <ShareDialog ids={q.tabs} />}
      {q?.kind === 'color' && <ColorDialog q={q} />}
      {q?.kind === 'config' && <SaveConfig key={q.tab} tab={q.tab} />}
      {q?.kind === 'log' && <LogDialog tab={q.tab} />}
      {q?.kind === 'text' && <TextDialog title={q.title} label={q.label} value={q.value} run={q.run} />}
      {ask && <AskDialog key={ask.id} a={ask} />}
    </>
  );
}

export const Code = ({ children }: { children: string }) => <pre className="scr m" tabIndex={0} style={{ margin: 0, padding: '9px 13px', maxHeight: 260, overflow: 'auto', fontSize: 12.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', borderRadius: 'min(var(--r),7px)' }}>{children}</pre>;

function CriticalityDialog({ q }: { q: Extract<Popup, { kind: 'criticality' }> }) {
  const [n, setN] = useState(q.value);
  const close = () => set({ popup: null });
  return (
    <Modal title={q.title} onClose={close} onSubmit={() => (close(), void attempt(api.EditSessions(q.ids, { criticality: n })))} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit">{q.ids.length > 1 ? `Set for ${q.ids.length} sessions` : 'Set'}</Btn></>}>
      <Scale value={n} onChange={setN} />
      <span className="g">{q.note} Type crit:7 into the filter of the session list to see 7 and higher.</span>
    </Modal>
  );
}

function LogDialog({ tab }: { tab: string }) {
  const t = get().tabs[tab];
  const [c, setC] = useState<LogStart | null>(null);
  const close = () => set({ popup: null });
  useEffect(() => void attempt(api.LogPlan(tab)).then((x) => x && setC(x)), [tab]);
  if (!c || !t) return null;
  const go = async () => (await startLog(t, c)) && close();
  const browse = async () => {
    const path = await attempt(api.PickSave('Log to a file', c.path.split(/[\\/]/).at(-1)!));
    if (path) setC({ ...c, path });
  };
  return (
    <Modal title={`Log ${t.session.name || t.session.host} to a file`} onClose={close} onSubmit={() => void go()} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" disabled={!c.path.trim()}>Start logging</Btn></>}>
      <Field label="File"><span style={{ display: 'flex', gap: 7 }}><Text mono auto label="File" value={c.path} onChange={(path) => setC({ ...c, path })} style={{ flex: 1, minWidth: 0 }} /><Btn onClick={() => void browse()}>Browse…</Btn></span></Field>
      <div style={{ display: 'flex', gap: 14, flexWrap: 'wrap' }}>
        <Part label="When the file exists"><Seg label="When the file exists" value={c.format === 'cast' ? 'replace' : c.exists} options={c.format === 'cast' ? [['replace', 'Replace it']] : [['add', 'Add to it'], ['replace', 'Replace it']]} onChange={(exists) => setC({ ...c, exists })} /></Part>
        <Field label="Content" style={{ flex: '1 1 170px' }}><Select label="Content" value={c.format} options={[['clean', 'Clean text'], ['raw', 'Everything, with control codes'], ['cast', 'Recording to play back']]} onChange={(format) => setC({ ...c, format })} /></Field>
      </div>
      {c.format !== 'cast' && <Switch on={c.timestamps === 'on'} onChange={(on) => setC({ ...c, timestamps: on ? 'on' : 'off' })}>Time before every line</Switch>}
      <span className="g">It holds what comes from now on, passwords that a device shows included. What the switch uses without a question is in Settings, Logs.</span>
    </Modal>
  );
}

function ColorDialog({ q }: { q: Extract<Popup, { kind: 'color' }> }) {
  const [c, setC] = useState(q.value);
  const close = () => set({ popup: null });
  return (
    <Modal title={q.title} width={330} onClose={close} onSubmit={() => (close(), q.run(c))} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit">Use it</Btn></>}>
      <Swatches value={c} onChange={setC} />
    </Modal>
  );
}

function TextDialog({ title, label, value, run }: { title: string; label: string; value: string; run: (v: string) => void }) {
  const [v, setV] = useState(value);
  const close = () => set({ popup: null });
  return (
    <Modal title={title} onClose={close} onSubmit={() => (close(), run(v))} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit">OK</Btn></>}>
      <Field label={label}><Text auto type={/pass/i.test(label) ? 'password' : 'text'} value={v} onChange={setV} /></Field>
    </Modal>
  );
}

interface Challenge { text: string; echo: boolean; value?: string; until?: number; stored?: boolean }
const plate = { fontSize: 12.5, background: 'var(--field)', padding: '10px 12px', borderRadius: 'min(var(--r),7px)', overflowWrap: 'anywhere' } as const;
const Notes = ({ list }: { list?: string[] }) => <>{list?.map((n) => <span key={n} className="warn" style={{ overflowWrap: 'anywhere' }}>{n}</span>)}</>;

function AskDialog({ a }: { a: Ask }) {
  const name = useApp((s) => s.tabs[a.tab]?.session.name ?? '');
  const answer = (v: unknown) => {
    set((s) => ({ asks: s.asks.filter((x) => x.id !== a.id) }));
    void api.Answer(a.id, v).catch(() => {});
    termOf(a.tab)?.term.focus();
  };
  const no = () => answer(null);
  const q = a.question;
  const [text, setText] = useState(a.kind === 'login' ? (q.suggest ?? '') : '');
  const [pass, setPass] = useState('');
  const [save, setSave] = useState(false);
  const [keep, setKeep] = useState(false);
  const [many, setMany] = useState<Record<string, string>>(() => (a.kind === 'macro' ? Object.fromEntries((q as Question[]).map((x) => [x.label, x.default || x.choices?.[0] || ''])) : a.kind === 'challenge' ? Object.fromEntries((q.prompts as Challenge[]).map((p, i) => [i, p.value ?? ''])) : {}));
  const [wrong, setWrong] = useState<Record<string, string>>({});
  switch (a.kind) {
    case 'hostkey':
      return (
        <Modal width={600} title={q.changed ? `The key of ${q.host} has changed` : `First connection to ${q.host}`} onClose={no}
          foot={q.changed
            ? <><Btn onClick={() => answer('always')}>Trust the new key</Btn><Btn onClick={() => answer('once')}>Just this once</Btn><Btn pri onClick={no}>Do not connect</Btn></>
            : <><Btn onClick={no}>Do not connect</Btn><Btn onClick={() => answer('once')}>Just this once</Btn><Btn pri onClick={() => answer('always')}>Trust and connect</Btn></>}>
          {name && name !== q.host && <span>For <strong style={{ fontWeight: 600 }}>{name}</strong></span>}
          <span>{q.changed ? 'Someone may be listening in, or the device was replaced or reinstalled. Only go on when you know why the key is new.' : 'Compare the fingerprint with the one of the device before you trust it.'}</span>
          <div className="m" style={plate}>
            {q.keyType} {q.bits ? `${q.bits} bits` : ''}<br />{q.sha256}<br /><span className="g">MD5 {q.md5}</span>
            {q.known?.map((k: string) => <div key={k} className="bad">Before: {k}</div>)}
          </div>
          {q.certificate && <div style={plate}>
            It shows a certificate for <strong>{q.certificate.names?.join(', ') || q.certificate.subject}</strong>, signed by <strong>{q.certificate.issuer}</strong>, valid from {new Date(q.certificate.from * 1000).toLocaleDateString()} to {new Date(q.certificate.until * 1000).toLocaleDateString()}.
            <div className="warn" style={{ paddingTop: 6 }}>{q.certificate.problem}</div>
          </div>}
          {q.weak && <span className="warn">{q.weak}</span>}
        </Modal>
      );
    case 'weak':
      return (
        <Modal width={560} title={`${q.host} needs ${q.what === 'obsolete encryption' ? q.what : `an obsolete ${q.what}`}`} onClose={no}
          foot={<>{q.canSave && <Btn onClick={() => answer('always')}>Always for this session</Btn>}<Btn onClick={() => answer('once')}>Just this once</Btn><Btn pri onClick={no}>Do not connect</Btn></>}>
          <span>It offers nothing newer. Someone on the network between could read or change what is sent, passwords included. Nothing more than this is allowed:</span>
          <div className="m warn" style={plate}>{q.offered?.map((x: string) => <div key={x}>{x}</div>)}</div>
        </Modal>
      );
    case 'vault':
      return <Unlock key={a.id} problem={q.problem} why={q.why} answer={answer} />;
    case 'vault-new':
      return <NewVault key={a.id} a={a} answer={answer} />;
    case 'login':
      return (
        <Modal title={`Sign in to ${name && name !== q.host ? name : q.host}`} onClose={no} onSubmit={() => text.trim() && answer({ username: text, password: pass, saveName: keep, savePassword: save && !!pass })}
          foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit" disabled={!text.trim()}>Sign in</Btn></>}>
          {name && name !== q.host && <span className="g m">{q.host}</span>}
          <Field label="User name"><Text mono auto value={text} onChange={setText} /></Field>
          {q.password && <Field label="Password"><Text type="password" value={pass} placeholder="Leave empty to use a key" onChange={setPass} /></Field>}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8, alignItems: 'flex-start' }}>
            {q.canSave && <Switch on={keep} onChange={setKeep}>Save the user name in this session</Switch>}
            {q.password && pass && <Switch on={save} onChange={setSave}>Keep the password in the vault</Switch>}
          </div>
        </Modal>
      );
    case 'secret':
      return (
        <Modal title={q.title || name} onClose={no} onSubmit={() => answer({ value: text, save })} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit">OK</Btn></>}>
          <Notes list={q.notes} />
          {q.retry && <span className="bad">{q.wrong || 'That was not accepted. Try again.'}</span>}
          <Field label={q.prompt}><Text auto type="password" value={text} onChange={setText} /></Field>
          {q.canSave && <Switch on={save} onChange={setSave}>Keep it in the vault</Switch>}
        </Modal>
      );
    case 'challenge':
      return (
        <Modal title={q.title || name} onClose={no} onSubmit={() => answer((q.prompts as Challenge[]).map((_, i) => many[i] ?? ''))} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit">OK</Btn></>}>
          <Notes list={q.notes} />
          {q.instruction && <span style={{ whiteSpace: 'pre-wrap' }}>{q.instruction}</span>}
          {(q.prompts as Challenge[]).map((p, i) => (
            <Field key={i} label={p.text}>
              <Text auto={!i} mono={!!p.value} type={p.echo || p.value ? 'text' : 'password'} value={many[i] ?? ''} placeholder={p.stored ? 'The saved password' : undefined} onChange={(v) => setMany({ ...many, [i]: v })} />
              {p.value && <span className="g">From the vault. A new one is taken when this one runs out.</span>}
            </Field>
          ))}
        </Modal>
      );
    case 'macro': {
      const list = q as Question[];
      const submit = async () => {
        const bad: Record<string, string> = {};
        for (const x of list) if (x.pattern) {
          const e = await api.CheckAnswer(x.pattern, many[x.label] ?? '');
          if (e) bad[x.label] = e;
        }
        setWrong(bad);
        if (!Object.keys(bad).length) answer(many);
      };
      return (
        <Modal title={list.length === 1 ? list[0].label : `Values for ${name}`} onClose={no} onSubmit={() => void submit()} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri type="submit">Send</Btn></>}>
          {list.map((x, i) => (
            <Field key={x.label} label={x.label}>
              {x.choices?.length ? <Select value={many[x.label]} options={x.choices.map((c) => [c, c])} onChange={(v) => setMany({ ...many, [x.label]: v })} />
                : <Text mono auto={!i} type={x.secret ? 'password' : 'text'} value={many[x.label] ?? ''} onChange={(v) => setMany({ ...many, [x.label]: v })} />}
              {wrong[x.label] && <span className="bad">{wrong[x.label]}</span>}
            </Field>
          ))}
        </Modal>
      );
    }
    case 'confirm':
      return (
        <Modal width={q.code || q.template ? 560 : undefined} title={q.title || name} onClose={() => answer(false)} onSubmit={() => answer(!q.safe)} foot={q.safe
          ? <><Btn onClick={() => answer(true)}>{q.ok || 'Yes'}</Btn><Btn pri type="submit">No</Btn></>
          : <><Btn onClick={() => answer(false)}>No</Btn><Btn pri type="submit" style={q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.ok || 'Yes'}</Btn></>}>
          <span style={{ overflowWrap: 'anywhere' }}>{q.text}</span>
          {q.template && <details><summary>Show saved macro</summary><Code>{q.template}</Code></details>}
          {q.code && <Code>{q.code}</Code>}
        </Modal>
      );
    case 'wrong-line':
      return <WrongLine key={a.id} name={name} q={q} answer={answer} />;
    case 'receive':
      return <Modal title={`${name} sends files`} onClose={no} onSubmit={() => answer(text || q.dir)} foot={<><Btn onClick={no}>Refuse</Btn><Btn onClick={() => void attempt(api.PickDir('Save files in')).then((d) => d && setText(d))}>Choose folder</Btn><Btn pri type="submit">Receive</Btn></>}><Field label="Save in"><Text mono value={text || q.dir} onChange={setText} /></Field></Modal>;
    case 'send':
      return <Modal title={`${name} waits for files`} onClose={no} foot={<><Btn onClick={no}>Cancel</Btn><Btn pri onClick={() => void attempt(api.PickFiles('Send files', true)).then((p) => p?.length && answer(p))}>Choose files</Btn></>}><span>The remote program asks for a ZMODEM upload.</span></Modal>;
  }
  return null;
}
