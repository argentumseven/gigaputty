import { expect, test } from 'vitest';
import { clean, onlyReads, risksOf } from './risk';

test('finds commands that interrupt or delete', () => {
  for (const t of ['reload', 'reload in 5\\r', 'conf t\\rno vlan 10\\r', 'sudo rm -rf /var/x', 'write erase', 'request system reboot', 'Restart-Computer -Force', 'Remove-Item x', 'interface Gi1/0/1\\rshutdown\\r', 'cd /tmp && rm -r x', 'systemctl restart nginx', 'delete flash:x.bin', 'shutdown -h now', 'dd if=/dev/zero of=/dev/sda', 'del /s x', 'DROP TABLE users', 'clear ip bgp *'])
    expect(risksOf(t), t).not.toHaveLength(0);
  for (const t of ['show reload', 'reload cancel', 'show version', 'interface Gi1/0/1\\rno shutdown\\r', 'grep -r format .', 'show running-config | include shutdown', 'no logging console', 'echo reload', 'git rm x', 'ls'])
    expect(risksOf(t), t).toHaveLength(0);
  expect(risksOf('en\\rreload\\r')[0].text).toBe('reload');
});

test('knows what only reads', () => {
  for (const t of ['show version\\r', 'terminal length 0\\r', 'show int {{?Interface|Gi1}}\\r', 'Get-Service\\r', 'show mac | include {{?MAC}}\\r{{wait 5 or continue:(?<port>Gi\\S+)}}{{if $port:.}}show interfaces {{$port}}\\r{{end}}', 'systemctl status x'])
    expect(onlyReads(t), t).toBe(true);
  for (const t of ['show run | redirect flash:x', 'cat x > y', 'show version\\rreload\\r', 'conf t', '{{password}}\\r', 'ls; reboot', 'cat $(rm x)', 'Get-Item x | Remove-Item', ''])
    expect(onlyReads(t), t).toBe(false);
});

test('takes control characters and hidden ones out', () => {
  expect(clean('ls\u001b[201~\r\nrm\u0003\tx\u202e\u200b')).toEqual({ text: 'ls[201~\nrm\tx', controls: 2, hidden: 2 });
  expect(clean('größe 漢字 👍🏽 👩‍💻')).toEqual({ text: 'größe 漢字 👍🏽 👩‍💻', controls: 0, hidden: 0 });
});
