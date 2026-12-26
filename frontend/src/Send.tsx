// What is shown before a text goes to a terminal.
import { useEffect, useMemo, useRef, useState } from 'react';
import { api, type PaceInfo } from './api';
import { breakUp, clean, lasts, longLines, parting, readable } from './clean';
import { get, saveSettings, set, unchanged, destinations, useApp, type Dialog, type Popup } from './state';
import { macroTo, pasteTo, termOf } from './term';
import { Btn, Criticality, Field, Led, Modal, Off, Production, Seg, Switch } from './ui';

/** The sessions that get something. */
function Targets({ ids }: { ids: string[] }) {
  const tabs = useApp((s) => s.tabs);
  const list = ids.map((id) => tabs[id]).filter(Boolean);
  if (list.length < 2 && !list.some((t) => t.session.production || t.session.criticality)) return null;
  return (
    <div className="targets" aria-label="Goes to">
      {list.map((t) => <span key={t.id}>{t.state === 'open' ? <Led c="up" s={7} /> : <Off />}<span className="cut">{t.session.name || t.session.host}{t.endpoint && ' · ' + t.endpoint}</span>{!!t.session.criticality && <Criticality n={t.session.criticality} />}{t.session.production && <Production />}</span>)}
    </div>
  );
}
const names = (ids: string[]) => (ids.length === 1 ? (get().tabs[ids[0]]?.session.name ?? 'the session') : `${ids.length} sessions`);

/** The question before a button runs. */
export function SendDialog({ q }: { q: Extract<Popup, { kind: 'send' }> }) {
  const close = () => set({ popup: null });
  const [snapshot] = useState(() => destinations(q.tabs));
  const tabs = useApp((s) => s.tabs);
  const changed = !unchanged(snapshot, tabs);
  return (
    <Modal width={560} title={`${q.title} ${q.tabs.length ? `on ${names(q.tabs)}` : ''}?`} onClose={close} onSubmit={() => !changed && (close(), q.run())} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" disabled={changed} style={q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.tabs.length > 1 ? `Send to all ${q.tabs.length}` : q.ok ?? 'Send'}</Btn></>}>
      {changed && <span role="alert">A destination changed. Select the targets again.</span>}
      <Targets ids={q.tabs} />
      {q.text && <pre className="f m view" style={{ maxHeight: 220 }}>{q.literal ? q.text : readable(q.text)}</pre>}
    </Modal>
  );
}

/** Chooses the terminals that get the same keys. */
export function ShareDialog({ ids }: { ids: string[] }) {
  const tabs = useApp((s) => s.tabs);
  const [snapshot] = useState(() => destinations(ids));
  const list = ids.map((id) => tabs[id]).filter((t) => t?.state === 'open' && snapshot[t.id] === t.generation);
  const [out, setOut] = useState(() => list.filter((t) => t.session.production).map((t) => t.id));
  const chosen = list.filter((t) => !out.includes(t.id));
  const production = chosen.filter((t) => t.session.production).length;
  const close = () => set({ popup: null });
  const flip = (id: string) => setOut(out.includes(id) ? out.filter((x) => x !== id) : [...out, id]);
  return (
    <Modal
      width={520} title="Type into several sessions at once" onClose={close} onSubmit={() => chosen.length > 1 && set({ popup: null, broadcast: chosen.map((t) => t.id) })}
      foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" disabled={chosen.length < 2} style={production ? { background: 'var(--prod)', color: '#fff' } : undefined}>{chosen.length < 2 ? 'Choose two or more' : `Type into ${chosen.length}${production ? `, ${production === chosen.length ? 'all' : production} in production` : ''}`}</Btn></>}
    >
      <span>Every key goes to all of the chosen ones until you turn it off again.{list.some((t) => t.session.production) && ' Production is never chosen beforehand.'}</span>
      <div className="list" role="group" aria-label="Sessions">
        {list.map((t) => (
          <label key={t.id}>
            <input type="checkbox" checked={!out.includes(t.id)} onChange={() => flip(t.id)} />
            <span className="cut" style={{ flex: 1 }}>{t.session.name || t.session.host}{t.endpoint && ' · ' + t.endpoint}</span>
            {!!t.session.criticality && <Criticality n={t.session.criticality} />}{t.session.production && <Production />}
          </label>
        ))}
      </div>
      {list.length > 2 && <div style={{ display: 'flex', gap: 8 }}><Btn onClick={() => setOut([])}>Choose all</Btn><Btn onClick={() => setOut(list.map((t) => t.id))}>Choose none</Btn></div>}
    </Modal>
  );
}

