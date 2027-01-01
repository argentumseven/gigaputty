import { useState, type CSSProperties, type ReactNode } from 'react';
import { Btn, Modal, Switch } from './ui';

interface Props {
  q: { host: string; keyType: string; bits?: number; sha256: string; md5?: string; known?: string[]; show?: string };
  answer: (v: unknown) => void;
  plate: CSSProperties;
  whose: ReactNode;
  children: ReactNode;
}

// A key that replaces a trusted one is not accepted with one click. The answer
// names the key on screen, and the program refuses any other.
export function ChangedKey({ q, answer, plate, whose, children }: Props) {
  const [expected, setExpected] = useState(false);
  const replaces = q.known?.some((k) => k.startsWith(q.keyType + ' '));
  const go = (decision: string) => expected && answer({ decision, fingerprint: q.sha256 });
  const no = () => answer(null);
  return (
    <Modal width={650} title={`The key of ${q.host} has changed`} onClose={no}
      foot={<>
        <Btn disabled={!expected} onClick={() => go('once')}>Connect once</Btn>
        <Btn disabled={!expected} pri={expected} onClick={() => go('always')}>{replaces ? 'Replace old key' : 'Trust new key'}</Btn>
        <Btn pri={!expected} onClick={no}>Do not connect</Btn>
      </>}>
      {whose}
      <span>The connection stopped before sign-in. No password was sent.</span>
      {q.known?.map((k) => {
        const [kind, sum] = k.split(' ');
        return <div key={k} style={plate}><strong>OLD KEY</strong> <span className="g">Trusted until now, {kind}</span><div className="m g">{sum}</div></div>;
      })}
      <div style={{ ...plate, border: '1px solid var(--warn)' }}>
        <strong className="warn">NEW KEY</strong> <span className="g">Shown by the server now, {q.keyType}{q.bits ? ` with ${q.bits} bits` : ''}</span>
        <div className="m">{q.sha256}</div>
      </div>
      {children}
      <span>This is normal after a device was replaced, reset or reinstalled. Otherwise something else may be answering in its place.</span>
      <Switch on={expected} onChange={setExpected}>I know why this key changed</Switch>
      <span className="g">{!expected ? 'Leave this off if you are not sure, and ask whoever looks after the device.'
        : replaces ? 'Replace old key saves the new key in your profile and deletes the old one. Connect once changes nothing.'
        : 'Trust new key saves it in your profile. The old key is of another type and stays. Connect once changes nothing.'}</span>
      <details>
        <summary className="g">How to check the new key</summary>
        <p className="g">Compare the new key with the fingerprint on the device's own console, or ask its owner over another channel.</p>
        {q.show && <p className="g">On a server with OpenSSH, this command shows it: <span className="m">{q.show}</span></p>}
        {q.md5 && <p className="g">Older devices show the MD5 fingerprint instead: <span className="m">{q.md5}</span></p>}
      </details>
    </Modal>
  );
}
