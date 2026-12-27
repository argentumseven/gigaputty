import { expect, test } from 'vitest';
import { securityRows, securityTitle } from './security';

const ssh = {
  protocol: 'ssh', remote: 'router.example', encrypted: true, postQuantum: true,
  kex: 'mlkem768x25519-sha256', hostKeySha256: 'SHA256:example',
  cipherIn: 'aes128-gcm@openssh.com', cipherOut: 'aes128-ctr', macOut: 'hmac-sha2-256',
};

test('lists negotiated algorithms and fingerprint without connection addresses', () => {
  expect(securityRows(ssh)).toEqual([
    ['Protection', 'Post-quantum key exchange'],
    ['Key exchange', ssh.kex],
    ['Outgoing cipher', ssh.cipherOut],
    ['Incoming cipher', ssh.cipherIn],
    ['Outgoing integrity', ssh.macOut],
    ['Incoming integrity', 'Built into the cipher (AEAD)'],
    ['Fingerprint', ssh.hostKeySha256],
  ]);
});

test('keeps warnings visible and omits network protection for local sessions', () => {
  expect(securityTitle({ ...ssh, weak: ['ssh-rsa'] })).toBe('Weak algorithms in use');
  expect(securityTitle({ ...ssh, encrypted: false })).toBe('Unencrypted connection');
  expect(securityRows({ ...ssh, protocol: 'local' })).toEqual([]);
  expect(securityRows({ ...ssh, protocol: 'serial' })).toEqual([]);
});
