// Only filtered entries and terminal positions cross the history bridge.
import { useEffect, useMemo, useRef, useState } from 'react';
import { api, type DeviceHistory, type EarlierCommands, type HistoryPlan, type TabInfo, type Typed, type Visit } from './api';
import { copy } from './bridge';
import { allowed, clock, fits, groups, once, pieces, span, withWay, words, type Only } from './typed';
import { openMenu } from './menu';
import { attempt, focused, get, saveSettings, set, toast, useApp } from './state';
import { termOf } from './term';
import { Btn, Ic, IconBtn, Modal, Seg, Select, Switch, Text } from './ui';

export function HistoryPane() {
  const t = useApp(focused);
  const panels = useApp((s) => s.panels);
  return (
    <aside className="tile" aria-label="Command history" style={{ width: Math.max(panels.paneWidth, 380), flex: 'none' }}>
      <div className="hd" style={{ height: 40, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, fontSize: 15 }}>Command history</strong>
        <span className="g cut" style={{ flex: 1 }}></span>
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

export type Keep = 'session' | 'saved' | 'off';
export const keeps: [Keep, string][] = [['session', 'Until the session is closed'], ['saved', 'Between sessions, encrypted'], ['off', 'Not at all']];
/** What can be chosen here: without a vault there is no place for the key. */
export const useKeeps = () => {
  const off = useApp((s) => s.cfg.policy.off) ?? [];
  return { off: off.includes('commandHistory'), list: off.includes('savedPasswords') ? keeps.filter(([k]) => k !== 'saved') : keeps };
};

/** Destroys the commands of one session, and its output when that is wanted. */
export function PurgeDialog({ tab }: { tab: string }) {
  const t = useApp((s) => s.tabs[tab]);
  const [output, setOutput] = useState(false);
  const close = () => set({ popup: null });
  if (!t) return null;
  const go = async () => {
    close();
    if (!(await attempt(api.PurgeCommands(tab, output).then(() => true)))) return;
    if (output) termOf(tab)?.term.clear();
    toast('Commands purged.');
  };
  return (
    <Modal title="Purge the commands of this session?" onClose={close} onSubmit={() => void go()} foot={<><Btn onClick={close}>Cancel</Btn><Btn pri type="submit" style={{ background: 'var(--prod)', color: '#fff' }}>Purge</Btn></>}>
      <span>They are destroyed in memory, and on disk if some were saved. They cannot be brought back. What the device itself has kept stays there.</span>
      <Switch on={output} onChange={setOutput}>Clear the output in this window too. The commands can be read there</Switch>
    </Modal>
  );
}
export const purgeAll = () => set({ popup: { kind: 'confirm', title: 'Purge the commands of every session?', text: 'They are destroyed in memory, and on disk if some were saved, with the key for them. They cannot be brought back. What the devices themselves have kept stays there.', ok: 'Purge all', danger: true, run: () => void attempt(api.PurgeAllCommands().then(() => true)).then((ok) => ok && toast('All commands are gone.')) } });

function History({ t }: { t: TabInfo }) {
  const [from, setFrom] = useState<'window' | 'earlier' | 'device'>('window');
  const [mine, setMine] = useState<Typed[]>([]);
  const [theirs, setTheirs] = useState<DeviceHistory | null>(null);
  const [past, setPast] = useState<EarlierCommands | null>(null);
  const [problem, setProblem] = useState('');
  const locked = useApp((s) => s.cfg.vault.locked);
  const { off } = useKeeps();
  const shell = mine.length > 0 && mine.every((e) => e.shell);
  const [text, setText] = useState('');
  const [only, setOnly] = useState<Only>('all');
  const [at, setAt] = useState<Typed | null>(null);
  const [most, setMost] = useState(step);
  const field = useRef<HTMLInputElement>(null);
  const box = useRef<HTMLDivElement>(null);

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
      if (l) (setMine((l.list ?? []).toReversed()), setProblem(l.unsaved ?? ''));
      if (again) (again = false, later());
    };
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void read(), 500);
    };
    void read();
    const off = termOf(t.id)?.term.onWriteParsed(later); // it is not there yet when the session was opened just now
    window.addEventListener('commands', read);
    return () => (gone = true, window.clearTimeout(timer), window.removeEventListener('commands', read), off?.dispose());
  }, [t.id, from, t.commands, t.state]);
  const readPast = () => void api.EarlierCommands(t.id).then((x) => (setPast(x), setProblem('')), (e) => (setPast(null), setProblem(e.message)));
  useEffect(() => {
    if (from !== 'earlier') return setPast(null);
    readPast();
    window.addEventListener('commands', readPast);
    return () => window.removeEventListener('commands', readPast);
  }, [t.id, from]);
  // What came from the vault goes with it.
  useEffect(() => void (locked && (setPast(null), setProblem('the password vault is locked'))), [locked]);
  useEffect(() => void (t.commands !== 'saved' && setFrom((f) => (f === 'earlier' ? 'window' : f))), [t.commands]);
  useEffect(() => () => void termOf(t.id)?.showLine(null), []);
  useEffect(() => void field.current?.focus(), [from, theirs]);
  // The shortcut goes to the search when the pane is there already.
  useEffect(() => {
    const go = () => (field.current?.focus(), field.current?.select());
    window.addEventListener('history', go);
    return () => window.removeEventListener('history', go);
  }, []);

  const visits = useMemo(() => new Map((past?.visits ?? []).flatMap((v) => (v.list ?? []).map((e): [Typed, Visit] => [e, v]))), [past]);
  const all = useMemo(() => (from === 'window' ? mine : from === 'earlier' ? [...visits.keys()].reverse() : once(theirs?.entries ?? [])), [from, mine, visits, theirs]);
  const kinds = useMemo(() => (['config', 'root'] as const).filter((k) => all.some((e) => allowed(e, k)) && all.some((e) => !allowed(e, k))), [all]);
  const now: Only = kinds.includes(only as 'config') ? only : 'all';
  const w = useMemo(() => words(text), [text]);
  const list = useMemo(() => all.filter((e) => allowed(e, now) && fits(e, w)), [all, now, w]);
  const shown = list.slice(0, most);
  const copyable = list.filter((e) => !e.hidden);
  useEffect(() => setMost(step), [from, text, now]);

  // The same command is another object after each reading.
  const has = from === 'window' || (from === 'earlier' ? !!past : !!theirs);
  const id = (e: Typed | null) => e && (from === 'window' ? e.origin : all.indexOf(e));
  const seek = useRef(0);
  useEffect(() => () => { seek.current++; }, [from, t.id]);
  const pick = (e: Typed | null, show = true) => {
    const request = ++seek.current;
    setAt(e);
    if (show && from === 'window') {
      const term = termOf(t.id);
      term?.showLine(null);
      if (!e?.origin || !e.rowsBack) return;
      // Resolve the position again if new output arrived since the last render.
      void api.Commands(t.id).then((x) => {
        if (request !== seek.current || term !== termOf(t.id)) return;
        const current = x.list?.find((item) => item.origin === e.origin);
        if (!term?.showLine(current?.rowsBack ?? null)) toast('No longer in scrollback.');
      }).catch(() => {});
    }
  };
  const put = (e: Typed) => {
    if (e.hidden) return;
    if (e.cut) return toast('The device has shown only a part of this command.');
    void termOf(t.id)?.paste(e.command, { insertOnly: true });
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
    if (e.hidden && (from !== 'window' || !e.rowsBack)) return;
    openMenu(ev, 'Command', [
      from === 'window' && !!e.rowsBack && { name: 'Show in the window', icon: 'search', run: () => pick(e) },
      !e.hidden && { name: 'Put at the prompt', icon: 'note', off: e.cut, run: () => put(e) },
      !e.hidden && { name: 'Copy', icon: 'copy', run: () => copy(e.command) },
      !e.hidden && !!e.path?.length && e.known && { name: 'Copy with context', icon: 'copy', run: () => copy(withWay(e)) },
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
        <div className="full"><Seg label="Which commands" value={from} onChange={(v) => (setFrom(v), pick(null))} options={[['window', 'This session'], ...(t.commands === 'saved' ? [['earlier', 'Earlier'] as ['earlier', string]] : []), ['device', 'On the device']]} /></div>
        {from === 'device' && <Ask t={t} got={theirs} onGot={setTheirs} />}
        {has && (
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <span className="f seek" style={{ flex: 1, minWidth: 0 }}>
              <Ic n="search" s={13} />
              <input ref={field} aria-label="Search the commands" placeholder="Command or interface" value={text} spellCheck={false} autoComplete="off" onChange={(e) => (setText(e.target.value), setAt(null))} />
              {text && <button type="button" className="g" aria-label="Clear the search" onClick={() => (setText(''), field.current?.focus())}><Ic n="x" s={11} /></button>}
            </span>
            {kinds.length > 0 && <Select label="Which level" style={{ width: 132 }} value={now} onChange={(v) => setOnly(v as Only)} options={[['all', 'All levels'], ...kinds.map((k): [string, string] => [k, k === 'config' ? 'Configuration' : 'Privileged'])]} />}
          </div>
        )}
      </div>
      {has && <div className="g" style={{ padding: '0 8px 4px 13px', display: 'flex', alignItems: 'center', gap: 2, minHeight: 28, flex: 'none' }}>
        <span style={{ flex: 1 }}>Newest first</span>
        <span aria-live="polite" style={{ paddingRight: 6 }}>{list.length === all.length ? `${all.length}` : `${list.length} of ${all.length}`}</span>
        {copyable.length > 0 && <IconBtn icon="copy" label="Copy visible commands, skipping hidden entries" onClick={() => copy(copyable.toReversed().map((e) => e.command).join('\n') + '\n')} />}
        {from !== 'device' && <IconBtn icon="trash" label="Purge the commands of this session" onClick={() => set({ popup: { kind: 'purge', tab: t.id } })} />}
      </div>}
      <div ref={box} className="past" role="listbox" aria-label="Commands" style={{ flex: 1, minHeight: 0, overflow: 'auto', padding: '0 8px 10px' }}>
        {from === 'window' && !all.length && <p className="g" style={{ padding: '0 5px' }}>{t.commands !== 'off' ? 'Commands appear after Enter. Sensitive or unrecognized text is hidden.' : `${off ? 'The administrator of this computer has turned off that commands are kept.' : 'The commands of this session are not kept.'} The device may have a list of its own.`}</p>}
        {from === 'earlier' && past && !all.length && <p className="g" style={{ padding: '0 5px' }}>Nothing was saved of earlier sessions yet.</p>}
        {from === 'earlier' && !past && problem && <div style={{ padding: '0 5px', display: 'flex', flexDirection: 'column', gap: 9, alignItems: 'flex-start' }}><span className="g">They cannot be read: {problem}.</span><Btn icon="lock" onClick={readPast}>Unlock and show them</Btn></div>}
        {from === 'earlier' && !!past?.damaged && <p className="warn" style={{ padding: '0 5px' }}>{past.damaged === 1 ? 'One part' : `${past.damaged} parts`} of what was saved cannot be read. It was damaged, or sealed with a key that is gone.</p>}
        {all.length > 0 && !list.length && <p className="g" style={{ padding: '0 5px' }}>No command has all of these words.</p>}
        {theirs && from === 'device' && !all.length && <p className="g" style={{ padding: '0 5px' }}>The device has no commands in its list.</p>}
        {groups(shown, from === 'earlier' ? (e) => visits.get(e) : undefined).map((g, i) => (
          <section key={i}>
            {g.of && <h3 className="h">{span(g.of)}</h3>}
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
                  {on && from === 'window' && !e.rowsBack && <span className="g">No longer in scrollback.</span>}
                  {on && !e.hidden && (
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
      {from !== 'device' && !off && <KeepBar t={t} shell={shell} problem={from === 'window' ? problem : ''} />}
    </div>
  );
}

/** How long they are kept, for this session. */
function KeepBar({ t, shell, problem }: { t: TabInfo; shell: boolean; problem: string }) {
  const { list } = useKeeps();
  const saved = !!t.session.id;
  const put = (commands: string) => {
    if (!saved) return saveSettings({ terminal: { ...get().cfg.settings.terminal, commands } });
    const s = get().cfg.sessions?.find((x) => x.id === t.session.id);
    if (s) void attempt(api.SaveSession({ ...s, terminal: { ...s.terminal, commands } }, {}));
  };
  return (
    <div className="foot">
      {shell && t.commands !== 'off'
        ? <span className="g">Only as long as its output is there. A shell has a longer list of its own, on the device.</span>
        : <>
          <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
            <span className="g" style={{ flex: 'none' }}>Keep them</span>
            <Select label="Keep them" style={{ flex: 1, minWidth: 0 }} value={t.commands} options={saved ? list : list.filter(([k]) => k !== 'saved')} onChange={put} />
          </div>
          <span className="g">{t.commands === 'off' ? 'Nothing is remembered.' : t.commands === 'saved' ? 'Encrypted in memory and on disk, safe from quantum computers too. The key is in the vault.' : 'Encrypted in memory, never on disk. Only this pane can read them.'}{!saved && ' This goes for every session that has no choice of its own.'}</span>
        </>}
      {problem && t.commands === 'saved' && <div style={{ display: 'flex', gap: 9, alignItems: 'center' }}><span className="warn" style={{ flex: 1 }}>Not saved yet: {problem}.</span><Btn onClick={() => void attempt(api.SaveCommands(t.id).then(() => window.dispatchEvent(new Event('commands'))))}>Save them</Btn></div>}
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
  const refused = got && !got.entries?.length;
  const source = plan.sources?.find((x) => x.command === command);
  if (got) return (
    <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
      <span className="g cut" style={{ flex: 1 }} title={command}>{refused ? 'It has none. What you have typed here is under This session.' : 'Device history'}</span>
      <Btn onClick={() => (setError(''), onGot(null))}>Ask again</Btn>
    </div>
  );
  return (
    <form onSubmit={(e) => (e.preventDefault(), void ask())} style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
      {(plan.sources?.length ?? 0) > 1 && <div className="full"><Seg label="Which list" value={source?.command ?? ''} onChange={(v) => setCommand(v)} options={plan.sources!.map((x) => [x.command, x.name])} /></div>}
      <Text mono label="Command that shows the history" value={command} onChange={setCommand} placeholder="Command that shows the history" />
      <span className="g">{source ? `${source.note}. ` : !plan.sources?.length ? 'No command is known for this system. What you type here is remembered under This session. ' : ''}The command is typed into this session for you. The answer appears only here, not in the terminal or the log, and is gone when you close this pane.</span>
      {plan.why ? <span className="warn">{plan.why[0].toUpperCase() + plan.why.slice(1)}.</span> : plan.unsure ? <span className="warn">Check that the terminal is at a command prompt before asking.</span> : null}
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
