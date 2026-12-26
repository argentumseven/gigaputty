// Drives the program on Windows: node run.mjs <GigaPuTTY.exe> <the one of open.sh> <folder for pictures>
// The first is what people get. Nothing can look into its window, so it is used
// with keys that Windows itself sends. The pages of the second are driven
// through the debugging port of the web view.
import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { chromium } from 'playwright-core';

const real = path.resolve(process.argv[2]);
const exe = path.resolve(process.argv[3]);
const out = path.resolve(process.argv[4] ?? 'pictures');
fs.mkdirSync(out, { recursive: true });
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gigaputty-'));
const port = 9333; // as in open.sh
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let bad = 0;
const ok = (what, good, note = '') => {
  console.log(`${good ? 'ok  ' : 'FAIL'} ${what}${good ? '' : ` ${note}`}`);
  if (!good) bad++;
};
const until = async (test, ms = 15000) => {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) if (await test()) return true;
  return false;
};
const powershell = (script) => {
  const r = spawnSync('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], { encoding: 'utf8', timeout: 30000 });
  if (r.status) console.log('powershell:', r.stderr.trim().slice(0, 400));
  return (r.stdout ?? '').trim();
};
/** Presses keys the way a person does, in the window that is in front. */
const press = (pid, keys) => powershell(`Add-Type -AssemblyName System.Windows.Forms, Microsoft.VisualBasic; [Microsoft.VisualBasic.Interaction]::AppActivate(${pid}); Start-Sleep -Milliseconds 300; [System.Windows.Forms.SendKeys]::SendWait('${keys}')`);
const screen = (name) => powershell(`Add-Type -AssemblyName System.Windows.Forms, System.Drawing; $b=[System.Windows.Forms.SystemInformation]::VirtualScreen; $i=New-Object System.Drawing.Bitmap $b.Width,$b.Height; $g=[System.Drawing.Graphics]::FromImage($i); $g.CopyFromScreen($b.Location,[System.Drawing.Point]::Empty,$b.Size); $i.Save('${path.join(out, name)}.png')`);

const run = (exe, dir) => {
  const p = spawn(exe, dir ? ['-dir', dir] : [], { env: { ...process.env, WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${port}` }, stdio: ['ignore', 'inherit', 'inherit'] });
  p.alive = () => p.exitCode === null && p.signalCode === null;
  return p;
};
async function start() {
  const p = run(exe, dir);
  let browser;
  if (!(await until(async () => {
    try {
      browser = await chromium.connectOverCDP(`http://127.0.0.1:${port}`);
      return browser.contexts()[0]?.pages().length;
    } catch {
      return false;
    }
  }, 60000))) {
    screen('00-no-window');
    console.log(powershell(`Get-CimInstance Win32_Process | Where-Object { $_.ProcessId -eq ${p.pid} -or $_.ParentProcessId -eq ${p.pid} -or $_.Name -eq 'msedgewebview2.exe' } | ForEach-Object { "$($_.ProcessId) $($_.ParentProcessId) $($_.Name) $($_.CommandLine)" }`).slice(0, 6000));
    console.log(powershell(`(Get-Process -Id ${p.pid}).MainWindowTitle; Get-NetTCPConnection -State Listen | Where-Object LocalPort -eq ${port} | Format-List LocalAddress, OwningProcess; Get-ChildItem 'HKLM:\\SOFTWARE\\WOW6432Node\\Microsoft\\EdgeUpdate\\Clients' -ErrorAction SilentlyContinue | ForEach-Object { "$((Get-ItemProperty $_.PSPath).name) $((Get-ItemProperty $_.PSPath).pv)" }`));
    console.log(fs.readdirSync(dir).join(' '));
    p.kill();
    throw new Error(`no window, the program ${p.alive() ? 'runs' : `ended with ${p.exitCode}`}`);
  }
  const page = browser.contexts()[0].pages()[0];
  page.setDefaultTimeout(8000);
  page.on('pageerror', (e) => ok('no error in the page', false, e.message));
  return { p, page, browser };
}

// The same option by the other documented way.
powershell(`$k='HKCU:\\Software\\Policies\\Microsoft\\Edge\\WebView2\\AdditionalBrowserArguments'; New-Item -Path $k -Force | Out-Null; Set-ItemProperty -Path $k -Name '${path.basename(exe)}' -Value '--remote-debugging-port=${port}'`);

