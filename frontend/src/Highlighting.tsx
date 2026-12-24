import { useEffect, useReducer } from 'react';
import { api, type HighlightOptions, type RuleSet } from './api';
import { attempt, focused, get, set, useApp } from './state';
import { stackOf, termOf, type Active } from './term';
import { Btn, Ic, IconBtn, Range, Select, Switch } from './ui';

export const steps = ['Problems', 'States', 'Names', 'Detail', 'Everything'];

/** Changes the rule sets of a tab and of its saved session. */
function setHighlight(tab: string, h: HighlightOptions) {
  const t = get().tabs[tab];
  set((s) => ({ tabs: { ...s.tabs, [tab]: { ...t, session: { ...t.session, highlight: h } } } }));
  if (t.session.id) void attempt(api.EditSessions([t.session.id], { highlight: h }));
}

export function HighlightPane() {
  const s = useApp((x) => x);
  const t = focused(s);
  const [, redraw] = useReducer((n: number) => n + 1, 0);
  const term = t && termOf(t.id);
  useEffect(() => {
    let wait = 0;
    term?.watchCounts(() => {
      window.clearTimeout(wait);
      wait = window.setTimeout(redraw, 150);
    });
    return () => (window.clearTimeout(wait), term?.watchCounts(null));
  }, [term]);
  const sets = s.rules.sets ?? [];
  const stack = t ? stackOf(s, t) : [];
  const off = t && (t.session.highlight.mode || s.cfg.settings.highlight.mode) === 'off';
  const count = (id: string, level: number, seen = new Set<string>()): [number, number] => {
    const x = sets.find((y) => y.id === id);
    if (!x || seen.has(id)) return [0, 0];
    seen.add(id);
    const own = (x.rules ?? []).filter((r) => !r.disabled);
    return (x.include ?? []).reduce(([a, b], i) => { const [c, d] = count(i.id, level, seen); return [a + c, b + d]; }, [own.filter((r) => (r.level || 1) <= level).length, own.length]);
  };
  const put = (list: Active[]) => t && setHighlight(t.id, { mode: 'sets', sets: list.map(({ detected: _, ...x }) => x as RuleSet) });
  const free = sets.filter((x) => !stack.some((y) => y.id === x.id)).sort((a, b) => a.name.localeCompare(b.name));
  const names = s.rules.palette ?? [];
  return (
    <aside className="tile" aria-label="Highlighting" style={{ width: s.panels.paneWidth, flex: 'none' }}>
      <div className="hd" style={{ height: 40, paddingRight: 6 }}>
        <strong style={{ fontWeight: 600, fontSize: 15 }}>Highlighting</strong>
        <span className="g" style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>{t?.session.name}</span>
        <IconBtn icon="right" label="Hide this pane" onClick={() => set({ panels: { ...s.panels, pane: null } })} />
      </div>
      {!t ? <p className="g" style={{ padding: '0 13px' }}>Open a session to choose its rule sets.</p> : (
        <div style={{ overflow: 'auto', flex: 1 }}>
          <div style={{ padding: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ display: 'flex', gap: 8 }}>
              <Switch on={!off} onChange={(on) => setHighlight(t.id, { ...t.session.highlight, mode: on ? (t.session.highlight.sets?.length ? 'sets' : 'auto') : 'off' })}>{off ? 'Off for this session' : stack.length > 1 ? 'The top set wins where two overlap' : 'On'}</Switch>
            </div>
            {stack.map((r, i) => {
              const x = sets.find((y) => y.id === r.id);
              const level = r.level || 3;
              const [n, all] = count(r.id, level);
              const edit = (p: Partial<RuleSet>) => (r.detected && p.level && i === 0 ? setHighlight(t.id, { ...t.session.highlight, level: p.level }) : put(stack.map((y, k) => (k === i ? { ...y, ...p } : y))));
              return (
                <div key={r.id} style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r),8px)', background: 'var(--raise)', boxShadow: 'var(--sh)', padding: '9px 10px', display: 'flex', flexDirection: 'column', gap: 6, opacity: r.off ? 0.6 : 1 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                    <IconBtn icon="up" size={20} label={`Move ${x?.name ?? r.id} up`} onClick={() => { if (!i) return; const l = [...stack]; [l[i - 1], l[i]] = [l[i], l[i - 1]]; put(l); }} />
                    <strong style={{ fontWeight: 600, flex: 1, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{x?.name ?? r.id}</strong>
                    <Switch label={`Use ${x?.name}`} on={!r.off} onChange={(on) => put(stack.map((y, k) => (k === i ? { ...y, off: !on } : y)))} />
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between' }}><span>{steps[level - 1]}</span><span className="g">{n} of {all} rules</span></div>
                  <Range label={`Thoroughness of ${x?.name}`} value={level} onChange={(v) => edit({ level: v })} />
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                    <span className="g" style={{ flex: 1 }}>{r.detected ? 'Detected' : x?.include?.length && !x.builtin ? `Collection of ${x.include.length} files` : x?.builtin ? 'Built in' : 'Yours'}</span>
                    <button type="button" onClick={() => set({ dialog: { kind: 'rules', set: r.id } })} style={{ color: 'var(--acc)', fontWeight: 600 }}>Advanced</button>
                    <IconBtn icon="x" size={20} label={`Remove ${x?.name}`} onClick={() => put(stack.filter((_, k) => k !== i))} />
                  </div>
                </div>
              );
            })}
            {!off && !stack.length && <span className="g">No set in use yet. The right one is picked when the device is recognised, or add one here.</span>}
            {!off && (
              <div style={{ display: 'flex', gap: 6 }}>
                <Select label="Add a set" value="" options={[['', 'Add a set…'], ...free.map((x) => [x.id, x.name] as [string, string])]} onChange={(id) => id && put([...stack, { id, level: 3 }])} style={{ height: 29 }} />
                <Btn onClick={() => void attempt(api.PickFiles('Load .ini files', true)).then(async (paths) => {
                  if (!paths?.length) return;
                  const ids = await attempt(api.ImportRuleSets(paths, ''));
                  if (ids?.length) put([...ids.map((id) => ({ id, level: 3 })), ...stack]);
                })}>Load .ini</Btn>
              </div>
            )}
          </div>
          <div style={{ borderTop: '1px solid var(--line)', padding: 12, display: 'flex', flexDirection: 'column', gap: 7 }}>
            <strong style={{ fontWeight: 600 }}>On screen now</strong>
            {names.filter((c) => term?.counts.get(c.name)).map((c) => (
              <div key={c.name} style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
                <span style={{ width: 13, height: 13, borderRadius: 3, background: `var(--${c.name})` }} />
                <span style={{ flex: 1 }}>{c.label}</span>
                <span className="g">{term?.counts.get(c.name)}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </aside>
  );
}
export { Ic };
