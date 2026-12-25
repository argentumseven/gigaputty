// The commands of a session: what was typed in this window, and what the device
// has kept. A history can have passwords in it. It is only in this pane, and
// gone when the pane closes or another session is shown.
import { useEffect, useMemo, useRef, useState } from 'react';
import { api, type DeviceHistory, type Typed, type HistoryPlan, type TabInfo } from './api';
import { copy } from './bridge';
import { allowed, clock, fits, groups, once, pieces, withWay, words, type Only } from './history';
import { openMenu } from './menu';
import { focused, get, set, toast, useApp } from './state';
import { termOf } from './term';
import { Btn, Ic, IconBtn, Seg, Select, Text } from './ui';

export function HistoryPane() {
  const t = useApp(focused);
  const panels = useApp((s) => s.panels);
  return (
    <aside className="tile" aria-label="Command history" style={{ width: Math.max(panels.paneWidth, 380), flex: 'none' }}>
      <div className="hd" style={{ height: 40, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, fontSize: 15 }}>Command history</strong>
        <span className="g cut" style={{ flex: 1 }}>{t?.session.name}</span>
        <IconBtn icon="right" label="Hide this pane" onClick={hide} />
      </div>
      {t && !['sftp', 'ftp', 'ftps'].includes(t.session.protocol) ? <History key={t.id} t={t} /> : <p className="g" style={{ padding: '0 13px' }}>Open a session to see its commands.</p>}
    </aside>
  );
}
function hide() {
  set((s) => ({ panels: { ...s.panels, pane: null } }));
  const t = focused(get());
  if (t) termOf(t.id)?.term.focus();
}

const step = 300; // so many rows at once

