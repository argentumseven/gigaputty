// What is shown before a text goes to a terminal.
import { useEffect, useMemo, useRef, useState } from 'react';
import { api, type PaceInfo } from './api';
import { breakUp, clean, lasts, longLines, parting, readable } from './clean';
import { get, saveSettings, set, targets, useApp, type Popup } from './state';
import { pasteTo, termOf } from './term';
import { Btn, Criticality, Field, Led, Modal, Off, Production, Seg, Switch } from './ui';

/** The sessions that get something. */
function Targets({ ids }: { ids: string[] }) {
  const tabs = useApp((s) => s.tabs);
  const list = ids.map((id) => tabs[id]).filter(Boolean);
  if (list.length < 2 && !list.some((t) => t.session.production || t.session.criticality)) return null;
  return (
    <div className="targets" aria-label="Goes to">
      {list.map((t) => <span key={t.id}>{t.state === 'open' ? <Led c="up" s={7} /> : <Off />}<span className="cut">{t.session.name || t.session.host}</span>{!!t.session.criticality && <Criticality n={t.session.criticality} />}{t.session.production && <Production />}</span>)}
    </div>
  );
}
const names = (ids: string[]) => (ids.length === 1 ? (get().tabs[ids[0]]?.session.name ?? 'the session') : `${ids.length} sessions`);

/** The question before a button runs. */
export function SendDialog({ q }: { q: Extract<Popup, { kind: 'send' }> }) {
  const close = () => set({ popup: null });
  return (
    <Modal width={560} title={`${q.title} ${q.tabs.length ? `on ${names(q.tabs)}` : ''}?`} onClose={close} onSubmit={() => (close(), q.run())} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" style={q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.tabs.length > 1 ? `Send to all ${q.tabs.length}` : q.ok ?? 'Send'}</Btn></>}>
      <Targets ids={q.tabs} />
      {q.text && <pre className="f m view" style={{ maxHeight: 220 }}>{readable(q.text)}</pre>}
    </Modal>
  );
}

/** Chooses the terminals that get the same keys. */
export function ShareDialog({ ids }: { ids: string[] }) {
  const tabs = useApp((s) => s.tabs);
  const list = ids.map((id) => tabs[id]).filter((t) => t?.state === 'open');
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
            <span className="cut" style={{ flex: 1 }}>{t.session.name || t.session.host}</span>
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
export function PasteDialog({ tab, text }: { tab: string; text: string }) {
  const tabs = useApp((s) => s.tabs);
  const guard = useApp((s) => s.cfg.settings.pasteGuard);
  const [to] = useState(() => targets(tab));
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
    close();
    pasteTo(to, all, pace);
  };
  const production = to.some((x) => tabs[x]?.session.production);
  const now = pace || how?.pace;
  const paced = !!how && (how.console || how.pace !== 'fast') && (lines.length > 1 || all.length > 64);
  const long = longLines(v);
  const bracketed = to.every((x) => termOf(x)?.term.modes.bracketedPasteMode);
  return (
    <Modal
      width={720} title={`Paste into ${names(to)}?`} onClose={close} onSubmit={send}
      foot={<>
        <span style={{ flex: 1 }}><Switch on={enter} onChange={setEnter}>Press Enter at the end</Switch></span>
        <Btn onClick={close}>Cancel</Btn>
        <Btn pri type="submit" style={production ? { background: 'var(--prod)', color: '#fff' } : undefined}>Paste {lines.length === 1 ? 'the line' : `${lines.length} lines`}</Btn>
      </>}
    >
      {(first.controls > 0 || first.hidden > 0) && <span className="warn">{[first.controls && `${first.controls} control ${first.controls === 1 ? 'character' : 'characters'}`, first.hidden && `${first.hidden} invisible ${first.hidden === 1 ? 'character' : 'characters'}`].filter(Boolean).join(' and ')} taken out. Such characters can hide what a text really does.</span>}
      <Targets ids={to} />
      <div className="f paste" style={{ height: 'min(340px,42vh)' }}>
        <div ref={numbers} aria-hidden="true" className="m g numbers">{v.split('\n').map((_, i) => <div key={i}>{i + 1}</div>)}</div>
        <textarea className="m" autoFocus aria-label="Text to paste" value={v} wrap="off" onScroll={(e) => numbers.current && (numbers.current.scrollTop = e.currentTarget.scrollTop)} onChange={(e) => setV(clean(e.target.value).text)} onKeyDown={(e) => e.key === 'Enter' && (e.ctrlKey || e.metaKey) && (e.preventDefault(), send())} spellCheck={false} />
      </div>
      <span className="g">{bracketed ? 'The program that runs there gets it as one paste.' : 'Each line runs as if you typed it and pressed Enter.'}</span>
      {long > 0 && <div style={{ display: 'flex', gap: 9, alignItems: 'center' }}><span className="warn" style={{ flex: 1 }}>{long === 1 ? 'One line of the certificate or key is' : `${long} lines of the certificate or key are`} longer than usual. Many devices cut long lines.</span><Btn onClick={() => setV(breakUp(v))}>Break it into lines of 64</Btn></div>}
      {paced && <div className="box" style={{ gap: 7, padding: '10px 12px' }}>
        <div style={{ display: 'flex', gap: 9, alignItems: 'center' }}>
          <span style={{ flex: 1 }}>{how.console ? 'This goes to a console' : 'How fast'}</span>
          <Seg label="How fast" value={now ?? ''} onChange={setPace} options={[['echo', 'With care'], ...(how.pace === 'fixed' ? [['fixed', 'With pauses'] as [string, string]] : []), ['fast', 'All at once']]} />
        </div>
        <span className={now === 'fast' && how.console ? 'warn' : 'g'}>{now === 'echo'
          ? `A line is only sent off when all of it has come back as it was sent, and the next one when the device is ready.${how.perSecond ? ` It takes ${lasts((all.length / how.perSecond) * 1.4)}, because of the speed of the line.` : ''}`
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

export interface Wrong { line: number; lines: number; sent: string; came: string }
/** A line that has not come back as it was sent. The device has not run it, because Enter was not sent. */
export function WrongLine({ name, q, answer }: { name: string; q: Wrong; answer: (v: unknown) => void }) {
  const silent = !q.came;
  const [same, sent, came, end] = parting(q.sent, q.came);
  return (
    <Modal
      width={660} title={silent ? `${name} does not answer` : `Line ${q.line} of ${q.lines} did not arrive whole`} onClose={() => answer('stop')} onSubmit={() => answer('again')}
      foot={<><Btn onClick={() => answer('stop')}>Stop here</Btn><Btn onClick={() => answer('on')}>{silent ? 'Go on without checking' : 'Send it off as it is'}</Btn><Btn pri type="submit">Erase it, send it again</Btn></>}
    >
      <span>{silent ? `Nothing has come back of line ${q.line} of ${q.lines}. It has not been sent off, and neither has anything after it.` : 'It is still at the prompt. The device has not run it, because Enter was not sent.'}</span>
      <Field label="Sent"><div className="m sentence">{silent ? q.sent : <>{same}{sent && <mark>{sent}</mark>}{end}</>}</div></Field>
      {!silent && <Field label="Came back"><div className="m sentence">{same}<mark>{came || '\u00a0'}</mark>{end}</div></Field>}
      <span className="g">Erasing presses Ctrl+U, which most devices know. The rest goes with fewer characters at a time.</span>
    </Modal>
  );
}
