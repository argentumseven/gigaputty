// Web requests: any HTTP API behind a button.
import { useEffect, useRef, useState } from 'react';
import { api, type Request, type RequestView } from '../api';
import { barFor, request } from '../Buttons';
import { attempt, focused, get, saveAndOpen, set, toast, useApp } from '../state';
import { Btn, Field, IconBtn, Select, Switch, Text } from '../ui';
import { Head, Output } from './parts';

const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'];
const insert: [string, string][] = [['Session', '{{session}}'], ['Address', '{{host}}'], ['Selection', '{{selection}}'], ['Date', '{{date}}'], ['Ask…', '{{?Reason}}'], ['Choose…', '{{?Minutes|15|60|240}}']];
const blank: Request = { id: '', name: 'New request', method: 'POST', url: '', body: '{ "host": "{{session}}", "note": "{{?Reason}}" }', confirm: true };

/** Plain text with its tags in color. The text area lies on top of a painted copy. */
function Tags({ value, onChange, label, area }: { value: string; onChange: (v: string) => void; label: string; area: React.RefObject<HTMLTextAreaElement | null> }) {
  const back = useRef<HTMLPreElement>(null);
  const font = { margin: 0, padding: '10px 13px', fontSize: 12.5, lineHeight: 1.7, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', letterSpacing: 0 } as const;
  return (
    <div className="scr m" style={{ position: 'relative', height: 132, border: '1px solid var(--line)', borderRadius: 'min(var(--r),7px)', overflow: 'hidden' }}>
      <pre ref={back} aria-hidden="true" className="m" style={{ ...font, position: 'absolute', inset: 0, overflow: 'hidden', scrollbarGutter: 'stable' }}>{value.split(/(\{\{.*?\}\})/).map((p, i) => (i % 2 ? <span key={i} className="info">{p}</span> : p))}{'\n'}</pre>
      <textarea ref={area} aria-label={label} className="m" spellCheck={false} value={value} onChange={(e) => onChange(e.target.value)} onScroll={(e) => back.current && (back.current.scrollTop = e.currentTarget.scrollTop)} style={{ ...font, position: 'absolute', inset: 0, width: '100%', height: '100%', resize: 'none', color: 'transparent', caretColor: 'var(--tink)', overflowY: 'auto', scrollbarGutter: 'stable' }} />
    </div>
  );
}

export function Requests({ dirty }: { dirty: (v: boolean) => void }) {
  const s = useApp((x) => x);
  const list = s.automation?.requests ?? [];
  const [x, setX] = useState<Request>(() => (list[0] ? strip(list[0]) : blank));
  const [secret, setSecret] = useState<string | null>(null);
  const [changed, setChanged] = useState(!list.length);
  const area = useRef<HTMLTextAreaElement>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => () => dirty(false), []);
  const up = (p: Partial<Request>) => (setX((o) => ({ ...o, ...p })), setChanged(true), dirty(true));
  const show = (r: Request, fresh = false) => (setX(r), setSecret(null), setChanged(fresh), dirty(false));
  const leave = (run: () => void) => (changed && x.url ? set({ popup: { kind: 'confirm', title: 'Discard the changes?', text: `${x.name} has changes that are not saved.`, ok: 'Discard', danger: true, run } }) : run());
  const saved = list.find((r) => r.id === x.id);
  const save = async (): Promise<Request | undefined> => {
    if (!changed) return x;
    const r = await attempt(api.SaveRequest({ ...x, headers: x.headers?.filter((h) => h.name.trim()) }, x.auth ? secret : saved?.secret ? '' : null));
    if (r) show(r);
    return r;
  };
  const t = focused(s);
  const send = async () => {
    setBusy(true);
    const r = await save();
    if (r) await request(r.id, t?.id ?? '');
    setBusy(false);
  };
  const button = async () => {
    const r = await save();
    const bar = barFor(get(), focused(get()));
    if (r && bar) await saveAndOpen({ ...bar, buttons: [...(bar.buttons ?? []), { id: '', label: r.name, action: 'request', value: r.id }] }, -1);
  };
  const put = (src: string) => {
    const a = area.current;
    if (!a) return void navigator.clipboard?.writeText(src).then(() => toast('Copied'));
    a.focus();
    if (!document.execCommand('insertText', false, src)) up({ body: (x.body ?? '') + src });
  };
  const got = s.answers[x.id];
  const bad = !!got && (!!got.error || (got.answer?.status ?? 0) >= 400);
  const body = !['GET', 'HEAD'].includes(x.method);
  return (
    <>
      <section className="tile" style={{ flex: 'none', maxHeight: '72%' }}>
        <Head title="Web requests" sub="Put any HTTP API behind a button">
          {x.id && <Btn onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${x.name}?`, text: 'Buttons that use it stop working.', ok: 'Delete', danger: true, run: () => void attempt(api.DeleteRequest(x.id)).then(() => { const next = list.find((r) => r.id !== x.id); show(next ? strip(next) : blank, !next); }) } })}>Delete</Btn>}
          <Btn disabled={!x.url} onClick={() => void button()}>Add to a button bar</Btn>
          <Btn disabled={!changed || !x.url} onClick={() => void save()}>Save</Btn>
        </Head>
        <form onSubmit={(e) => (e.preventDefault(), x.url && void send())} style={{ padding: '13px 14px', display: 'flex', flexDirection: 'column', gap: 12, overflow: 'auto' }}>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            {list.map((r) => <Btn key={r.id} pri={r.id === x.id} onClick={() => r.id !== x.id && leave(() => show(strip(r)))}>{r.name}</Btn>)}
            {!x.id && <Btn pri>{x.name}</Btn>}
            {x.id && <Btn icon="plus" onClick={() => leave(() => show(blank, true))}>Request</Btn>}
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <Text label="Name" value={x.name} onChange={(name) => up({ name })} style={{ width: 170 }} />
            <Select label="Method" value={x.method} options={methods.map((m) => [m, m])} onChange={(method) => up({ method })} style={{ width: 96 }} />
            <Text label="Address" mono value={x.url} placeholder="https://monitor.example.net/api/maintenance" onChange={(url) => up({ url })} style={{ flex: 1 }} />
            <Btn pri type="submit" disabled={busy} why={!x.url && 'Enter an address first.'} style={{ height: 31 }}>Send</Btn>
          </div>
          {body && <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <span style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}><span className="g" style={{ flex: 1 }}>Body</span>{insert.map(([n, src]) => <Btn key={n} onClick={() => put(src)} style={{ height: 25 }}>{n}</Btn>)}</span>
            <Tags label="Body" area={area} value={x.body ?? ''} onChange={(v) => up({ body: v })} />
          </div>}
          {(x.headers ?? []).map((h, i) => {
            const at = (p: Partial<typeof h>) => up({ headers: x.headers!.map((y, k) => (k === i ? { ...y, ...p } : y)) });
            return <div key={i} style={{ display: 'flex', gap: 8, alignItems: 'center' }}><Text label="Header" mono value={h.name} placeholder="Header" onChange={(name) => at({ name })} style={{ width: 200 }} /><Text label="Value of the header" mono value={h.value} onChange={(value) => at({ value })} style={{ flex: 1 }} /><IconBtn icon="x" size={24} label="Remove the header" onClick={() => up({ headers: x.headers!.filter((_, k) => k !== i) })} /></div>;
          })}
          <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end' }}>
            <Field label="Signs in with" style={{ flex: '0 1 210px' }}><Select value={x.auth ?? ''} options={[['', 'Nothing'], ['bearer', 'A token'], ['basic', 'User name and password'], ['header', 'A token in its own header']]} onChange={(auth) => up({ auth, authName: auth === 'header' ? 'X-API-Key' : '' })} /></Field>
            {(x.auth === 'basic' || x.auth === 'header') && <Field label={x.auth === 'basic' ? 'User name' : 'Name of the header'} style={{ flex: '1 1 150px' }}><Text mono value={x.authName ?? ''} onChange={(authName) => up({ authName })} /></Field>}
            {x.auth && <Field label={x.auth === 'basic' ? 'Password' : 'Token'} style={{ flex: '1 1 180px' }}><Text type="password" value={secret ?? ''} placeholder={saved?.secret && secret === null ? 'In the vault' : 'Asked when needed'} onChange={(v) => (setSecret(v), setChanged(true), dirty(true))} /></Field>}
            <Btn icon="plus" style={{ height: 31 }} onClick={() => up({ headers: [...(x.headers ?? []), { name: '', value: '' }] })}>Header</Btn>
          </div>
          <div style={{ display: 'flex', gap: 20, alignItems: 'center', flexWrap: 'wrap' }}>
            <Switch on={!!x.confirm} onChange={(confirm) => up({ confirm })}>Ask before sending</Switch>
            <span className="g">{t ? `Values come from ${t.session.name || t.session.host}.` : 'Values like {{session}} come from the open session.'}</span>
          </div>
        </form>
      </section>
      <Output title="Answer" text={got?.error || got?.answer?.body || ''} sets={[['network-common', 5], ['automation', 5]]} empty={got?.answer ? 'The answer is empty.' : 'The answer appears here.'} note={got?.answer && <span className={bad ? 'bad' : 'good'}>{got.answer.text}, {got.answer.ms} ms</span>} />
    </>
  );
}
const strip = ({ secret: _, ...r }: RequestView): Request => structuredClone(r);