function History({ t }: { t: TabInfo }) {
  const [from, setFrom] = useState<'window' | 'device'>('window');
  const [mine, setMine] = useState<Typed[]>([]);
  const [theirs, setTheirs] = useState<DeviceHistory | null>(null);
  const [text, setText] = useState('');
  const [only, setOnly] = useState<Only>('all');
  const [at, setAt] = useState<Typed | null>(null);
  const [most, setMost] = useState(step);
  const field = useRef<HTMLInputElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const term = termOf(t.id);

  // What was typed here is read from the output that is in memory anyway.
  useEffect(() => {
    if (from !== 'window') return;
    let gone = false;
    let timer = 0;
    let busy = false;
    let again = false;
    const read = async () => {
      if (busy) return void (again = true);
      busy = true;
      const l = await api.Commands(t.id).catch(() => null);
      busy = false;
      if (gone) return;
      if (l) setMine(l.toReversed());
      if (again) (again = false, later());
    };
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void read(), 500);
    };
    void read();
    const off = term?.term.onWriteParsed(later);
    return () => (gone = true, window.clearTimeout(timer), off?.dispose());
  }, [t.id, from]);
  useEffect(() => () => void termOf(t.id)?.showLine(null), []);
  useEffect(() => void field.current?.focus(), [from, theirs]);
  // The shortcut goes to the search when the pane is there already.
  useEffect(() => {
    const go = () => (field.current?.focus(), field.current?.select());
    window.addEventListener('history', go);
    return () => window.removeEventListener('history', go);
  }, []);

  const all = useMemo(() => (from === 'window' ? mine : once(theirs?.entries ?? [])), [from, mine, theirs]);
  const kinds = useMemo(() => (['config', 'root'] as const).filter((k) => all.some((e) => allowed(e, k)) && all.some((e) => !allowed(e, k))), [all]);
  const now: Only = kinds.includes(only as 'config') ? only : 'all';
  const w = useMemo(() => words(text), [text]);
  const list = useMemo(() => all.filter((e) => allowed(e, now) && fits(e, w)), [all, now, w]);
  const shown = list.slice(0, most);
  useEffect(() => setMost(step), [from, text, now]);

  // The same command is another object after each reading.
  const id = (e: Typed | null) => e && JSON.stringify([e.line, e.after, e.at, e.when, e.command, e.path, e.user]);
  const pick = (e: Typed | null, show = true) => {
    setAt(e);
    if (show && from === 'window') {
      const found = termOf(t.id)?.showLine(e ? { text: e.line ?? '', after: e.after ?? 0 } : null);
      if (e && !found) toast('Its output is no longer in the window.');
    }
  };
  const put = (e: Typed) => {
    if (e.cut) return toast('The device has shown only a part of this command.');
    void termOf(t.id)?.paste(e.command);
    termOf(t.id)?.term.focus();
  };
  const move = (by: number) => {
    const i = shown.findIndex((e) => id(e) === id(at));
    const next = shown[i < 0 ? 0 : Math.max(0, Math.min(shown.length - 1, i + by))];
    if (next) pick(next);
  };
  useEffect(() => void box.current?.querySelector('[data-now]')?.scrollIntoView({ block: 'nearest' }), [at]);

  const menu = (ev: React.MouseEvent, e: Typed) => {
    ev.preventDefault();
    pick(e, false);
    openMenu(ev, 'Command', [
      from === 'window' && { name: 'Show in the window', icon: 'search', run: () => pick(e) },
      { name: 'Put at the prompt', icon: 'note', off: e.cut, run: () => put(e) },
      { name: 'Copy', icon: 'copy', run: () => copy(e.command) },
      !!e.path?.length && e.known && { name: 'Copy with context', icon: 'copy', run: () => copy(withWay(e)) },
    ]);
  };

  return (
    <div
      style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') (e.stopPropagation(), text ? setText('') : hide());
        else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') (e.preventDefault(), move(e.key === 'ArrowDown' ? 1 : -1));
        else if (e.key === 'Enter' && at && e.target === field.current) (e.preventDefault(), put(at));
      }}
    >
      <div style={{ padding: '10px 12px', display: 'flex', flexDirection: 'column', gap: 9, flex: 'none' }}>
        <div className="full"><Seg label="Which commands" value={from} onChange={(v) => (setFrom(v), pick(null))} options={[['window', 'This window'], ['device', 'On the device']]} /></div>
        {from === 'device' && <Ask t={t} got={theirs} onGot={setTheirs} />}
        {(from === 'window' || theirs) && (
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <span className="f seek" style={{ flex: 1, minWidth: 0 }}>
              <Ic n="search" s={13} />
              <input ref={field} aria-label="Search the commands" placeholder="Words, a port, a user" value={text} spellCheck={false} autoComplete="off" onChange={(e) => (setText(e.target.value), setAt(null))} />
              {text && <button type="button" className="g" aria-label="Clear the search" onClick={() => (setText(''), field.current?.focus())}><Ic n="x" s={11} /></button>}
            </span>
            {kinds.length > 0 && <Select label="Which level" style={{ width: 132 }} value={now} onChange={(v) => setOnly(v as Only)} options={[['all', 'All levels'], ...kinds.map((k): [string, string] => [k, k === 'config' ? 'Configuration' : 'As another user'])]} />}
          </div>
        )}
      </div>
      {(from === 'window' || theirs) && <div className="g" style={{ padding: '0 13px 6px', display: 'flex', flex: 'none' }}><span style={{ flex: 1 }}>Newest first</span><span aria-live="polite">{list.length === all.length ? `${all.length}` : `${list.length} of ${all.length}`}</span></div>}
      <div ref={box} className="past" role="listbox" aria-label="Commands" style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '0 8px 10px' }}>
        {from === 'window' && !all.length && <p className="g" style={{ padding: '0 5px' }}>Commands appear here as you type them, with the user and the level of the configuration they were given at.</p>}
        {all.length > 0 && !list.length && <p className="g" style={{ padding: '0 5px' }}>No command has all of these words.</p>}
        {theirs && from === 'device' && !all.length && <p className="g" style={{ padding: '0 5px' }}>The device has no commands in its list.</p>}
        {groups(shown).map((g, i) => (
          <section key={i}>
            {(g.who || g.way.length > 0) && (
              <header title={[g.who, ...g.way].join(' › ')}>
                <span className="g">{mark(g.who, w)}</span>
                {g.way.map((x, k) => <span key={k} className="m"><i aria-hidden="true">›</i>{mark(x, w)}</span>)}
              </header>
            )}
            {g.list.map((e, k) => {
              const on = !!at && id(e) === id(at);
              return (
                <div key={k} role="option" aria-selected={on} data-now={on || undefined} className={'did' + (on ? ' y' : '')} onClick={() => pick(e)} onDoubleClick={() => put(e)} onContextMenu={(ev) => menu(ev, e)}>
                  <div>
                    <code className="m">{mark(e.command, w)}{e.cut && <span className="g" title="The device has shown only a part of it">…</span>}</code>
                    {e.refused && <span className="no" title={e.refused}>refused</span>}
                    <time className="g">{e.at ? clock(e.at) : e.when}</time>
                  </div>
                  {on && (
                    <div className="acts">
                      <Btn icon="note" disabled={e.cut} onClick={(ev) => (ev.stopPropagation(), put(e))}>Put at the prompt</Btn>
                      <Btn icon="copy" onClick={(ev) => (ev.stopPropagation(), copy(e.command))}>Copy</Btn>
                      {!!e.path?.length && e.known && <Btn onClick={(ev) => (ev.stopPropagation(), copy(withWay(e)))}>Copy with context</Btn>}
                    </div>
                  )}
                </div>
              );
            })}
          </section>
        ))}
        {list.length > most && <Btn onClick={() => setMost(most + step)} style={{ margin: '8px 5px' }}>Show {Math.min(step, list.length - most)} more</Btn>}
      </div>
    </div>
  );
}