// As on a network without a way out. What stays on this computer is not blocked.
const own = path.join(path.dirname(real), 'webview2');
const renderer = path.join(own, 'msedgewebview2.exe');
for (const f of [real, exe, renderer]) powershell(`New-NetFirewallRule -DisplayName 'gigaputty test' -Direction Outbound -Action Block -Program '${f}' | Out-Null`);
/** Connections of the program itself to anywhere else. */
const outside = (pid = p.pid) => powershell(`Get-NetTCPConnection -OwningProcess ${pid} -ErrorAction SilentlyContinue | Where-Object { $_.State -ne 'Listen' -and $_.RemoteAddress -notin '127.0.0.1','::1','0.0.0.0','::' } | ForEach-Object { "$($_.RemoteAddress):$($_.RemotePort) $($_.State)" }`);

// What people get.
{
  const dir = path.join(path.dirname(real), 'gigaputty-data');
  const p = run(real);
  const lines = (script) => powershell(script).split(/\r?\n/).filter(Boolean);
  const shells = () => lines(`Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq ${p.pid} -and $_.Name -notin 'msedgewebview2.exe','conhost.exe','OpenConsole.exe' } | ForEach-Object { $_.Name }`);
  const views = () => lines(`Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq ${p.pid} -and $_.Name -eq 'msedgewebview2.exe' } | ForEach-Object { $_.CommandLine }`);
  const title = () => powershell(`(Get-Process -Id ${p.pid}).MainWindowTitle`);
  ok('shipped: the window opens', await until(() => title() !== '' && views().length, 60000), title());
  await sleep(6000);
  screen('s1-start');
  ok('shipped: the default profile is portable', fs.existsSync(path.join(dir, 'webview')));
  const paths = lines(`Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq ${p.pid} -and $_.Name -eq 'msedgewebview2.exe' } | ForEach-Object { $_.ExecutablePath }`);
  ok('shipped: the fixed runtime is in use', paths.length && paths.every((v) => v.toLowerCase() === renderer.toLowerCase()), paths.join(', '));
  const port9333 = lines(`Get-NetTCPConnection -State Listen -LocalPort ${port} -ErrorAction SilentlyContinue | ForEach-Object { $_.OwningProcess }`);
  ok('shipped: nobody can look into the window from outside', !port9333.length && !views().some((c) => c.includes('remote-debugging')), views().join('\n'));
  const proof = 'C:\\gigaputty-works.txt';
  for (let i = 0; i < 4; i++) {
    press(p.pid, '%t');
    ok(`shipped: Alt+T starts shell ${i + 1}`, await until(() => shells().length === 1, 15000), shells().join(', '));
    await sleep(3000);
    fs.rmSync(proof, { force: true });
    press(p.pid, `echo works > ${proof}{ENTER}`);
    ok('shipped: it runs what is typed', await until(() => fs.existsSync(proof), 10000));
    screen(`s2-shell-${i + 1}`);
    press(p.pid, '%w');
    await sleep(700);
    if (shells().length) press(p.pid, '{ENTER}'); // asks before it closes a shell that runs
    ok('shipped: Alt+W ends it', await until(() => !shells().length, 10000), shells().join(', '));
    await sleep(700);
    ok('shipped: the program runs after closing it', p.alive(), `it ended with ${p.exitCode}`);
    if (!p.alive()) break;
  }
  screen('s3-after');
  ok('shipped: nothing was connected to', outside(p.pid) === '', outside(p.pid));
  if (p.alive()) powershell(`(Get-Process -Id ${p.pid}).CloseMainWindow()`);
  ok('shipped: the window closes without an error', (await until(() => !p.alive(), 15000)) && p.exitCode === 0, `code ${p.exitCode}`);
  if (p.alive()) p.kill();
  for (const f of fs.readdirSync(dir).filter((f) => /^crash/.test(f))) {
    const text = fs.readFileSync(path.join(dir, f), 'utf8');
    if (text) ok(`shipped: ${f}`, false, text.slice(0, 3000));
  }
  await sleep(1500);
}

let { p, page, browser } = await start();
ok('the start connects to nothing', outside() === '', outside());
const shot = (n) => page.screenshot({ path: path.join(out, `${n}.png`) });
const heads = () => page.locator('main .tilehd').count();
/** Opens a shell with the button of an empty tile. */
const shell = async (name) => {
  await page.locator('.launch').first().getByRole('button', { name, exact: true }).click();
  await page.locator('main .xterm').last().waitFor();
};
const confirm = async () => {
  const d = page.getByRole('dialog');
  if (await until(() => d.count(), 700)) await d.locator('button.pri').last().click();
};
const file = (n) => path.join(dir, n);