const guards = [['always', 'For every paste'], ['multiline', 'When there is a line break'], ['production', 'Only in production']] as const;
/** Shows the exact text before it is pasted. It can be edited here, and nothing else changes it. */
export function PasteDialog({ tab, text, destinations: snapshot, retry }: Extract<Dialog, { kind: 'paste' }>) {
  const tabs = useApp((s) => s.tabs);
  const guard = useApp((s) => s.cfg.settings.pasteGuard);
  const [to] = useState(() => Object.keys(snapshot));
  const [approved, approve] = useState(false);
  const changed = !unchanged(snapshot, tabs);
  const production = to.some((x) => tabs[x]?.session.production);
  const review = !!retry || (production && to.length > 1);
  const first = useMemo(() => clean(text), [text]);
  const [v, setV] = useState(first.text);
  const [enter, setEnter] = useState(first.text.endsWith('\n'));
  const numbers = useRef<HTMLDivElement>(null);
  const [how, setHow] = useState<PaceInfo | null>(null);
  const [pace, setPace] = useState('');
  useEffect(() => {
    // The slowest of them counts: a console, if there is one.
    void Promise.all(to.map((x) => api.PaceOf(x))).then((l) => setHow(l.find((x) => x.console) ?? l[0] ?? null), () => {});
  }, [to]);
  const lines = v.replace(/\n$/, '').split('\n');
  const all = enter ? (v.endsWith('\n') ? v : v + '\n') : v.replace(/\n+$/, '');
  const close = () => (set({ dialog: null }), termOf(tab)?.term.focus());
  const send = () => {
    if (changed || (review && !approved)) return;
    close();
    pasteTo(snapshot, all, pace, retry);
  };
  const now = pace || how?.pace;
  const paced = !!how;
  const long = longLines(v);
  const bracketed = to.every((x) => termOf(x)?.term.modes.bracketedPasteMode);
  return (
    <Modal
      width={720} title={`Paste into ${names(to)}?`} onClose={close} onSubmit={send}
      foot={<>
        <span style={{ flex: 1 }}><Switch on={enter} onChange={setEnter}>Press Enter at the end</Switch></span>
        <Btn onClick={close}>Cancel</Btn>
        <Btn pri type="submit" disabled={changed || (review && !approved)} style={production ? { background: 'var(--prod)', color: '#fff' } : undefined}>Paste {lines.length === 1 ? 'the line' : `${lines.length} lines`}</Btn>
      </>}
    >
      {(first.controls > 0 || first.hidden > 0) && <span className="warn">{[first.controls && `${first.controls} control ${first.controls === 1 ? 'character' : 'characters'}`, first.hidden && `${first.hidden} invisible ${first.hidden === 1 ? 'character' : 'characters'}`].filter(Boolean).join(' and ')} taken out. Such characters can hide what a text really does.</span>}
      <Targets ids={to} />
      {changed && <span role="alert">A destination disconnected or reconnected. Close this preview and choose the targets again.</span>}
      {review && <Switch on={approved} onChange={approve}>{retry ? 'I checked which lines already ran and reviewed the retry below' : 'Confirm sending to the production devices shown above'}</Switch>}
      <div className="f paste" style={{ height: 'min(340px,42vh)' }}>
        <div ref={numbers} aria-hidden="true" className="m g numbers">{v.split('\n').map((_, i) => <div key={i}>{i + 1}</div>)}</div>
        <textarea className="m" autoFocus aria-label="Text to paste" value={v} wrap="off" onScroll={(e) => numbers.current && (numbers.current.scrollTop = e.currentTarget.scrollTop)} onChange={(e) => setV(clean(e.target.value).text)} onKeyDown={(e) => e.key === 'Enter' && (e.ctrlKey || e.metaKey) && (e.preventDefault(), send())} spellCheck={false} />
      </div>
      <span className="g">{bracketed ? 'The program that runs there gets it as one paste.' : 'Each line runs as if you typed it and pressed Enter.'}</span>
      {long > 0 && <div style={{ display: 'flex', gap: 9, alignItems: 'center' }}><span className="warn" style={{ flex: 1 }}>{long === 1 ? 'One line of the certificate or key is' : `${long} lines of the certificate or key are`} longer than usual. Many devices cut long lines.</span><Btn onClick={() => setV(breakUp(v))}>Break it into lines of 64</Btn></div>}
      {paced && <div className="box" style={{ gap: 7, padding: '10px 12px' }}>
        <div style={{ display: 'flex', gap: 9, alignItems: 'center' }}>
          <span style={{ flex: 1 }}>{how.console ? 'This goes to a console' : 'How fast'}</span>
          <Seg label="How fast" value={now ?? ''} onChange={setPace} options={[['strict', 'Strict'], ['echo', 'Best effort'], ['fixed', 'Fixed delay'], ['fast', 'All at once']]} />
        </div>
        <span className={now === 'fast' && how.console ? 'warn' : 'g'}>{now === 'strict' ? 'Enter waits for a full echo. Unverifiable lines require a decision.' : now === 'echo'
          ? `Checks the echo where possible. A prompt does not prove success.${how.perSecond ? ` It takes ${lasts((all.length / how.perSecond) * 1.4)}, because of the speed of the line.` : ''}`
          : now === 'fixed' ? 'With the pauses that are set for this session. Nobody looks at what comes back.'
          : how.console ? 'A console can lose characters this way: letters go missing, or two lines become one.' : 'Nobody looks at what comes back.'}</span>
      </div>}
      <span style={{ display: 'flex', alignItems: 'center', gap: 9 }} className="g">
        Show this window
        <span className="seg" role="group" aria-label="Show this window">{guards.map(([k, n]) => <button type="button" key={k} className={guard === k ? 'y' : ''} aria-pressed={guard === k} onClick={() => saveSettings({ pasteGuard: k })} style={{ padding: '0 9px' }}>{n}</button>)}</span>
      </span>
    </Modal>
  );
}

