import { Fragment, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { TabInfo } from './api';
import { copy } from './bridge';
import { askCriticality, gets, share, startShell } from './commands';
import { Files, filesOnly } from './Files';
import * as L from './layout';
import { attempt, closeTab, focusTab, focused, get, set, setSpace, spaceOf, useApp, type Workspace } from './state';
import { Term, termOf } from './term';
import { api } from './api';
import { Btn, Criticality, Ic, IconBtn, Led, Off, Production } from './ui';

export const stateLed = (t?: TabInfo) => (t?.state === 'open' ? <Led c="up" /> : t?.state === 'connecting' ? <Led c="alert" /> : t?.error ? <Led c="bad" /> : <Off />);

export function Tiles() {
  const w = useApp(spaceOf);
  if (!w.root) return <Empty />;
  const one = w.full && w.focus ? L.leafOf(w.root, w.focus) : null;
  return <div style={{ flex: 1, minHeight: 0, display: 'flex' }}>{one ? <Tile l={one} w={w} /> : <View n={w.root} w={w} path={[]} />}</div>;
}

function Empty() {
  const shells = useApp((s) => s.cfg.shells) ?? [];
  const sessions = useApp((s) => s.cfg.sessions?.length);
  return (
    <div className="tile" style={{ flex: 1, display: 'grid', placeItems: 'center' }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12, alignItems: 'center' }}>
        <strong style={{ fontWeight: 600, fontSize: 16 }}>Nothing open here</strong>
        <span className="g">Type an address in the session list, or open a saved session.</span>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', justifyContent: 'center' }}>
          {shells.slice(0, 4).map((x) => <Btn key={x.name} icon="script" onClick={() => void startShell(x.name)}>{x.name}</Btn>)}
          {!sessions && <Btn icon="folder" onClick={() => set({ dialog: { kind: 'import' } })}>Import sessions</Btn>}
        </div>
      </div>
    </div>
  );
}
function View({ n, w, path }: { n: L.Node; w: Workspace; path: number[] }) {
  const box = useRef<HTMLDivElement>(null);
  if (n.kind === 'leaf') return <Tile l={n} w={w} />;
  const row = n.dir === 'row';
  const start = (i: number) => (e: React.PointerEvent) => {
    e.preventDefault();
    const size = row ? box.current!.clientWidth : box.current!.clientHeight;
    let last = row ? e.clientX : e.clientY;
    const el = e.currentTarget as HTMLElement;
    el.setPointerCapture(e.pointerId);
    el.onpointermove = (m) => {
      const now = row ? m.clientX : m.clientY;
      const d = (now - last) / size;
      last = now;
      setSpace((x) => ({ ...x, root: L.resize(x.root!, path, i, d) }));
    };
    el.onpointerup = () => (el.onpointermove = null);
  };
  return (
    <div ref={box} style={{ flex: 1, minWidth: 0, minHeight: 0, display: 'flex', flexDirection: row ? 'row' : 'column' }}>
      {n.children.map((c, i) => (
        <Fragment key={L.leaves(c)[0]?.id ?? i}>
          {i > 0 && <div role="separator" aria-orientation={row ? 'vertical' : 'horizontal'} onPointerDown={start(i - 1)} style={{ flex: '0 0 max(var(--gap),5px)', cursor: row ? 'col-resize' : 'row-resize', touchAction: 'none' }} />}
          <div style={{ flex: `${n.sizes[i]} 1 0`, minWidth: 0, minHeight: 0, display: 'flex' }}>
            <View n={c} w={w} path={[...path, i]} />
          </div>
        </Fragment>
      ))}
    </div>
  );
}

const sides: Record<string, React.CSSProperties> = { left: { inset: '8px 50% 8px 8px' }, right: { inset: '8px 8px 8px 50%' }, up: { inset: '8px 8px 50% 8px' }, down: { inset: '50% 8px 8px 8px' }, center: { inset: 8 } };
const sideText: Record<string, string> = { left: 'Split left', right: 'Split right', up: 'Split above', down: 'Split below', center: 'Stack here' };

