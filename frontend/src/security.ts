import type { Info } from './api';

export function securityTitle(i: Info) {
  if (!i.protocol || i.protocol === 'local' || i.protocol === 'serial') return '';
  if (!i.encrypted) return 'Unencrypted connection';
  if (i.weak?.length) return 'Weak algorithms in use';
  return i.postQuantum ? 'Post-quantum key exchange' : 'Encrypted connection';
}

export function securityRows(i: Info): [string, string][] {
  const title = securityTitle(i);
  if (!title) return [];
  const rows: [string, string][] = [['Protection', title]];
  const add = (key: string, value?: string) => { if (value) rows.push([key, value]); };
  const pair = (key: string, out?: string, incoming?: string) => {
    if (out === incoming) return add(key, out);
    add('Outgoing ' + key.toLowerCase(), out);
    add('Incoming ' + key.toLowerCase(), incoming);
  };
  const integrity = (cipher?: string, mac?: string) => mac ||
    (cipher && ['aes128-gcm@openssh.com', 'aes256-gcm@openssh.com', 'chacha20-poly1305@openssh.com'].includes(cipher) ? 'Built into the cipher (AEAD)' : undefined);
  add('Server software', i.serverVersion);
  add('Key exchange', i.kex);
  pair('Cipher', i.cipherOut, i.cipherIn);
  pair('Integrity', integrity(i.cipherOut, i.macOut), integrity(i.cipherIn, i.macIn));
  add('Host key', i.hostKeyAlgo);
  add('Fingerprint', i.hostKeySha256);
  add('Weak algorithms', i.weak?.join(', '));
  return rows;
}
