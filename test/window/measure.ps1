# Starts the program that people get and writes down what it costs, and whom its
# web view talks to: measure.ps1 <GigaPuTTY.exe> [-Quiet]
# With -Quiet it fails when the web view has contacted anything at all.
param([string]$Exe, [int]$Seconds = 60, [switch]$Quiet)
$ErrorActionPreference = 'Stop'
$dir = Join-Path ([IO.Path]::GetTempPath()) ('gp-' + [Guid]::NewGuid())
New-Item -ItemType Directory $dir | Out-Null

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

Clear-DnsClientCache
$before = @{}
Get-DnsClientCache -ErrorAction SilentlyContinue | ForEach-Object { $before[$_.Entry] = 1 }
$p = Start-Window
"first start: window after $started ms"
$seen = @{}
$names = @{}
$end = (Get-Date).AddSeconds($Seconds)
$ids = Get-Family $p
$next = Get-Date
while ((Get-Date) -lt $end) {
  if ((Get-Date) -gt $next) { $ids = Get-Family $p; $next = (Get-Date).AddSeconds(2) }
  Get-NetTCPConnection -ErrorAction SilentlyContinue | Where-Object { $ids -contains $_.OwningProcess -and $_.State -ne 'Listen' -and $_.RemoteAddress -notmatch '^(127\.|::1$|0\.0\.0\.0|::$)' } | ForEach-Object { $seen["$($_.RemoteAddress):$($_.RemotePort)"] = 1 }
  Get-DnsClientCache -ErrorAction SilentlyContinue | Where-Object { -not $before[$_.Entry] } | ForEach-Object { $names["$($_.Entry) $($_.Data)"] = 1 }
  Start-Sleep -Milliseconds 150
}
"connections of the program and its web view: $($seen.Count)"
$seen.Keys | Sort-Object | ForEach-Object { "  $_" }
"names looked up on this computer meanwhile, by anything: $($names.Count)"
$names.Keys | Sort-Object | ForEach-Object { "  $_" }

$ids = Get-Family $p
$a = Get-Processor $ids; Start-Sleep 20; $b = Get-Processor $ids
"processor time in 20 s with nothing to do: $([math]::Round(($b - $a) * 1000)) ms"
Get-Process -Id $ids -ErrorAction SilentlyContinue | ForEach-Object { '  {0,-16} {1,6:n0} MB of its own, {2,6:n0} MB in memory' -f $_.ProcessName, ($_.PrivateMemorySize64 / 1MB), ($_.WorkingSet64 / 1MB) }
$all = Get-Process -Id $ids -ErrorAction SilentlyContinue | Measure-Object PrivateMemorySize64 -Sum
"memory: $([math]::Round($all.Sum / 1MB)) MB in $($all.Count) processes"

$p.CloseMainWindow() | Out-Null
if (-not $p.WaitForExit(15000)) { $p.Kill() }
Start-Sleep 3
$files = Get-ChildItem (Join-Path $dir 'webview') -Recurse -File -Force -ErrorAction SilentlyContinue
"folder of the web view: $([math]::Round(($files | Measure-Object Length -Sum).Sum / 1MB, 1)) MB in $($files.Count) files"
$files | Group-Object { ($_.FullName.Substring($dir.Length + 9) -split '\\' | Select-Object -First 3) -join '\' } | ForEach-Object { [pscustomobject]@{ Name = $_.Name; KB = [math]::Round(($_.Group | Measure-Object Length -Sum).Sum / 1KB) } } | Sort-Object KB -Descending | Select-Object -First 14 | ForEach-Object { '  {0,8:n0} KB  {1}' -f $_.KB, $_.Name }
$p = Start-Window
"next start: window after $started ms"
Start-Sleep 5
$p.CloseMainWindow() | Out-Null
if (-not $p.WaitForExit(15000)) { $p.Kill() }
if ($Quiet -and $seen.Count) { Write-Error 'the web view has contacted something' }