function Tile({ l, w }: { l: L.Leaf; w: Workspace }) {
  const tabs = useApp((s) => s.tabs);
  const alert = useApp((s) => s.alert);
  const drag = useApp((s) => s.drag);
  const find = useApp((s) => s.find);
  const cast = useApp((s) => s.broadcast);
  const [over, setOver] = useState<L.Side | null>(null);
  const t = tabs[l.active];
  const on = l.tabs.includes(w.focus ?? '');
  const several = l.tabs.length > 1;
  const where = (e: React.DragEvent): L.Side => {
    const r = e.currentTarget.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width;
    const y = (e.clientY - r.top) / r.height;
    if (x > 0.28 && x < 0.72 && y > 0.28 && y < 0.72) return 'center';
    const d: [L.Side, number][] = [['left', x], ['right', 1 - x], ['up', y], ['down', 1 - y]];
    return d.sort((a, b) => a[1] - b[1])[0][0];
  };
  const handle = (id: string) => ({
    draggable: true,
    onDragStart: (e: React.DragEvent) => (e.dataTransfer.setData('text/plain', tabs[id]?.session.name ?? ''), (e.dataTransfer.effectAllowed = 'move'), setTimeout(() => set({ drag: id }))),
    onDragEnd: () => set({ drag: null }),
  });
  return (
    <section className={'tile' + (on ? ' on' : '')} aria-label={t?.session.name} style={{ flex: 1 }} onMouseDownCapture={() => l.active !== get().spaces.find((x) => x.id === w.id)?.focus && focusTab(l.active)}>
      <div className="hd" style={several ? { padding: '0 6px 0 0', gap: 0 } : { paddingRight: 6 }}>
        {several ? (
          <div role="tablist" style={{ display: 'flex', overflow: 'hidden', minWidth: 0 }}>
            {l.tabs.map((id) => (
              <button key={id} role="tab" aria-selected={id === l.active} {...handle(id)} onClick={() => focusTab(id)} onAuxClick={(e) => e.button === 1 && closeTab(id)} style={{ display: 'flex', alignItems: 'center', gap: 8, height: 32, padding: '0 13px', fontWeight: id === l.active ? 600 : 500, opacity: id === l.active ? 1 : 0.72, background: id === l.active ? 'rgba(0,0,0,.16)' : 'none', whiteSpace: 'nowrap' }}>
                {alert[id] ? <Led c="alert" /> : stateLed(tabs[id])}
                {tabs[id]?.session.name}
              </button>
            ))}
          </div>
        ) : (
          <span {...handle(l.active)} style={{ display: 'flex', alignItems: 'center', gap: 9, cursor: 'grab', overflow: 'hidden', flex: '0 1 auto', minWidth: 0 }}>
            {alert[l.active] ? <Led c="alert" /> : stateLed(t)}
            <strong style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis' }}>{t?.session.name || t?.session.host}</strong>
          </span>
        )}
        {t?.session.production && <Production />}
        {!!t?.session.criticality && <Criticality full n={t.session.criticality} onClick={() => askCriticality([t.session], t.session.name)} />}
        {!several && <span className="g hide" style={{ flex: '0 1000 auto', overflow: 'hidden', textOverflow: 'ellipsis' }}>{[t?.session.username, t?.session.host].filter(Boolean).join('@')}</span>}
        <span style={{ flex: 1 }} />
        {t && cast.length > 0 && gets(t) && (
          <button aria-pressed={cast.includes(t.id)} onClick={() => share(t)} title="Keys typed into one of these tiles go to all of them" style={{ fontSize: 12, fontWeight: 600, padding: '1px 8px', borderRadius: 'min(var(--r),4px)', flex: 'none', ...(cast.includes(t.id) ? { background: 'var(--bcast)', color: '#111' } : { border: '1px solid currentColor', opacity: 0.8 }) }}>{cast.includes(t.id) ? 'Shares keys' : 'Left out'}</button>
        )}
        {t && t.info.protocol && t.state === 'open' && <Security t={t} />}
        <IconBtn icon={w.full ? 'split' : 'fill'} size={22} label={w.full ? 'Show all tiles' : 'Fill the workspace'} onClick={() => (focusTab(l.active), setSpace((x) => ({ ...x, full: !x.full })))} />
        <IconBtn icon="x" size={22} label={`Close ${t?.session.name}`} onClick={() => closeTab(l.active)} />
      </div>
      <div className="scr" style={{ flex: 1, minHeight: 0, position: 'relative', padding: '7px 4px 5px 9px', display: 'flex' }}>
        {t && <TerminalBox key={l.active} tab={l.active} focus={l.active === w.focus} />}
        {t && find === t.id && <Find key={t.id} tab={t.id} />}
        {t && filesOnly(t) && t.state === 'open' && <div style={{ position: 'absolute', inset: 0, zIndex: 1, display: 'flex', background: 'var(--side)', backgroundColor: 'var(--bg)' }}><Files key={t.id} tab={t} /></div>}
        {t && t.state !== 'open' && t.state !== 'new' && <Status t={t} />}
        {drag && !(l.tabs.length === 1 && l.tabs[0] === drag) && (
          <div
            onDragOver={(e) => (e.preventDefault(), setOver(where(e)))} onDragLeave={() => setOver(null)}
            onDrop={(e) => {
              e.preventDefault();
              const side = where(e);
              setOver(null);
              set({ drag: null });
              setSpace((x) => ({ ...x, root: L.move(x.root!, drag, l.id, side), focus: drag }));
            }}
            style={{ position: 'absolute', inset: 0, zIndex: 3 }}
          >
            {over && (
              <div style={{ position: 'absolute', ...sides[over], border: '2px dashed var(--acc)', borderRadius: 'min(var(--r),8px)', background: 'color-mix(in srgb,var(--acc) 20%,transparent)', display: 'grid', placeItems: 'center', pointerEvents: 'none' }}>
                <span style={{ background: 'var(--fill)', color: 'var(--on)', padding: '5px 12px', borderRadius: 'min(var(--r),6px)', fontWeight: 600 }}>{sideText[over]}</span>
              </div>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

/** Searches the output, the newest match first. */
function Find({ tab }: { tab: string }) {
  const [q, setQ] = useState('');
  const [regex, setRegex] = useState(false);
  const [exact, setExact] = useState(false);
  const [hits, setHits] = useState<{ resultIndex: number; resultCount: number } | null>(null);
  const css = (n: string) => getComputedStyle(document.querySelector('.app')!).getPropertyValue(n).trim();
  let bad = false;
  try {
    if (regex) new RegExp(q);
  } catch {
    bad = true;
  }
  const go = (back: boolean, incremental = false) => {
    const s = termOf(tab)?.search;
    if (!s || !q || bad) return s?.clearDecorations(), setHits(null);
    const o = { regex, caseSensitive: exact, incremental, decorations: { matchBackground: css('--find'), activeMatchBackground: css('--acc'), matchOverviewRuler: css('--alert'), activeMatchColorOverviewRuler: css('--acc') } };
    if (back) s.findPrevious(q, o);
    else s.findNext(q, o);
  };
  useEffect(() => {
    const d = termOf(tab)?.search.onDidChangeResults(setHits);
    return () => (d?.dispose(), termOf(tab)?.search.clearDecorations());
  }, [tab]);
  useEffect(() => {
    termOf(tab)?.search.clearDecorations(); // it does not notice changed options by itself
    go(true, true);
  }, [q, regex, exact]);
  const close = () => (set({ find: null }), termOf(tab)?.term.focus());
  const flag = (on: boolean, text: string, label: string, f: () => void) => <button type="button" className={'btn m' + (on ? ' pri' : '')} aria-pressed={on} aria-label={label} title={label} onClick={f} style={{ height: 26, padding: '0 7px', fontSize: 12 }}>{text}</button>;
  return (
    <div role="search" className="tile pop" onKeyDown={(e) => (e.stopPropagation(), e.key === 'Escape' && close())} style={{ position: 'absolute', right: 14, top: 8, zIndex: 2, flexDirection: 'row', alignItems: 'center', gap: 6, padding: 6 }}>
      <input autoFocus className="f" aria-label="Find in the output" aria-invalid={bad} value={q} spellCheck={false} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), go(!e.shiftKey))} style={{ width: 210, height: 26 }} />
      {flag(exact, 'Aa', 'Match upper and lower case', () => setExact(!exact))}
      {flag(regex, '.*', 'Regular expression', () => setRegex(!regex))}
      <span className={bad ? 'warn' : 'g'} role="status" style={{ minWidth: 58, textAlign: 'center' }}>{bad ? 'Not valid' : !q ? '' : hits?.resultCount ? (hits.resultIndex < 0 ? `${hits.resultCount}+` : `${hits.resultIndex + 1} of ${hits.resultCount}`) : 'No match'}</span>
      <IconBtn icon="up" size={24} label="Earlier match" onClick={() => go(true)} />
      <IconBtn icon="down" size={24} label="Later match" onClick={() => go(false)} />
      <IconBtn icon="x" size={24} label="Close the search" onClick={close} />
    </div>
  );
}

function Security({ t }: { t: TabInfo }) {
  const i = t.info;
  const text = !i.encrypted ? (i.protocol === 'local' || i.protocol === 'serial' ? '' : 'not encrypted') : i.weak?.length ? `${i.cipherOut}, weak` : i.postQuantum ? 'post-quantum' : (i.cipherOut ?? '');
  if (!text) return null;
  const more = [i.serverVersion, i.kex && `Key exchange ${i.kex}`, i.hostKeyAlgo && `Host key ${i.hostKeyAlgo} ${i.hostKeySha256}`, i.cipherOut && `Cipher ${i.cipherOut}`, i.macOut && `MAC ${i.macOut}`, i.weak?.length && `Weak: ${i.weak.join(', ')}`].filter(Boolean).join('\n');
  return (
    <button className="hide" title={more} onClick={() => void copy(more)} style={{ display: 'flex', gap: 6, alignItems: 'center', fontSize: 12.5, flex: 'none' }}>
      <Ic n={i.encrypted ? 'lock' : 'unlock'} s={12} />
      {text}
    </button>
  );
}

function Status({ t }: { t: TabInfo }) {
  const busy = t.state === 'connecting';
  return (
    <div className="tile pop" role="status" style={{ position: 'absolute', right: 12, bottom: 12, zIndex: 2, maxWidth: 'min(460px,90%)', padding: '10px 12px', gap: 9 }}>
      <span className={t.error ? 'bad' : ''} style={{ overflowWrap: 'anywhere' }}>{t.error || t.status || (busy ? 'Connecting…' : 'Not connected')}</span>
      <div style={{ display: 'flex', gap: 7, justifyContent: 'flex-end' }}>
        {busy ? <Btn onClick={() => void api.Disconnect(t.id)}>Stop</Btn> : <>
          <Btn onClick={() => set({ dialog: { kind: 'session', session: t.session } })}>Settings</Btn>
          <Btn pri icon="again" onClick={() => termOf(t.id)?.start()}>Connect</Btn>
        </>}
      </div>
    </div>
  );
}

function TerminalBox({ tab, focus }: { tab: string; focus: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const t = termOf(tab) ?? new Term(tab);
    t.attach(box.current!);
    const o = new ResizeObserver(() => requestAnimationFrame(() => t.fit()));
    o.observe(box.current!);
    return () => (o.disconnect(), t.detach());
  }, [tab]);
  useEffect(() => {
    if (focus && !document.querySelector('[role=dialog]')) termOf(tab)?.term.focus();
  }, [tab, focus]);
  return (
    <div
      ref={box} style={{ flex: 1, minWidth: 0, position: 'relative' }}
      onContextMenu={(e) => {
        const t = termOf(tab);
        if (!t || get().cfg.settings.rightClick !== 'paste') return;
        e.preventDefault();
        if (t.term.hasSelection()) (t.copy(), t.term.clearSelection());
        else void t.paste();
      }}
      onAuxClick={(e) => e.button === 1 && void termOf(tab)?.paste()}
      onPasteCapture={(e) => (e.preventDefault(), e.stopPropagation(), void termOf(tab)?.paste(e.clipboardData.getData('text/plain')))}
    />
  );
}
export { attempt, focused };
