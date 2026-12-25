// Two pages of the settings: logins shared by sessions, and SSH keys.
import { useEffect, useState, type CSSProperties } from 'react';
import { api, type Credential, type GeneratedKey } from './api';
import { copy, on } from './bridge';
import { Certificates } from './SessionDialog';
import { attempt, focused, set, toast, useApp } from './state';
import { Btn, Field, Ic, Select, Switch, Table, Text } from './ui';

const row: CSSProperties = { display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end' };
const pick = async (title: string) => (await attempt(api.PickFiles(title, false)))?.[0];

export function Logins() {
  const list = useApp((s) => s.cfg.credentials) ?? [];
  const sessions = useApp((s) => s.cfg.sessions) ?? [];
  const [x, setX] = useState<Credential | null>(null);
  const [pass, setPass] = useState<string | null>(null);
  const edit = (c: Credential) => (setX({ ...c }), setPass(null));
  if (x) {
    const save = async () => {
      if (await attempt(api.SaveCredential({ ...x, name: x.name.trim() || x.username }, pass))) setX(null);
    };
    return (
      <>
        <div style={row}><Field label="Name" style={{ flex: '1 1 180px' }}><Text auto value={x.name} placeholder={x.username} onChange={(name) => setX({ ...x, name })} /></Field><Field label="User name" style={{ flex: '1 1 180px' }}><Text mono value={x.username} onChange={(username) => setX({ ...x, username })} /></Field></div>
        <Field label="Password"><Text type="password" value={pass ?? ''} placeholder={x.id ? 'Unchanged' : 'Asked when needed'} onChange={setPass} /></Field>
        <div style={row}><Field label="Key file" style={{ flex: 1 }}><Text mono value={x.identityFile ?? ''} placeholder="The usual ones and the key agent" onChange={(identityFile) => setX({ ...x, identityFile })} /></Field><Btn style={{ height: 31 }} onClick={() => void pick('Key file').then((identityFile) => identityFile && setX({ ...x, identityFile }))}>Browse</Btn></div>
        <Certificates value={x.storeKey ?? ''} onChange={(storeKey) => setX({ ...x, storeKey: storeKey || undefined })} />
        <div style={{ display: 'flex', gap: 8 }}><Btn pri why={!x.username && 'Enter a user name first.'} onClick={() => void save()}>Save login</Btn><Btn onClick={() => setX(null)}>Cancel</Btn></div>
      </>
    );
  }
  const used = (id: string) => sessions.filter((s) => s.credentialId === id).length;
  return (
    <>
      <span className="g">A login that many sessions share. Change its password, key or certificate once and all of them use the new one. Choose it in the settings of a session, or right click sessions or a folder in the list.</span>
      {list.length > 0 && <Table
        label="Logins" rows={list} id={(c) => c.id} first={{ col: 0 }}
        cols={[
          { name: 'Name', w: 'minmax(0,1fr)', by: (c) => c.name, cell: (c) => c.name },
          { name: 'User name', w: 'minmax(0,1fr)', by: (c) => c.username, cell: (c) => <span className="g m">{c.username}</span> },
          { name: 'Key', w: 'minmax(0,1fr)', by: (c) => c.identityFile ?? c.storeKey ?? '', title: (c) => c.identityFile, cell: (c) => <span className="g">{[c.storeKey && 'certificate of Windows', c.identityFile].filter(Boolean).join(', ')}</span> },
          { name: 'Sessions', w: '64px', num: true, by: (c) => used(c.id), cell: (c) => used(c.id) },
          { name: '', w: '110px', cell: (c) => <span className="acts">
            <Btn label={`Edit ${c.name}`} onClick={() => edit(c)}>Edit</Btn>
            <Btn label={`Delete ${c.name}`} onClick={() => set({ popup: { kind: 'confirm', title: `Delete ${c.name}?`, text: used(c.id) ? 'Sessions that use it ask for the user name and password again.' : 'Its saved password is removed too.', ok: 'Delete', danger: true, run: () => void attempt(api.DeleteCredential(c.id)) } })}>Delete</Btn>
          </span> },
        ]}
      />}
      <div><Btn icon="plus" onClick={() => edit({ id: '', name: '', username: '' })}>Login</Btn></div>
    </>
  );
}

const kinds: [string, string][] = [['ed25519', 'Ed25519, the usual choice'], ['ed25519-sk', 'Ed25519 on a security key'], ['ecdsa-sk', 'ECDSA on a security key, also older ones'], ['ecdsa256', 'ECDSA 256'], ['ecdsa384', 'ECDSA 384'], ['ecdsa521', 'ECDSA 521'], ['rsa3072', 'RSA 3072'], ['rsa4096', 'RSA 4096, for old devices'], ['rsa2048', 'RSA 2048, for very old devices']];

export function SSHKeys() {
  const t = useApp(focused);
  const [kind, setKind] = useState('ed25519');
  const [path, setPath] = useState('~/.ssh/id_ed25519');
  const [comment, setComment] = useState('');
  const [pass, setPass] = useState('');
  const [again, setAgain] = useState('');
  const [from, setFrom] = useState('');
  const [old, setOld] = useState('');
  const [key, setKey] = useState<Partial<GeneratedKey> | null>(null);
  const [busy, setBusy] = useState(false);
  const [pin, setPin] = useState(false);
  const [hint, setHint] = useState('');
  useEffect(() => {
    const off = on('hint', setHint);
    return () => (off(), void api.StopSecurityKey());
  }, []);
  const device = kind.endsWith('-sk');
  const run = async (p: Promise<GeneratedKey | null>) => {
    setBusy(true);
    const k = await attempt(p);
    setBusy(false);
    if (k) (setKey(k), setPass(''), setAgain(''), setOld(''));
  };
  const look = async () => {
    const p = await pick('Key file');
    const pub = p && (await attempt(api.PublicKey(p)));
    if (pub) setKey({ path: p, publicKey: pub });
  };
  const install = async () => {
    if (await attempt(api.InstallKey(t!.id, key!.path!).then(() => true))) toast(`The key opens ${t!.session.name || t!.session.host} now`);
  };
  return (
    <>
      {key && (
        <div style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r),7px)', padding: 12, display: 'flex', flexDirection: 'column', gap: 9 }}>
          <span><strong style={{ fontWeight: 600 }}>Public key</strong> <span className="g">of {key.path}</span></span>
          <span className="m" style={{ fontSize: 12, overflowWrap: 'anywhere', userSelect: 'all' }}>{key.publicKey}</span>
          {key.fingerprint && <span className="g m" style={{ fontSize: 12 }}>{key.fingerprint}</span>}
          <div style={{ display: 'flex', gap: 8 }}>
            <Btn onClick={() => void copy(key.publicKey!).then(() => toast('Copied'))}>Copy</Btn>
            <Btn disabled={!t || t.state !== 'open' || t.session.protocol !== 'ssh'} onClick={() => void install()}>{t?.session.protocol === 'ssh' ? `Allow it on ${t.session.name || t.session.host}` : 'Allow it on a server: open the session first'}</Btn>
            <Btn onClick={() => setKey(null)}>Hide</Btn>
          </div>
        </div>
      )}
      <h2 className="h">New key</h2>
      <div style={row}>
        <Field label="Kind" style={{ flex: '1 1 200px' }}><Select value={kind} options={kinds} onChange={(k) => (setKind(k), setPath(path.replace(/id_(ed25519|ecdsa|rsa)(_sk)?$/, `id_${k.replace(/^(ecdsa|rsa)\d+/, '$1').replace('-', '_')}`)))} /></Field>
        <Field label="File" style={{ flex: '1 1 220px' }}><Text mono value={path} onChange={setPath} /></Field>
        <Field label="Comment" style={{ flex: '1 1 140px' }}><Text value={comment} placeholder="Whose key it is" onChange={setComment} /></Field>
      </div>
      <div style={row}>
        <Field label="Passphrase, empty for none" style={{ flex: '1 1 180px' }}><Text type="password" value={pass} onChange={setPass} /></Field>
        <Field label="Passphrase again" style={{ flex: '1 1 180px' }}><Text type="password" value={again} onChange={setAgain} /></Field>
        <Btn pri style={{ height: 31 }} disabled={busy} why={!path ? 'Enter a file for the key first.' : pass !== again && 'The two passphrases are not the same.'} onClick={() => void run(device ? api.GenerateSecurityKey(path, kind, comment, pass, pin) : api.GenerateKey(path, kind, comment, pass))}>Make the key</Btn>
      </div>
      {device && <>
        <Switch on={pin} onChange={setPin}>Ask for the PIN of the security key at every use</Switch>
        <span className="g">For YubiKeys and others with FIDO2 or U2F. The private key never leaves the device. The file only names it, and is of no use without the device.</span>
      </>}
      {busy && hint && <div role="status" className="entry" style={{ paddingRight: 6, minHeight: 38 }}><Ic n="key" s={14} /><span style={{ flex: 1 }}>{hint}</span><Btn onClick={() => void api.StopSecurityKey()}>Stop</Btn></div>}
      <h2 className="h" style={{ borderTop: '1px solid var(--line)', paddingTop: 14 }}>Use a PuTTY key elsewhere</h2>
      <span className="g">This program reads .ppk files as they are. Convert one to use it with OpenSSH.</span>
      <div style={row}>
        <Field label="Key file" style={{ flex: '2 1 220px' }}><Text mono value={from} placeholder="key.ppk" onChange={setFrom} /></Field>
        <Btn style={{ height: 31 }} onClick={() => void pick('Key file').then((p) => p && setFrom(p))}>Browse</Btn>
        <Field label="Its passphrase" style={{ flex: '1 1 130px' }}><Text type="password" value={old} onChange={setOld} /></Field>
        <Btn style={{ height: 31 }} disabled={busy || !from} onClick={() => void run(api.ConvertKey(from, `${from.replace(/\.ppk$/i, '')}${/\.ppk$/i.test(from) ? '' : '-openssh'}`, old, ''))}>Convert</Btn>
      </div>
      <div><Btn onClick={() => void look()}>Show the public key of a file</Btn></div>
    </>
  );
}