export interface Wrong { strict?: boolean; unsent?: boolean; line: number; lines: number; sent: string; came: string }
/** A line that has not come back as it was sent. The device has not run it, because Enter was not sent. */
export function WrongLine({ name, q, answer }: { name: string; q: Wrong; answer: (v: unknown) => void }) {
  const silent = !q.came;
  const [same, sent, came, end] = parting(q.sent, q.came);
  return (
    <Modal
      width={660} title={q.unsent ? 'Confirm unverified input on ' + name : silent ? `${name} does not answer` : `Line ${q.line} of ${q.lines} did not arrive whole`} onClose={() => answer('stop')} onSubmit={() => answer('stop')}
      foot={<><Btn pri type="submit">Stop here</Btn><Btn onClick={() => answer('on')}>{q.strict ? 'Submit this line unverified' : silent ? 'Go on without checking' : 'Submit as shown'}</Btn>{!q.unsent && <Btn onClick={() => answer('again')}>Erase it, send it again</Btn>}</>}
    >
      <span>{q.unsent ? "This prompt may hide input, or this line contains only Enter. Nothing on this line was sent. Check the device for earlier input before continuing." : silent ? `Nothing has come back of line ${q.line} of ${q.lines}. It has not been sent off, and neither has anything after it.` : 'Enter was withheld. Check the prompt before continuing.'}</span>
      {!q.unsent && <Field label="Sent"><div className="m sentence">{silent ? q.sent : <>{same}{sent && <mark>{sent}</mark>}{end}</>}</div></Field>}
      {!silent && <Field label="Came back"><div className="m sentence">{same}<mark>{came || '\u00a0'}</mark>{end}</div></Field>}
      {!q.unsent && <span className="g">Retry sends Ctrl+U, then types more slowly. Check that Ctrl+U clears the line on this device.</span>}
    </Modal>
  );
}

/** Keep a broadcast visible when a workspace is switched. Retrying opens
 * a fresh review of only the chosen failed destination. */
export function Deliveries() {
  const rows = useApp((s) => s.deliveries);
  const tabs = useApp((s) => s.tabs);
  if (!rows.length) return null;
  return <section className="bar" aria-label="Broadcast results" style={{ maxHeight: 152, overflowY: 'auto', padding: '5px 10px', fontSize: 13 }}>
    <div style={{ display: 'flex', justifyContent: 'space-between' }}>
      <strong>Broadcast results</strong>
      <button type="button" onClick={() => set({ deliveries: [] })}>Dismiss</button>
    </div>
    {rows.map((d) => {
      const j = d.job, failed = !!d.error || j?.state === 'failed' || j?.state === 'stopped' || j?.delivery === 'rejected';
      const current = unchanged({ [d.tab]: d.generation }, tabs);
      const status = d.error || (!j ? 'Queued' : j.state === 'running' ? j.file || (j.size ? 'Line ' + ((j.done ?? 0) + 1) + ' of ' + j.size : 'Sending') :
        [j.state === 'stopped' ? 'Canceled' : j.error || j.state, j.delivery, j.submitted && j.submitted + ' submitted'].filter(Boolean).join(' · '));
      return <div key={d.key} style={{ display: 'flex', alignItems: 'center', gap: 10, minHeight: 25 }}>
        <span className="cut" title={d.name} style={{ flex: 1 }}>{d.name}</span>
        {tabs[d.tab]?.session.production && <Production />}
        <span className={failed ? 'warn' : 'g'} role="status">{status}</span>
        {j?.state === 'running' && <Btn onClick={() => void api.StopJob(j.id)}>Stop</Btn>}
        {failed && current && d.text && <Btn onClick={() => {
          const to = { [d.tab]: d.generation };
          if (d.macro) set({ popup: { kind: 'send', title: 'Repeat the entire macro after checking partial results', tabs: [d.tab], text: d.text!, danger: true,
            run: () => macroTo(to, d.macro!, d.text!, termOf(d.tab)?.term.getSelection() ?? '', d.key) } });
          else set({ dialog: { kind: 'paste', retry: d.key, destinations: to, tab: d.tab, text: d.text! } });
        }}>Review retry</Btn>}
      </div>;
    })}
  </section>;
}