try {
  await page.waitForSelector('.launch', { timeout: 60000 });
  await shot('01-start');
  screen('02-screen');
  const names = await page.locator('.launch').first().getByRole('button').allTextContents();
  console.log('     offered:', names.join(', '));
  ok('Command Prompt and PowerShell are offered', names.includes('Command Prompt') && names.some((n) => /PowerShell/.test(n)));

  // Shells work, and closing them leaves the program running.
  await shell('Command Prompt');
  await sleep(1500);
  await page.keyboard.type(`echo works >  "${file('cmd.txt')}"\r`);
  ok('Command Prompt runs a command', await until(() => fs.existsSync(file('cmd.txt'))));
  await shot('03-cmd');
  await page.keyboard.press('Control+1');
  const ps = names.find((n) => /PowerShell/.test(n));
  await shell(ps);
  await sleep(3000);
  await page.keyboard.type(`'works' > '${file('ps.txt')}'\r`);
  ok('PowerShell runs a command', await until(() => fs.existsSync(file('ps.txt'))));
  await shot('04-two');
  for (let i = 0; i < 6; i++) {
    while ((await heads()) < 3) {
      await page.keyboard.press(i % 2 ? 'Control+2' : 'Control+1');
      await sleep(200);
      if (await page.locator('.launch').count()) await shell(i % 2 ? ps : 'Command Prompt');
      await sleep(400);
    }
    if (i === 2) await page.keyboard.type('dir /s C:\\Windows\\System32\r'); // one that is writing
    if (i === 3) await page.keyboard.type('exit\r'); // one that ended by itself
    await sleep(i === 3 ? 1500 : 300);
    await page.locator('main .tilehd').nth(i % 3).getByRole('button', { name: /^Close/ }).click();
    await confirm();
    await sleep(900);
    ok(`the program runs after closing tile ${i + 1}`, p.alive(), `it ended with ${p.exitCode}`);
    if (!p.alive()) throw new Error('the program is gone');
  }
  await shot('05-after-closing');

  // Real keys. A letter with Alt would make Windows look for a menu.
  const before = await heads();
  press(p.pid, '%q');
  ok('Alt+Q opens quick connect', await until(() => page.getByRole('dialog', { name: 'Quick connect' }).count(), 4000));
  screen('06-quick-connect');
  press(p.pid, '{ESC}');
  ok('Escape closes it', await until(async () => !(await page.getByRole('dialog').count()), 4000));
  press(p.pid, '%t');
  ok('Alt+T opens a shell', await until(async () => (await heads()) > before, 6000));
  await sleep(4000);
  const has = () => page.evaluate(() => `${document.hasFocus()} ${document.activeElement?.tagName} ${document.activeElement?.className}`);
  console.log('     the keys go to', await has());
  await page.evaluate(() => {
    window.seen = [];
    for (const n of ['keydown', 'keypress', 'input', 'blur', 'focus']) window.addEventListener(n, (e) => window.seen.push(`${n}:${e.key ?? e.data ?? ''}${e.defaultPrevented ? '!' : ''}`), true);
  });
  press(p.pid, `echo works > ${dir.replace(/[~]/g, '{~}')}\\keys.txt{ENTER}`);
  const typed = await until(() => fs.existsSync(file('keys.txt')), 10000);
  ok('real keys reach the shell', typed, await has());
  if (!typed) {
    console.log('     events:', (await page.evaluate(() => window.seen.join(' '))).slice(0, 1500));
    await page.keyboard.press('Alt+x');
    await page.keyboard.type('Copy all of the output');
    await page.keyboard.press('Enter');
    await sleep(700);
    console.log('     on the screen:', powershell('Get-Clipboard -Raw').trim().replace(/\s*\r?\n/g, '\n     | ').slice(0, 1500));
  }
  await shot('07-real-keys');
  press(p.pid, '%w');
  await confirm();
  ok('Alt+W closes it', await until(async () => (await heads()) === before, 6000));
  press(p.pid, '%x');
  ok('Alt+X opens the command palette', await until(() => page.getByRole('dialog', { name: 'Command palette' }).count(), 4000));
  press(p.pid, '{ESC}');
  press(p.pid, '^4');
  ok('Ctrl+4 opens a workspace', await until(async () => (await page.locator('.space').count()) === 2, 4000));
  press(p.pid, '^4');
  await until(async () => (await page.locator('.space').count()) === 3, 4000);
  await page.locator('.space').last().getByRole('button', { name: /^Close/ }).click();
  ok('a workspace closes', await until(async () => (await page.locator('.space').count()) === 2, 4000));
  press(p.pid, '%1');
  await sleep(500);
  ok('the program still runs', p.alive());

  ok('nothing was connected to', outside() === '', outside());

  // Looks and settings.
  await page.keyboard.press('Control+,');
  const d = page.getByRole('dialog', { name: 'Settings' });
  await d.waitFor();
  for (const n of ['Terminal', 'Mouse and paste', 'Connections', 'Shortcuts', 'Logs', 'Passwords', 'Logins', 'SSH keys', 'Known hosts', 'Triggers', 'Snippets']) {
    await d.getByRole('button', { name: n, exact: true }).first().click();
    await sleep(n === 'Passwords' ? 1200 : 250);
    await shot(`10-settings-${n.toLowerCase().replaceAll(' ', '-')}`);
    if (n === 'Passwords') ok('the credential store works', /works/i.test(await d.innerText()), (await d.innerText()).slice(0, 600));
  }
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Light', exact: true }).click();
  await sleep(400);
  await shot('11-light');
  screen('12-screen-light');
  await page.getByRole('button', { name: 'Dark', exact: true }).click();

  // Closing the workspace with everything in it, then the window.
  await page.locator('.space').first().getByRole('button', { name: /^Close/ }).click();
  await confirm();
  await sleep(1500);
  ok('the program runs after closing a workspace full of shells', p.alive(), `it ended with ${p.exitCode}`);
  await shot('13-empty');

  // Each file server starts with nothing but its button, also with several networks.
  await page.getByRole('navigation', { name: 'Tools' }).getByRole('button', { name: 'Servers' }).click();
  const pane = page.getByRole('complementary', { name: 'Servers' });
  for (const n of ['TFTP', 'FTP', 'SCP and SFTP', 'HTTP', 'Syslog']) {
    const s = pane.getByRole('region', { name: n, exact: true });
    await s.getByRole('button', { name: /^Start/ }).click();
    const go = s.getByRole('button', { name: 'Start', exact: true });
    await go.waitFor();
    const where = s.getByRole('combobox', { name: 'Listen on' });
    if (n === 'TFTP') {
      await where.click();
      console.log('     addresses:', (await page.getByRole('menu').innerText()).split('\n').filter(Boolean).join(' | '));
      await page.keyboard.press('Escape');
    }
    const on = await where.innerText();
    await go.click();
    const runs = await until(async () => (await s.getByRole('button', { name: 'Stop', exact: true }).count()) === 1, 5000);
    const why = runs ? '' : await s.getByRole('alert').innerText().catch(() => 'and it says nothing');
    ok(`${n} starts on ${on}`, runs || /in use|does not give port/.test(why), why);
    if (why) console.log('     it says:', why);
    if (n === 'HTTP' && runs) {
      fs.writeFileSync(path.join(dir, 'shared', 'image.bin'), 'it works');
      const got = await fetch(`http://${on.split(',')[0]}:8080/image.bin`).then((r) => r.text(), (e) => e.message);
      ok('a file comes from it', got === 'it works', got);
    }
  }
  await shot('13-servers');
  const stop = pane.getByRole('button', { name: 'Stop', exact: true });
  while (await stop.count()) {
    await stop.first().click();
    await sleep(400);
  }
  powershell(`(Get-Process -Id ${p.pid}).CloseMainWindow()`);
  ok('the window closes', await until(() => !p.alive(), 15000));
  ok('without an error', p.exitCode === 0, `code ${p.exitCode}`);
  await browser.close().catch(() => {});

  // Restart against the same bundled runtime and explicit test profile.
  await sleep(1500);
  ({ p, page, browser } = await start());
  await page.waitForSelector('.launch, .xterm', { timeout: 60000 });
  await sleep(800);
  ok('no crash is reported at the next start', !(await page.getByText('ended on its own').count()));
  ok('no crash report', !fs.readdirSync(dir).some((f) => /^crash-/.test(f)));
  await shot('14-second-start');
  const used = powershell(`(Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq ${p.pid} -and $_.Name -eq 'msedgewebview2.exe' }).ExecutablePath`);
  ok('the web view next to the program is used', used.toLowerCase().startsWith(own.toLowerCase()), used);
} catch (e) {
  ok('the test runs to its end', false, `${e.message}, the program ${p.alive() ? 'runs' : `ended with ${p.exitCode}`}`);
  await shot('99-failed').catch(() => {});
  screen('99-screen');
}
for (const f of fs.readdirSync(dir).filter((f) => /^crash/.test(f))) {
  const text = fs.readFileSync(file(f), 'utf8');
  if (text) console.log(`${f}:\n${text.slice(0, 6000)}`);
}
await browser?.close().catch(() => {});
if (p.alive()) p.kill();
console.log(bad ? `${bad} failed` : 'all passed');
process.exit(bad ? 1 : 0);
