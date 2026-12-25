import { useState } from 'react';
import { keysFor, newMenu } from './commands';
import * as L from './layout';
import { line, openMenu } from './menu';
import { addSpace, closeSpace, renameSpace, saveSettings, sendTo, set, setSpace, showSpace, spaceOf, termModeOf, useApp, type Workspace } from './state';
import { themes, themeStyle, type Mode } from './themes';
import { Btn, Ic, IconBtn, Led, Moon, Seg, Sun } from './ui';

const drawings: [L.Arrangement | 'full', string, string][] = [
  ['full', 'One tile, the others wait behind it', 'M1.5 1.5h14v11h-14z'], ['cols', 'Columns', 'M1.5 1.5h14v11h-14zM8.5 1.5v11'], ['left', 'One beside the others', 'M1.5 1.5h14v11h-14zM9.5 1.5v11M9.5 7h6'],
  ['main', 'One over the others', 'M1.5 1.5h14v11h-14zM1.5 8h14M8.5 8v4.5'], ['grid', 'Grid', 'M1.5 1.5h14v11h-14zM8.5 1.5v11M1.5 7h14'],
];

/** Lays out the tiles of a workspace. Nothing disappears: what does not fit into the picture gets a tile as well. */
function layout(w: Workspace, how: L.Arrangement | 'full') {
  if (how === 'full') return setSpace((x) => ({ ...x, full: !x.full && L.leaves(x.root).length > 1 }));
  const root = L.arrange(w.root, how, w.focus);
  setSpace((x) => ({ ...x, full: false, root, focus: x.focus && L.leafOf(root, x.focus) ? x.focus : L.leaves(root)[0].active }));
}

const takeFocus = (e: HTMLElement | null) => e?.focus();

