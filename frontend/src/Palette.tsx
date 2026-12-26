import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { api, type ScriptFile } from './api';
import { barFor, buttonTip, press } from './Buttons';
import { commands, gets, keysOf, startShell, usable } from './commands';
import { attempt, focused, openSession, parseAddress, set, showSpace, useApp } from './state';
import { termOf } from './term';
import { Ic, type Icon } from './ui';

interface Row { key: string; icon: Icon; name: string; note: string; keys?: string; run: () => unknown }

/** Letters of the query in order; earlier and closer together is better. */
function score(text: string, q: string): number {
  const t = text.toLowerCase();
  let total = 0;
  for (const w of q.toLowerCase().split(/\s+/).filter(Boolean)) {
    const i = t.indexOf(w);
    if (i >= 0) {
      total += 100 - Math.min(i, 40) + (i === 0 || /\W/.test(t[i - 1]) ? 50 : 0);
      continue;
    }
    let at = -1;
    for (const c of w) {
      at = t.indexOf(c, at + 1);
      if (at < 0) return -1;
    }
    total += 5;
  }
  return total;
}

export function Palette() {
  const s = useApp((x) => x);
  const [q, setQ] = useState('');
  const [at, setAt] = useState(0);
  const [scripts, setScripts] = useState<ScriptFile[]>([]);
  const list = useRef<HTMLDivElement>(null);
  const t = focused(s);
  useEffect(() => void api.Scripts().then((l) => setScripts(l.files ?? [])).catch(() => {}), []);
  const all = useMemo<Row[]>(() => [
    ...(s.cfg.sessions ?? []).map((x): Row => ({ key: x.id, icon: 'folder', name: x.name || x.host || '', note: [x.folder, [x.username, x.host].filter(Boolean).join('@')].filter(Boolean).join('  '), run: () => openSession(x.id) })),
    ...commands.filter((c) => c.id !== 'palette' && usable(c, s)).map((c): Row => ({ key: c.id, icon: 'chevr', name: c.name, note: c.group, keys: keysOf(c, s), run: () => c.run(t!, s) })),
    ...(t ? (barFor(s, t)?.buttons ?? []).map((b): Row => ({ key: 'b' + b.id, icon: b.action === 'insert' ? 'edit' : 'script', name: b.label, note: buttonTip(b) || 'Button', keys: b.hotkey, run: () => press(b) })) : []),
    ...(t ? (s.cfg.snippets ?? []).map((x): Row => ({ key: 's' + x.id, icon: 'note', name: x.name, note: 'Snippet', run: () => press({ id: '', label: x.name, action: 'send', value: x.body }) })) : []),
    ...(t ? scripts.map((x): Row => ({ key: x.path, icon: 'script', name: x.name, note: x.about || `Script, ${x.language}`, run: () => attempt(api.RunScriptAt(t.id, t.generation, x.path, [])) })) : []),
    ...(s.cfg.shells ?? []).map((x): Row => ({ key: 'l' + x.name, icon: 'script', name: x.name, note: 'Local shell', run: () => startShell(x.name) })),
    ...(t && gets(t) ? (s.cfg.bars ?? []).map((b): Row => ({
      key: 'bar-' + b.id, icon: 'menu', name: `Show ${b.name} buttons`, note: ['Button bar', b.group].filter(Boolean).join(' · '),
      run: () => set((s) => ({ barOf: { ...s.barOf, [t.id]: b.id }, panels: { ...s.panels, bar: true } })),
    })) : []),
    ...s.spaces.map((x): Row => ({ key: x.id, icon: 'split', name: x.name, note: 'Workspace', run: () => showSpace(x.id) })),
  ], [s, scripts]);
  const a = parseAddress(q);
  const hits = q.trim()
    ? all.map((r) => [r, Math.max(score(r.name, q) * 2, score(`${r.name} ${r.note}`, q))] as const).filter((x) => x[1] >= 0).sort((x, y) => y[1] - x[1]).map((x) => x[0]).slice(0, 60)
    : all.slice(0, 60);
  const rows: Row[] = a && /[.@:]/.test(q) ? [{ key: 'address', icon: 'plus', name: `Connect to ${q}`, note: '', run: () => openSession(a) }, ...hits] : hits;
  const i = Math.min(at, Math.max(0, rows.length - 1));
  useEffect(() => void list.current?.children[i]?.scrollIntoView({ block: 'nearest' }), [i]);
  const close = () => set({ dialog: null });
  const run = (r?: Row) => {
    if (!r) return;
    close();
    if (t) termOf(t.id)?.term.focus();
    void r.run();
  };
  const Mark = ({ children }: { children: ReactNode }) => <span className="g m" style={{ fontSize: 11.5, whiteSpace: 'nowrap' }}>{children}</span>;
  return (
    <div onMouseDown={(e) => e.target === e.currentTarget && close()} style={{ position: 'fixed', inset: 0, zIndex: 40, background: 'rgba(0,0,0,.3)', display: 'flex', justifyContent: 'center', alignItems: 'flex-start', padding: '9vh 20px' }}>
      <div role="dialog" aria-label="Command palette" className="tile pop" style={{ width: 660, maxWidth: '100%', maxHeight: '70vh', position: 'relative', boxShadow: '0 24px 70px rgba(0,0,0,.6),var(--edge)' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, padding: '0 14px', borderBottom: '1px solid var(--line)' }}>
          <Ic n="search" />
          <input
            autoFocus aria-label="Connect, run or find" role="combobox" aria-expanded aria-controls="palette-list" aria-activedescendant={rows[i] && `palette-${i}`} placeholder="Connect, run or find" value={q} spellCheck={false} onChange={(e) => (setQ(e.target.value), setAt(0))}
            onKeyDown={(e) => {
              e.stopPropagation();
              if (e.key === 'Escape') close();
              else if (e.key === 'Enter') run(rows[i]);
              else if (e.key === 'ArrowDown') setAt((i + 1) % rows.length);
              else if (e.key === 'ArrowUp') setAt((i - 1 + rows.length) % rows.length);
              else return;
              e.preventDefault();
            }}
            style={{ flex: 1, height: 46, fontSize: 16, outline: 'none' }}
          />
        </div>
        <div ref={list} id="palette-list" role="listbox" aria-label="Results" style={{ overflow: 'auto', padding: 6 }}>
          {rows.map((r, k) => (
            <div key={r.key} id={`palette-${k}`} role="option" aria-selected={k === i} onMouseMove={() => k !== i && setAt(k)} onClick={() => run(r)} style={{ display: 'flex', alignItems: 'center', gap: 10, height: 32, padding: '0 9px', borderRadius: 'min(var(--r),6px)', cursor: 'pointer', background: k === i ? 'var(--sel)' : undefined, whiteSpace: 'nowrap' }}>
              <span className="g" style={{ display: 'flex' }}><Ic n={r.icon} s={13} /></span>
              <span>{r.name}</span>
              <span className="g" style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>{r.note}</span>
              {r.keys && <Mark>{r.keys}</Mark>}
            </div>
          ))}
          {!rows.length && <p className="g" style={{ padding: '2px 10px' }}>Nothing found.</p>}
        </div>
      </div>
    </div>
  );
}