const mark = (text: string, w: string[]) => pieces(text, w).map(([x, on], i) => (on ? <mark key={i}>{x}</mark> : x));

/** Asks the device, and only when the button is pressed. */
function Ask({ t, got, onGot }: { t: TabInfo; got: DeviceHistory | null; onGot: (h: DeviceHistory | null) => void }) {
  const [plan, setPlan] = useState<HistoryPlan | null>(null);
  const [command, setCommand] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const look = () => api.PlanHistory(t.id).then((p) => (setPlan(p), setCommand((c) => (p.sources?.some((x) => x.command === c) || (c && !p.sources?.length) ? c : p.sources?.[0]?.command ?? ''))), (e) => setError(e.message));
  useEffect(() => {
    // It follows the prompt, which can be another one after "enable" or "sudo -i".
    void look();
    let timer = 0;
    const off = termOf(t.id)?.term.onWriteParsed(() => (window.clearTimeout(timer), (timer = window.setTimeout(() => void look(), 400))));
    return () => (window.clearTimeout(timer), off?.dispose());
  }, [t.id, t.state]);
  const ask = async () => {
    if (busy || !plan || plan.why || !command.trim()) return;
    setBusy(true);
    setError('');
    const h = await api.AskHistory(t.id, command, !!plan.unsure).catch((e) => void setError(e.message));
    setBusy(false);
    if (h) onGot(h);
  };
  if (!plan) return null;
  const source = plan.sources?.find((x) => x.command === command);
  if (got) return (
    <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
      <span className="g cut" style={{ flex: 1 }} title={command}>Asked at <span className="m">{got.prompt}</span></span>
      <Btn onClick={() => (setError(''), onGot(null))}>Ask again</Btn>
    </div>
  );
  return (
    <form onSubmit={(e) => (e.preventDefault(), void ask())} style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
      {(plan.sources?.length ?? 0) > 1 && <div className="full"><Seg label="Which list" value={source?.command ?? ''} onChange={(v) => setCommand(v)} options={plan.sources!.map((x) => [x.command, x.name])} /></div>}
      <Text mono label="Command that shows the history" value={command} onChange={setCommand} placeholder="Command that shows the history" />
      <span className="g">{source ? `${source.note}. ` : !plan.sources?.length ? 'No command is known for this system. ' : ''}The command is typed into this session for you. The answer appears only here, not in the terminal or the log, and is gone when you close this pane.</span>
      {plan.why ? <span className="warn">{plan.why[0].toUpperCase() + plan.why.slice(1)}.</span> : plan.unsure ? <span className="warn">The last line is <span className="m">{plan.line || 'empty'}</span>. Ask only if that is the prompt.</span> : null}
      {error && <span className="warn" style={{ overflowWrap: 'anywhere' }}>{error[0].toUpperCase() + error.slice(1)}</span>}
      <div><Btn pri type="submit" disabled={busy || !!plan.why || !command.trim()}>{busy ? 'Asking…' : plan.unsure && !plan.why ? 'It is the prompt, ask' : 'Ask the device'}</Btn></div>
    </form>
  );
}

/** Opens the pane, goes to its search, or closes it from there. */
export function toggleHistory() {
  const s = get();
  if (s.panels.pane !== 'history') return set({ panels: { ...s.panels, pane: 'history' } });
  if (document.activeElement?.closest('[aria-label="Command history"]')) return hide();
  window.dispatchEvent(new Event('history'));
}
