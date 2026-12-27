# Measure two cold launches of the packaged native window and sample sockets.
# -Quiet fails for observed non-loopback TCP connections in the process family.
param([string]$Exe, [int]$Seconds = 60, [switch]$Quiet)
$ErrorActionPreference = 'Stop'
$dir = Join-Path ([IO.Path]::GetTempPath()) ('gp-' + [Guid]::NewGuid())
New-Item -ItemType Directory $dir | Out-Null
New-Item -ItemType File (Join-Path $dir '.profile-unprotected') | Out-Null

function Start-Window {
  $clock = [Diagnostics.Stopwatch]::StartNew()
  $p = Start-Process $Exe -ArgumentList '-dir', "`"$dir`"" -PassThru
  while ($clock.ElapsedMilliseconds -lt 60000) {
    $p.Refresh()
    if ($p.HasExited) { throw "it ended with $($p.ExitCode)" }
    if ($p.MainWindowHandle -ne 0) { break }
    Start-Sleep -Milliseconds 20
  }
  $script:started = $clock.ElapsedMilliseconds
  $keyboard = New-Object -ComObject WScript.Shell
  Start-Sleep -Seconds 2
  if (-not $keyboard.AppActivate($p.Id)) { throw 'Cannot select the user' }
  $keyboard.SendKeys('{ENTER}')
  Start-Sleep -Seconds 3
  if (-not (Test-Path (Join-Path $dir 'profile.key'))) { throw 'Profile is not encrypted' }
  $p
}
# The program and everything it started.
function Get-Family($p) {
  $all = Get-CimInstance Win32_Process -Property ProcessId, ParentProcessId, Name
  $ids = @($p.Id)
  do { $n = $ids.Count; $ids += @($all | Where-Object { $ids -contains $_.ParentProcessId -and $ids -notcontains $_.ProcessId } | ForEach-Object { [int]$_.ProcessId }) } while ($ids.Count -gt $n)
  $ids
}
function Get-Processor($ids) { (Get-Process -Id $ids -ErrorAction SilentlyContinue | Measure-Object CPU -Sum).Sum }

$p = Start-Window
"first start: window after $started ms"
$seen = @{}
$udp = @{}
$end = (Get-Date).AddSeconds($Seconds)
$ids = Get-Family $p
$next = Get-Date
while ((Get-Date) -lt $end) {
  if ((Get-Date) -gt $next) { $ids = Get-Family $p; $next = (Get-Date).AddSeconds(2) }
  Get-NetTCPConnection -ErrorAction SilentlyContinue | Where-Object { $ids -contains $_.OwningProcess -and $_.State -ne 'Listen' -and $_.RemoteAddress -notmatch '^(127\.|::1$|0\.0\.0\.0|::$)' } | ForEach-Object { $seen["$($_.RemoteAddress):$($_.RemotePort)"] = 1 }
  Get-NetUDPEndpoint -ErrorAction SilentlyContinue | Where-Object { $ids -contains $_.OwningProcess } | ForEach-Object { $udp["$($_.OwningProcess):$($_.LocalPort)"] = 1 }
  Start-Sleep -Milliseconds 150
}
"connections of the program: $($seen.Count)"
"UDP bindings of the program (bindings alone do not establish outbound activity): $($udp.Count)"

$ids = Get-Family $p
$a = Get-Processor $ids; Start-Sleep 20; $b = Get-Processor $ids
"processor time in 20 s with nothing to do: $([math]::Round(($b - $a) * 1000)) ms"
Get-Process -Id $ids -ErrorAction SilentlyContinue | ForEach-Object { '  {0,-16} {1,6:n0} MB of its own, {2,6:n0} MB in memory' -f $_.ProcessName, ($_.PrivateMemorySize64 / 1MB), ($_.WorkingSet64 / 1MB) }
$all = Get-Process -Id $ids -ErrorAction SilentlyContinue | Measure-Object PrivateMemorySize64 -Sum
"memory: $([math]::Round($all.Sum / 1MB)) MB in $($all.Count) processes"

$p.CloseMainWindow() | Out-Null
if (-not $p.WaitForExit(15000)) { $p.Kill() }
Start-Sleep 3
if (Test-Path (Join-Path $dir 'webview')) { throw 'Unexpected browser profile' }
$p = Start-Window
"next start: window after $started ms"
Start-Sleep 5
$p.CloseMainWindow() | Out-Null
if (-not $p.WaitForExit(15000)) { $p.Kill() }
if ($Quiet -and $seen.Count) { Write-Error 'Observed a non-loopback TCP connection in the application process tree' }
