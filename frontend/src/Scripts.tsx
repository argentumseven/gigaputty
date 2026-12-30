// The script folder: a list, a plain editor, what scripts print, and what they can call.
import { useEffect, useRef, useState } from 'react';
import { api, type ScriptList } from './api';
import { Libraries } from './Libraries';
import { attempt, focused, set, toast, useApp } from './state';
import { Btn, Text, useFocus } from './ui';

const starts = {
  js: "// What this script does\nconst out = term.run('show version');\nprint(out);\n",
  py: '# What this script does\nout = term.run("show version")\nprint(out)\n',
};
/** Name in JavaScript with its arguments, and what it does. Python uses the same names with underscores. */
const calls: [group: string, list: [string, string][]][] = [
  ['Terminal', [
    ['term.run(command)', 'Waits for a command prompt, runs the command and returns its output'], ['term.sendLine(text)', 'Types text and Enter'], ['term.send(text)', 'Types text'], ['term.waitFor(pattern, seconds)', 'Waits for output. Gives text, groups and before, or nothing when time runs out'],
    ['term.waitIdle(quiet, seconds)', 'Waits until no more output comes'], ['term.tail(lines)', 'The last lines on screen'], ['term.line()', 'The line with the prompt'], ['term.macro(text)', 'Runs text as a button would'], ['term.sendBreak()', 'Sends a break'],
  ]],
  ['Sessions', [['session.info()', 'Name, host, tags and state of this session'], ['session.list()', 'All saved sessions'], ['session.open(name)', 'Goes on in another session'], ['session.close()', 'Disconnects']]],
  ['Questions', [['ui.ask(label, value)', 'Asks for text'], ['ui.password(label)', 'Asks without showing it'], ['ui.choose(label, choices)', 'Offers a list'], ['ui.confirm(text)', 'Yes or no'], ['ui.notify(text)', 'Shows a message'], ['ui.openFile(title)', 'Asks for a file'], ['ui.saveFile(title, name)', 'Asks where to save']]],
  ['Files', [['fs.read(path)', 'Text of a file'], ['fs.write(path, text)', 'Writes a file'], ['fs.append(path, text)', 'Adds to a file'], ['fs.list(path)', 'Names in a folder'], ['fs.exists(path)', 'Whether it is there']]],
  ['Other', [['print(text)', 'Shows text under Output'], ['sleep(seconds)', 'Waits'], ['args', 'What was passed to the script']]],
];
const snake = (s: string) => s.replace(/^[^(]*/, (n) => n.replace(/[A-Z]/g, (c) => `_${c.toLowerCase()}`));

export function Scripts({ first }: { first?: string }) {
  const s = useApp((x) => x);
  const t = focused(s);
  const [list, setList] = useState<ScriptList | null>(null);
  const [path, setPath] = useState('');
  const [name, setName] = useState('');
  const [text, setText] = useState('');
  const [args, setArgs] = useState('');
  const [dirty, setDirty] = useState(false);
  const [libs, setLibs] = useState(false);
  const area = useRef<HTMLTextAreaElement>(null);
  const root = useFocus();
  const lang = /\.py$/i.test(name) ? 'py' : 'js';
  const files = list?.files ?? [];

  const guard = (run: () => void) => (dirty ? set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: `${name} has changes that are not saved.`, ok: 'Discard', danger: true, run } }) : run());
  const close = () => guard(() => set({ dialog: null }));
  const open = async (p: string, l = list) => {
    const body = await attempt(api.ReadScript(p));
    if (body === undefined) return;
    (setPath(p), setName(l?.files?.find((f) => f.path === p)?.name ?? p.split(/[\\/]/).pop()!), setText(body.replace(/\r\n/g, '\n')), setDirty(false));
  };
  const fresh = (kind: 'js' | 'py') => guard(() => {
    let n = 1;
    while (files.some((f) => f.name === `script-${n}.${kind}`)) n++;
    (setPath(''), setName(`script-${n}.${kind}`), setText(starts[kind]), setDirty(true));
  });
  const read = async () => {
    const l = await attempt(api.Scripts());
    if (l) setList(l);
    return l;
  };
  useEffect(() => {
    void read().then((l) => {
      const p = first ?? l?.files?.[0]?.path;
      if (p) void open(p, l);
    });
  }, []);
  const save = async () => {
    const known = files.find((f) => f.path === path);
    const to = known && known.name === name ? path : name.trim();
    if (!to) return toast('Give the script a name', true), undefined;
    if (to !== path && files.some((f) => f.name === to)) return toast(`${to} exists already`, true), undefined;
    const p = await attempt(api.SaveScript(to, text));
    if (!p) return;
    const l = await read();
    (setPath(p), setName(l?.files?.find((f) => f.path === p)?.name ?? name), setDirty(false));
    return p;
  };
  const run = async () => {
    const p = dirty || !path ? await save() : path;
    if (p && t) void attempt(api.RunScriptAt(t.id, t.generation, p, args.match(/"[^"]*"|\S+/g)?.map((a) => a.replace(/^"|"$/g, '')) ?? []));
  };
  const insert = (what: string) => {
    const a = area.current;
    if (!a) return;
    a.focus();
    if (!document.execCommand('insertText', false, what)) (a.setRangeText(what, a.selectionStart, a.selectionEnd, 'end'), setText(a.value), setDirty(true));
  };
  const running = s.jobs.filter((j) => j.kind === 'script');

  return (
    <div ref={root} tabIndex={-1} role="dialog" aria-label="Scripts" className="overlay" onKeyDown={(e) => {
      if (e.key === 'Escape' && !s.popup && !s.asks.length) (e.stopPropagation(), close());
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') (e.preventDefault(), void save());
    }}>
      <header className="bar top">
        <h1>Scripts</h1>
        <span className="g hide" style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{list?.dir}</span>
        {running.map((j) => <Btn key={j.id} onClick={() => void attempt(api.StopJob(j.id))}>Stop {j.name}</Btn>)}
        <Btn onClick={close}>Close</Btn>
        <Btn disabled={!dirty} onClick={() => void save()}>Save</Btn>
        <Btn pri why={!t ? 'Open a session first, a script runs on one.' : t.state !== 'open' ? `${t.session.name || t.session.host} is not connected.` : !name && 'Choose a script first.'} onClick={() => void run()}>{t ? `Run on ${t.session.name || t.session.host}` : 'No session to run on'}</Btn>
      </header>
      <div style={{ flex: 1, minHeight: 0, display: 'flex', gap: 'var(--gap)' }}>
        <nav className="tile" aria-label="Scripts" style={{ width: 220, flex: 'none', padding: 8, overflow: 'auto' }}>
          {files.map((f) => <button type="button" key={f.path} className={'nav' + (f.path === path ? ' y' : '')} title={f.about} onClick={() => guard(() => void open(f.path))} style={{ height: 'auto', padding: '6px 9px', flexDirection: 'column', alignItems: 'flex-start', gap: 0 }}><span>{f.name}</span>{f.about && <span className="g" style={{ fontSize: 12.5, maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{f.about}</span>}</button>)}
          {list && !files.length && <p className="g" style={{ margin: '4px 9px 10px' }}>No scripts yet. They can be written in JavaScript, which is built in, or in Python, if it is installed.</p>}
          <div style={{ display: 'flex', gap: 8, padding: '10px 4px 4px' }}><Btn icon="plus" onClick={() => fresh('js')}>JavaScript</Btn><Btn icon="plus" onClick={() => fresh('py')}>Python</Btn></div>
          <div style={{ padding: '4px 4px' }}><Btn onClick={() => setLibs(true)}>Python and libraries…</Btn></div>
        </nav>
        <section style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
          <div className="tile" style={{ flex: 2 }}>
            {name ? <>
              <div style={{ display: 'flex', gap: 8, padding: 10, flex: 'none' }}>
                <Text label="File name" value={name} onChange={(v) => (setName(v), setDirty(true))} style={{ width: 230 }} />
                <Text label="Arguments" placeholder="Arguments, optional" value={args} onChange={setArgs} style={{ flex: 1 }} />
              </div>
              <textarea ref={area} aria-label="Script" className="scr m" spellCheck={false} value={text} onChange={(e) => (setText(e.target.value), setDirty(true))} onKeyDown={(e) => {
                if (e.key !== 'Tab' || e.shiftKey || e.ctrlKey) return;
                e.preventDefault();
                insert(lang === 'py' ? '    ' : '  ');
              }} style={{ flex: 1, minHeight: 0, resize: 'none', padding: '10px 13px', fontSize: 13, lineHeight: 1.5, background: 'var(--term)', color: 'var(--tink)', whiteSpace: 'pre', tabSize: 4 }} />
            </> : <div style={{ flex: 1, display: 'grid', placeItems: 'center' }} className="g">Choose a script, or make a new one.</div>}
          </div>
          <div className="tile" style={{ flex: 1 }}>
            <div className="hd"><strong style={{ fontWeight: 600, flex: 1 }}>Output</strong>{s.prints.length > 0 && <button type="button" onClick={() => set({ prints: [] })}>Clear</button>}</div>
            <div className="scr m" role="log" aria-label="Output" ref={(e) => void (e && (e.scrollTop = e.scrollHeight))} style={{ flex: 1, overflow: 'auto', padding: '8px 13px', fontSize: 12.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{s.prints.length ? s.prints.join('\n') : <span className="g">What scripts print appears here.</span>}</div>
          </div>
        </section>
        <aside className="tile hide" aria-label="What scripts can call" style={{ width: 300, flex: 'none', overflow: 'auto', padding: '10px 13px', display: 'block' }}>
          <strong style={{ fontWeight: 600 }}>What scripts can call</strong>
          <p className="g" style={{ margin: '2px 0 8px' }}>Click one to put it into the script.</p>
          {calls.filter(([g]) => g !== 'Files' || lang === 'js').map(([group, l]) => <div key={group} style={{ paddingBottom: 8 }}><span className="g">{group}</span>{l.map(([call, what]) => {
            const c = lang === 'py' ? snake(call) : call;
            return <button type="button" key={call} className="row" disabled={!name} onClick={() => insert(c)} style={{ display: 'block', width: '100%', padding: '3px 6px', borderRadius: 5 }}><span className="m" style={{ fontSize: 12.5 }}>{c}</span><br /><span className="g" style={{ fontSize: 12.5 }}>{what}</span></button>;
          })}</div>)}
        </aside>
      </div>
      {libs && <Libraries onClose={() => setLibs(false)} />}
    </div>
  );
}
