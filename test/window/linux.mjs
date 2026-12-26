// Drive the bundled UI, the real development bridge and a local PTY.
// Trace the backend and children from exec. Browser requests are checked
// separately, excluding Chromium's own background services.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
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
  const macros = [];
  const networkActions = [];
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
      if (['CheckConnection', 'Explore', 'Refresh', 'Start'].includes(rpc.method)) networkActions.push(rpc.method);
      if (rpc.method === 'RunMacroAt') macros.push(rpc.args);
      if (rpc.method === 'Ack') add(acked, rpc.args[0], rpc.args[1]);
    }
    return route.continue();
  });
  page.setDefaultTimeout(9000);
  await page.goto(url.href);
  await page.locator('.launch').first().waitFor();
  // Simulate reopening a moved workspace. Both the first inventory timer
  // and opening the Automation dialog must leave the network alone.
  writeFileSync(join(dir, 'settings.json'), JSON.stringify({ restoreTabs: true }));
  writeFileSync(join(dir, 'state.json'), JSON.stringify({ open: {
    at: 0, spaces: [{ name: 'Saved', root: { kind: 'leaf', id: 'pane', tabs: ['old'], active: 'old' }, focus: 'old' }],
    tabs: { old: { protocol: 'ssh', host: '192.0.2.5', port: 22 } },
  } }));
  writeFileSync(join(dir, 'automation.json'), JSON.stringify({ connections: [{
    id: 'saved', kind: 'netbox', name: 'Saved inventory', url: 'https://inventory.invalid', refreshMin: 15, fills: [{ folder: 'Devices', filter: '' }],
  }] }));
  await page.reload();
  const restored = page.getByRole('status').filter({ hasText: 'Restored offline' });
  await restored.getByRole('button', { name: /connect/i }).waitFor();
  const tools = page.getByRole('navigation', { name: 'Tools' });
  await tools.getByRole('button', { name: 'Automation' }).click();
  const automation = page.getByRole('dialog', { name: 'Automation' });
  await automation.getByRole('button', { name: 'Preview live inventory' }).waitFor();
  assert.equal(await automation.getByRole('switch', { name: /Run scheduled refreshes/ }).getAttribute('aria-checked'), 'false');
  await sleep(11000);
  assert.deepEqual(networkActions, []);
  await automation.getByRole('button', { name: 'Close', exact: true }).click();
  await restored.getByRole('button', { name: 'Close', exact: true }).click();
  await page.locator('.launch').first().waitFor();
  console.log('Saved session and scheduled inventory stayed offline');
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
  // Let a Bash read loop stand in for an interactive CLI. Check what the
  // program actually reads, including whether a button submits the line.
  const terminal = page.locator('main .xterm').first();
  const output = async (text) => {
    const end = Date.now() + 8000;
    while (Date.now() < end) {
      if ([...tail.values()].some((s) => s.includes(text))) return;
      await sleep(50);
    }
    assert.fail('Missing PTY output ' + text + ' in ' + JSON.stringify([...tail.values()]));
  };
  const bar = async (name) => {
    await page.getByRole('button', { name: /^Button bar: / }).click();
    await page.getByRole('menuitemradio', { name, exact: true }).click();
    await page.getByRole('toolbar', { name: name + ' buttons', exact: true }).waitFor();
  };
  const control = (name) => page.locator('.barbox').getByRole('button', { name, exact: true });
  await terminal.click();
  await page.keyboard.type("printf 'cli %s\\n' ready; while IFS= read -r cmd; do printf 'received <%s>\\n' \"$cmd\"; [[ $cmd == /done ]] && break; done");
  await page.keyboard.press('Enter');
  await output('cli ready');
  await page.keyboard.press('Alt+x');
  await dialog.getByRole('combobox').fill('Hermes Agent');
  await dialog.getByRole('option', { name: /Show Hermes Agent buttons/ }).click();
  assert.equal(macros.length, 0);
  await control('Status').click();
  await output('received </status>');
  await bar('Ollama chat');
  await control('Model info').click();
  await output('received </show info>');
  await control('Load model').click();
  await page.keyboard.type('hermes3:8b');
  await page.keyboard.press('Enter');
  await output('received </load hermes3:8b>');
  await bar('AI tools (shell)');
  await control('llama-cli').click();
  await page.keyboard.type('local.gguf');
  await page.keyboard.press('Enter');
  await output('received <llama-cli -m local.gguf>');
  await bar('llama.cpp chat');
  await control('Regenerate').click();
  await output('received </regen>');
  await page.keyboard.type('/done');
  await page.keyboard.press('Enter');
  await output('received </done>');
  assert.deepEqual(macros.map((args) => args[2]), ['/status\\r', '/show info\\r', '/regen\\r']);
  assert.ok(macros.every(([targets]) => targets.length === 1 && targets[0].generation > 0));
  console.log('Harness buttons and editable arguments passed with a local PTY');
  // Optional check against an installed llama.cpp CLI and a local test
  // GGUF. Keep the model offline and the prompt and attached file synthetic.
  if (process.env.GP_LLAMA_CLI && process.env.GP_LLAMA_GGUF) {
    writeFileSync(join(dir, 'fixture.txt'), 'Test attachment');
    await page.keyboard.type('cd "$HOME" && "$GP_LLAMA_CLI" --offline -m "$GP_LLAMA_GGUF" -t 1 -ngl 0 --no-warmup -n 1');
    await page.keyboard.press('Enter');
    await output('available commands');
    await control('Regenerate').click();
    await output('No message to regenerate');
    await control('Read file').click();
    await page.keyboard.type('fixture.txt');
    await page.keyboard.press('Enter');
    await output("Loaded text from 'fixture.txt'");
    await page.keyboard.type('Hello');
    await page.keyboard.press('Enter');
    await output('Generation:');
    tail.clear();
    await control('Regenerate').click();
    await output('Generation:');
    await control('Clear chat').focus();
    await control('Clear chat').click();
    await page.keyboard.press('Enter');
    await output('Chat history cleared');
    await control('Exit chat').focus();
    await control('Exit chat').click();
    await page.keyboard.press('Enter');
    await output('Exiting...');
    console.log('llama-cli file input, regeneration, clear and exit passed');
  }
  const previousMacros = macros.length;
  await page.keyboard.press('Alt+a');
  await page.locator('main .xterm').nth(1).waitFor();
  await page.getByText('Private', { exact: true }).nth(1).waitFor();
  await page.getByText('2 connected', { exact: true }).waitFor();
  await page.keyboard.press('Alt+g');
  await dialog.getByRole('button', { name: 'Type into 2', exact: true }).click();
  const stop = page.getByRole('button', { name: 'Typing into 2 sessions. Stop' });
  await stop.waitFor();
  await bar('Hermes Agent');
  assert.equal(await control('Status').isDisabled(), true);
  assert.equal(await control('New session').isDisabled(), true);
  await page.keyboard.press('Alt+x');
  await dialog.getByRole('combobox').fill('/status');
  await dialog.getByRole('option', { name: /^Status.*\/status/ }).click();
  await page.getByText('Stop broadcasting before using this button.', { exact: true }).waitFor();
  assert.equal(macros.length, previousMacros);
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