export function TopBar({ mode }: { mode: Mode }) {
  const s = useApp((x) => x);
  const [pop, setPop] = useState(false);
  const [over, setOver] = useState('');
  const w = spaceOf(s);
  const look = (p: Partial<typeof s.look>) => set({ look: { ...s.look, ...p } });
  const now = w.full ? 'full' : L.arrangementOf(w.root);
  const spaceMenu = (at: React.MouseEvent, x: Workspace) => {
    at.preventDefault();
    const others = s.spaces.filter((y) => y !== x);
    openMenu(at, 'Workspace', [
      { name: 'Rename…', icon: 'edit', run: () => renameSpace(x.id) }, { name: 'New workspace', icon: 'plus', keys: keysFor('new-space', s), run: addSpace },
      line, { name: 'Close', icon: 'x', keys: x === w ? keysFor('close-space', s) : '', run: () => closeSpace(x.id) }, others.some((y) => !y.root) && { name: 'Close the empty ones', run: () => others.filter((y) => !y.root).forEach((y) => closeSpace(y.id)) },
    ]);
  };
  return (<>
    <header className="bar" style={{ display: 'flex', alignItems: 'center', gap: 8, height: 47, flex: 'none', padding: '0 9px', borderRadius: 'var(--r)', position: 'relative', zIndex: 30 }}>
      <Btn pri icon="plus" label="Open a session, a shell or a workspace" style={{ height: 31, flex: 'none' }} onClick={(e) => openMenu(e.currentTarget, 'New', newMenu('window'))}>New<Ic n="chev" s={11} /></Btn>
      <span className="upright" />
      <div className="strip" role="group" aria-label="Workspaces" style={{ gap: 4 }}>
        {s.spaces.map((x, i) => {
          const on = x === w;
          const alert = !on && L.tabsOf(x.root).some((t) => s.alert[t]);
          return (
            <span
              key={x.id} className={'space' + (on ? ' y' : '') + (over === x.id ? ' over' : '')} onAuxClick={(e) => e.button === 1 && closeSpace(x.id)} onContextMenu={(e) => spaceMenu(e, x)} onDoubleClick={() => renameSpace(x.id)}
              onDragOver={(e) => s.drag && (e.preventDefault(), setOver(x.id))} onDragLeave={() => setOver('')} onDrop={() => (setOver(''), s.drag && sendTo(s.drag, x.id))}
            >
              <button type="button" aria-pressed={on} title={i < 9 ? keysFor(`space-${i + 1}`, s) : undefined} onClick={() => showSpace(x.id)}>{alert && <Led c="alert" s={7} />}<span>{x.name}</span></button>
              {(s.spaces.length > 1 || x.root) && <IconBtn icon="x" size={18} label={`Close ${x.name}`} onClick={() => closeSpace(x.id)} />}
            </span>
          );
        })}
      </div>
      <IconBtn icon="plus" size={26} label="New workspace" keys={keysFor('new-space', s)} onClick={addSpace} />
      <span style={{ flex: 1 }} />
      <div className="seg hide" role="group" aria-label="Tiling layout" style={{ flex: 'none' }}>
        {drawings.map(([k, n, p]) => (
          <button type="button" key={k} aria-label={n} title={n} aria-pressed={now === k} className={now === k ? 'y' : ''} style={{ padding: '0 7px' }} onClick={() => layout(w, k)}>
            <svg aria-hidden="true" width="17" height="14" viewBox="0 0 17 14" fill="none" stroke="currentColor" strokeWidth="1.5"><path d={p} /></svg>
          </button>
        ))}
      </div>
      <button type="button" className="btn" aria-expanded={pop} aria-label="Window theme" title="Window theme" onClick={() => setPop(!pop)} style={{ height: 31, flex: 'none' }}>
        <span aria-hidden="true" style={{ display: 'flex' }}>{['bg', 'acc', 'ink'].map((v, i) => <span key={v} style={{ width: 13, height: 13, borderRadius: '50%', background: `var(--${v})`, border: '1px solid var(--line)', marginLeft: i ? -5 : 0 }} />)}</span>
        Theme<Ic n="chev" s={11} />
      </button>
      <span style={{ flex: 'none', display: 'flex' }}><Seg label="Appearance" value={mode} onChange={(appearance) => saveSettings({ appearance })} options={[['light', <><Sun />Light</>], ['dark', <><Moon />Dark</>]]} /></span>
    </header>
    {pop && (
      <div className="under" style={{ zIndex: 29 }} onPointerDown={(e) => e.target === e.currentTarget && setPop(false)} onKeyDown={(e) => e.key === 'Escape' && (e.stopPropagation(), setPop(false))}>
        <div ref={takeFocus} tabIndex={-1} className="popover pop" role="dialog" aria-label="Window theme" style={{ right: 18, top: 62 }}>
          <strong style={{ fontWeight: 600, fontSize: 16 }}>Window theme</strong>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4,minmax(0,1fr))', gap: 10 }}>
            {[...themes.map((t) => [t[0], t[1]]), ...s.look.custom.map((c) => [c.id, c.name])].map(([id, n]) => {
              const v = themeStyle(id, s.look.custom, mode, termModeOf(s), []);
              return (
                <button type="button" key={id} aria-pressed={id === s.look.theme} onClick={() => look({ theme: id })} style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                  <span className="app" aria-hidden="true" style={{ ...v, display: 'flex', flexDirection: 'column', gap: 3, height: 70, width: '100%', padding: 5, borderRadius: 6, outline: `2px solid ${id === s.look.theme ? style('--acc') : 'transparent'}`, outlineOffset: 2 } as React.CSSProperties}>
                    <span className="bar" style={{ height: 11, borderRadius: 'min(var(--r),4px)', display: 'flex', alignItems: 'center', padding: '0 3px' }}><span style={{ width: 16, height: 6, borderRadius: 'min(var(--r),2px)', background: 'var(--fill)' }} /></span>
                    <span style={{ flex: 1, display: 'flex', gap: 4 }}>{[1.5, 1].map((f, i) => <span key={f} className={'tile' + (i ? '' : ' on')} style={{ flex: f, borderRadius: 'min(var(--r),4px)' }}><span style={{ height: 9, background: i ? 'var(--th)' : 'var(--thf)' }} /><span style={{ flex: 1, background: 'var(--term)' }} /></span>)}</span>
                  </span>
                  <span>{n}</span>
                </button>
              );
            })}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, borderTop: '1px solid var(--line)', paddingTop: 12 }}>
            <span style={{ flex: 1 }}>Terminal colors</span>
            <Seg label="Terminal colors" value={s.look.term} onChange={(term) => look({ term })} options={[['follow', 'Follow'], ['dark', 'Always dark'], ['light', 'Always light']]} />
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}><Btn icon="edit" onClick={() => (setPop(false), set({ dialog: { kind: 'appearance' } }))}>Change every color</Btn><Btn pri onClick={() => setPop(false)}>Done</Btn></div>
        </div>
      </div>
    )}
  </>);
}
const style = (name: string) => getComputedStyle(document.querySelector('.app') ?? document.body).getPropertyValue(name);
