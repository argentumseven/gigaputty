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
  const sent = new Map(), acked = new Map(), tail = new Map();
  const add = (counts, tab, n) => counts.set(tab, (counts.get(tab) ?? 0) + n);
  page.on('pageerror', (e) => problems.push(e.message));
  page.on('websocket', (ws) => {
    if (new URL(ws.url()).host !== url.host) problems.push('external websocket');
    ws.on('framereceived', ({ payload }) => {
      const msg = JSON.parse(payload);
      if (msg.event === 'out') {
        const { tab, n, data } = msg.data;
        add(sent, tab, n);
        tail.set(tab, ((tail.get(tab) ?? '') + Buffer.from(data, 'base64').toString('latin1').slice(-512)).slice(-512));
      }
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
      if (rpc.method === 'Ack') add(acked, rpc.args[0], rpc.args[1]);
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
  await page.getByRole('button', { name: /^Connection details for / }).click();
  await dialog.getByText('Private', { exact: true }).waitFor();
  await dialog.getByText('Not marked production', { exact: true }).waitFor();
  await dialog.getByRole('button', { name: 'Done' }).click();
  await page.keyboard.press('Alt+a');
  await page.locator('main .xterm').nth(1).waitFor();
  await page.getByText('Private', { exact: true }).nth(1).waitFor();
  await page.getByText('2 connected', { exact: true }).waitFor();
  await page.keyboard.press('Alt+g');
  await dialog.getByRole('button', { name: 'Type into 2', exact: true }).click();
  const stop = page.getByRole('button', { name: 'Typing into 2 sessions. Stop' });
  await stop.waitFor();
  await page.locator('main .xterm').last().click();
  await page.keyboard.type("head -c 5500000 /dev/zero | tr '\\0' x; echo finished");
  await page.keyboard.press('Enter');
  const complete = () => sent.size === 2 && [...sent].every(([id, n]) =>
    n >= 5500000 && tail.get(id).includes('xxxxfinished') && acked.get(id) === n);
  // Slow runners can spend longer drawing two terminals. Distinguish active
  // progress from a lost acknowledgement which stalls the output window.
  let bytes = 0, progress = Date.now();
  const deadline = progress + 180000;
  while (Date.now() < deadline && Date.now() - progress < 30000) {
    await sleep(100);
    const next = [...acked.values()].reduce((a, b) => a + b, 0);
    if (next !== bytes) {
      progress = Date.now();
      bytes = next;
    } else if (complete()) break;
  }
  await stop.click();
  await stop.waitFor({ state: 'detached' });
  assert.deepEqual(acked, sent, 'completed writes must release the right terminal');
  assert.ok(complete(), 'terminal stalled at ' + [...sent.values()].join(', ') + ' bytes');
  assert.deepEqual(problems, []);
  console.log('Broadcast to two private shells passed with', [...sent.values()].join(' and '), 'acknowledged bytes');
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
