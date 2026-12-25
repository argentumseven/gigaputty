// What is shown before a text goes to a terminal.
import { useMemo, useRef, useState } from 'react';
import { clean, readable } from './clean';
import { get, saveSettings, set, targets, useApp, type Popup } from './state';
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
  const lines = v.replace(/\n$/, '').split('\n');
  const all = enter ? (v.endsWith('\n') ? v : v + '\n') : v.replace(/\n+$/, '');
  const close = () => (set({ dialog: null }), termOf(tab)?.term.focus());
  const send = () => {
    close();
    pasteTo(to, all);
  };
  const production = to.some((x) => tabs[x]?.session.production);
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
      <span style={{ display: 'flex', alignItems: 'center', gap: 9 }} className="g">
        Show this window
        <span className="seg" role="group" aria-label="Show this window">{guards.map(([k, n]) => <button type="button" key={k} className={guard === k ? 'y' : ''} aria-pressed={guard === k} onClick={() => saveSettings({ pasteGuard: k })} style={{ padding: '0 9px' }}>{n}</button>)}</span>
      </span>
    </Modal>
  );
}
