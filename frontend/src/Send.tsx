// What is shown before a text goes to a terminal.
import { useMemo, useRef, useState } from 'react';
import { clean, readable, risksOf } from './risk';
import { get, saveSettings, set, targets, toast, useApp, type Popup } from './state';
import { pasteTo, termOf } from './term';
import { Btn, Criticality, Led, Modal, Off, Production, Switch } from './ui';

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

/** The question before a button that can do harm, or that reaches many. */
export function SendDialog({ q }: { q: Extract<Popup, { kind: 'send' }> }) {
  const close = () => set({ popup: null });
  const risks = risksOf(q.text);
  return (
    <Modal width={560} title={`${q.title} ${q.tabs.length ? `on ${names(q.tabs)}` : ''}?`} onClose={close} onSubmit={() => (close(), q.run())} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" style={risks.length || q.danger ? { background: 'var(--prod)', color: '#fff' } : undefined}>{q.tabs.length > 1 ? `Send to all ${q.tabs.length}` : q.ok ?? 'Send'}</Btn></>}>
      {risks.map((r) => <span key={r.why} className="warn"><span className="m">{r.text}</span> {r.why}.</span>)}
      <Targets ids={q.tabs} />
      {q.text && <pre className="f m view" style={{ maxHeight: 220 }}>{readable(q.text)}</pre>}
    </Modal>
  );
}

const guards = [['multiline', 'Look at text with several lines'], ['always', 'Look at everything'], ['never', 'Only what is dangerous']] as const;
/** Shows a text before it is pasted, to change it or to send it piece by piece. */
export function PasteDialog({ tab, text }: { tab: string; text: string }) {
  const tabs = useApp((s) => s.tabs);
  const guard = useApp((s) => s.cfg.settings.pasteGuard);
  const [to] = useState(() => targets(tab));
  const first = useMemo(() => clean(text), [text]);
  const [v, setV] = useState(first.text);
  const [enter, setEnter] = useState(first.text.endsWith('\n'));
  const numbers = useRef<HTMLDivElement>(null);
  const body = v.replace(/\n+$/, '');
  const lines = body.split('\n');
  const all = body + (enter ? '\n' : '');
  const risks = risksOf(all);
  const close = () => (set({ dialog: null }), termOf(tab)?.term.focus());
  const send = () => {
    close();
    pasteTo(to, all);
  };
  const production = to.some((x) => tabs[x]?.session.production);
  const bracketed = to.every((x) => termOf(x)?.term.modes.bracketedPasteMode);
  const change = (f: (l: string) => string | null) => setV(lines.map(f).filter((l): l is string => l !== null).join('\n'));
  return (
    <Modal
      width={720} title={`Paste into ${names(to)}?`} onClose={close} onSubmit={send}
      foot={<>
        <span style={{ flex: 1 }}><Switch on={enter} onChange={setEnter}>Press Enter at the end</Switch></span>
        <Btn onClick={close}>Cancel</Btn>
        <Btn pri type="submit" style={risks.length || production ? { background: 'var(--prod)', color: '#fff' } : undefined}>Paste {lines.length === 1 ? 'the line' : `${lines.length} lines`}</Btn>
      </>}
    >
      {risks.map((r) => <span key={r.why} className="warn"><span className="m">{r.text}</span> {r.why}.</span>)}
      {(first.controls > 0 || first.hidden > 0) && <span className="warn">{[first.controls && `${first.controls} control ${first.controls === 1 ? 'character' : 'characters'}`, first.hidden && `${first.hidden} invisible ${first.hidden === 1 ? 'character' : 'characters'}`].filter(Boolean).join(' and ')} taken out. Such characters can hide what a text really does.</span>}
      <Targets ids={to} />
      <div className="f paste" style={{ height: 'min(340px,42vh)' }}>
        <div ref={numbers} aria-hidden="true" className="m g numbers">{v.split('\n').map((_, i) => <div key={i}>{i + 1}</div>)}</div>
        <textarea className="m" autoFocus aria-label="Text to paste" value={v} wrap="off" onScroll={(e) => numbers.current && (numbers.current.scrollTop = e.currentTarget.scrollTop)} onChange={(e) => setV(clean(e.target.value).text)} onKeyDown={(e) => e.key === 'Enter' && (e.ctrlKey || e.metaKey) && (e.preventDefault(), send())} spellCheck={false} />
      </div>
      <div style={{ display: 'flex', gap: 7, flexWrap: 'wrap', alignItems: 'center' }}>
        <Btn onClick={() => change((l) => l.trim() || null)} label="Without spaces around the lines and without empty lines">Tidy up</Btn>
        <Btn onClick={() => change((l) => (/^\s*[!#]/.test(l) ? null : l))} label="Without lines that begin with ! or #">Drop comments</Btn>
        <Btn onClick={() => change((l) => l.replace(/^(?:\S+@\S+[:~][^#$]*[#$]|PS [^>]*>|[\w.\-/:]+(?:\([\w-]+\))?[#>])\s?/, ''))} label="Without the prompts that were copied along">Drop prompts</Btn>
        <Btn disabled={lines.length < 2} onClick={() => setV(lines.map((l) => l.trim()).filter(Boolean).join(' '))}>Join lines</Btn>
        <span style={{ flex: 1 }} />
        <span className="g">{bracketed ? 'The program there gets it as one paste.' : 'Every line runs as if it was typed.'}</span>
      </div>
      <label style={{ display: 'flex', alignItems: 'center', gap: 9 }} className="g">
        Before a paste
        <span className="seg" role="group" aria-label="Before a paste">{guards.map(([k, n]) => <button type="button" key={k} className={guard === k ? 'y' : ''} aria-pressed={guard === k} onClick={() => (saveSettings({ pasteGuard: k }), toast(k === 'never' ? 'Only dangerous commands, control characters and production sessions are shown from now on.' : 'Changed for all sessions.'))}>{n}</button>)}</span>
      </label>
    </Modal>
  );
}
