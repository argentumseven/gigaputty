// Drive the bundled UI, the real development bridge and a local PTY.
// Trace the backend and children from exec. Browser requests are checked
// separately, excluding Chromium's own background services.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { chromium } from 'playwright-core';

const dir = mkdtempSync(join(tmpdir(), 'gigaputty-'));
const trace = join(dir, 'network');
const server = spawn('strace', ['-f', '-qq', '-s', '0', '-e', 'trace=socket,connect,sendto,sendmsg,sendmmsg', '-o', trace, resolve(process.argv[2]), '-dir', dir], {
  detached: true, stdio: ['ignore', 'pipe', 'inherit'], env: { ...process.env, HOME: dir, SHELL: '/bin/bash' },
});
const stopped = once(server, 'exit');
let browser;
try {
  const url = new URL(String(await Promise.race([once(server.stdout, 'data'), stopped.then(() => { throw Error('server did not start'); })])).trim());
  assert.equal(url.hostname, '127.0.0.1');
  const executablePath = process.env.CHROME || ['/usr/bin/google-chrome', '/usr/bin/chromium'].find(existsSync);
  browser = await chromium.launch({ executablePath, headless: true });
  const page = await browser.newPage({ serviceWorkers: 'block' });
  const problems = [];
  let sent = 0, acked = 0;
  page.on('pageerror', (e) => problems.push(e.message));
  page.on('websocket', (ws) => {
    if (new URL(ws.url()).host !== url.host) problems.push('external websocket');
    ws.on('framereceived', ({ payload }) => {
      const msg = JSON.parse(payload);
      if (msg.event === 'out') sent += msg.data.n;
    });
  });
  await page.route('**/*', (route) => {
    const req = route.request();
    const target = new URL(req.url());
    if (target.origin !== url.origin && !['data:', 'blob:'].includes(target.protocol)) {
      problems.push('external request');
      return route.abort();
    }
    if (target.pathname === '/rpc') {
      const rpc = JSON.parse(req.postData());
      if (rpc.method === 'Ack') acked += rpc.args[1];
    }
    return route.continue();
  });
  page.setDefaultTimeout(9000);
  await page.goto(url.href);
  await page.locator('.launch').first().waitFor();
  await sleep(11000); // includes the first inventory timer, with no sources configured
  const tools = page.getByRole('navigation', { name: 'Tools' });
  await tools.getByRole('button', { name: 'Settings' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Layout and tools' }).click();
  await dialog.getByRole('switch', { name: 'Show automation' }).click();
  await dialog.getByRole('button', { name: 'Encrypted sync' }).click();
  await dialog.getByRole('button', { name: 'Choose file and preview…' }).waitFor();
  await dialog.getByRole('button', { name: 'Done' }).click();
  assert.equal(await tools.getByRole('button', { name: 'Automation' }).count(), 0);
  await page.keyboard.press('Alt+q');
  const privacy = page.getByRole('switch', { name: /Private session/ });
  await privacy.click();
  const shell = page.locator('.launch').filter({ has: privacy }).first().getByRole('button', { name: /^bash$/i });
  await shell.click();
  await page.locator('main .xterm').first().waitFor();
  await page.getByText('Private', { exact: true }).first().waitFor();
  await sleep(400);
  await page.keyboard.type("head -c 5500000 /dev/zero | tr '\\0' x; echo finished");
  await page.keyboard.press('Enter');
  for (let i = 0; i < 300 && (sent < 5500000 || sent !== acked); i++) await sleep(100);
  assert.ok(sent >= 5500000, 'terminal stalled at ' + sent + ' bytes');
  assert.equal(acked, sent);
  assert.deepEqual(problems, []);
  console.log('Local shell and xterm passed with', sent, 'acknowledged bytes');
} finally {
  await browser?.close();
  if (server.exitCode === null && server.signalCode === null) process.kill(-server.pid, 'SIGTERM');
  await stopped;
  const lines = readFileSync(trace, 'utf8').split('\n');
  rmSync(dir, { recursive: true, force: true });
  // Include DNS to a loopback resolver and attempts via systemd-resolved.
  const outside = lines.filter((s) => /htons\(53\)|io\.systemd\.Resolve/.test(s) ||
    (s.includes('sa_family=AF_INET') && !/inet_addr\("127\.|inet_pton\(AF_INET6, "::1"/.test(s)));
  assert.ok(lines.some((s) => s.includes('socket(AF_INET')), 'missing process trace');
  assert.equal(outside.length, 0, 'unexpected network or resolver activity');
  console.log('No unexpected TCP, UDP or resolver attempts observed');
}
