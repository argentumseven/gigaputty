# Windows CI exercises the actual packaged executable with no debugging port.
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$ArmExe)
$ErrorActionPreference = 'Stop'

function Assert-NativeBinary([string]$Path, [int]$Machine) {
    $dir = Split-Path -Parent $Path
    $bytes = [IO.File]::ReadAllBytes($Path)
    $offset = [BitConverter]::ToInt32($bytes, 0x3c)
    if ([BitConverter]::ToUInt16($bytes, $offset + 4) -ne $Machine) {
        throw "Unexpected processor type for $Path"
    }
    if (Test-Path (Join-Path $dir 'webview2')) { throw "Unexpected WebView2 directory in $dir" }
    $inventory = Get-Content -Raw (Join-Path $dir 'sbom.cdx.json') | ConvertFrom-Json
    if ($inventory.components.name -notcontains 'gioui.org' -or
        $inventory.components.name -match 'wailsapp|webview2|@xterm') {
        throw "Unexpected renderer dependencies in $dir"
    }
}
Assert-NativeBinary $Exe 0x8664
Assert-NativeBinary $ArmExe 0xaa64

$testProfile = Join-Path ([IO.Path]::GetTempPath()) ('gp-native-' + [Guid]::NewGuid())
New-Item -ItemType Directory $testProfile | Out-Null
New-Item -ItemType File (Join-Path $testProfile '.profile-unprotected') | Out-Null
$state = Join-Path $testProfile 'state.json'
# The file icon alone does not tell us whether Gio found the resource
# when registering the native window class. The live test runs on x64.
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class GigaPuTTYWindow {
    [DllImport("user32.dll", EntryPoint="GetClassLongPtrW")]
    public static extern IntPtr GetClassLongPtr(IntPtr hwnd, int index);
    [DllImport("user32.dll")]
    public static extern bool ShowWindow(IntPtr hwnd, int how);
    [DllImport("user32.dll")]
    public static extern bool IsIconic(IntPtr hwnd);
    [DllImport("user32.dll", EntryPoint="PostMessageW")]
    public static extern bool PostMessage(IntPtr hwnd, uint message, IntPtr w, IntPtr l);
}
'@
$keyboard = New-Object -ComObject WScript.Shell
$process = Start-Process -FilePath $Exe -ArgumentList '-dir', ('"' + $testProfile + '"') -PassThru
try {
    for ($i = 0; $i -lt 150; $i++) {
        $process.Refresh()
        if ($process.HasExited) { throw "Startup failed with $($process.ExitCode)" }
        if ($process.MainWindowHandle -ne 0 -and $keyboard.AppActivate($process.Id)) { break }
        Start-Sleep -Milliseconds 200
    }
    if ($i -ge 150) { throw 'Window failed to activate' }
    # GCLP_HICON is the class icon Windows uses for the title bar.
    if ([GigaPuTTYWindow]::GetClassLongPtr($process.MainWindowHandle, -14) -eq [IntPtr]::Zero) {
        throw 'The native window has no application icon'
    }
    Start-Sleep -Seconds 2
    $keyboard.SendKeys('{ENTER}')
    for ($i = 0; $i -lt 100; $i++) {
        if (Test-Path (Join-Path $testProfile 'profile.key')) { break }
        Start-Sleep -Milliseconds 150
    }
    if ($i -ge 100) { throw 'Failed to open an encrypted profile' }
    Start-Sleep -Seconds 2
    $before = if (Test-Path $state) { (Get-FileHash $state).Hash } else { '' }
    $keyboard.SendKeys('%s')
    for ($i = 0; $i -lt 100; $i++) {
        if ((Test-Path $state) -and ((Get-FileHash $state).Hash -ne $before) -and ((Get-Content -TotalCount 1 $state) -like "GigaPuTTY sealed file *")) { break }
        Start-Sleep -Milliseconds 150
    }
    if ($i -ge 100) { throw 'The native keyboard shortcut did not reach the profile' }
    $keyboard.SendKeys('%t')
    Start-Sleep -Seconds 4
    $children = Get-CimInstance Win32_Process -Filter "ParentProcessId=$($process.Id)"
    if (-not ($children.Name -match '^(cmd|powershell|pwsh|bash|wsl)\.exe$')) { throw 'A local shell did not start' }
    if ($children.Name -match 'webview|chrome') { throw 'Unexpected browser child process' }
    # With a shell open, the same window asks. Esc keeps it, and the shell too.
    $window = $process.MainWindowHandle
    $keyboard.SendKeys('%{F4}')
    Start-Sleep -Seconds 2
    $process.Refresh()
    if ($process.HasExited) { throw 'It closed with a shell open' }
    if ($process.MainWindowHandle -ne $window) { throw 'The window went away to ask' }
    # The same from the taskbar while it is minimized: it comes back to ask.
    $keyboard.SendKeys('{ESC}')
    [GigaPuTTYWindow]::ShowWindow($window, 6) | Out-Null
    Start-Sleep -Seconds 1
    if (-not [GigaPuTTYWindow]::IsIconic($window)) { throw 'The window was not minimized' }
    [GigaPuTTYWindow]::PostMessage($window, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    Start-Sleep -Seconds 2
    $process.Refresh()
    if ($process.HasExited) { throw 'It closed with a shell open while minimized' }
    if ([GigaPuTTYWindow]::IsIconic($window)) { throw 'Nobody can see the question' }
    if (-not $keyboard.AppActivate($process.Id)) { throw 'Window failed to activate again' }
    $keyboard.SendKeys('{ESC}')
    Start-Sleep -Seconds 1
    $keyboard.SendKeys('exit{ENTER}')
    Start-Sleep -Seconds 3
    $keyboard.SendKeys('%{F4}')
    if (-not $process.WaitForExit(15000) -or $process.ExitCode -ne 0) { throw 'Failed to exit cleanly' }
    if (-not (Test-Path (Join-Path $testProfile 'cache/font_index*'))) { throw 'The list of fonts is not in the profile' }
    foreach ($outside in $env:LOCALAPPDATA, $env:APPDATA) {
        if (Test-Path (Join-Path $outside 'gigaputty')) { throw "Something was written to $outside" }
    }
} finally {
    if (-not $process.HasExited) { $process.Kill($true) }
}
