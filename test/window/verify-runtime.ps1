# Check the extracted payload with the Windows trust store before launching it.
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][ValidateSet('x64','arm64')][string]$Arch)
$ErrorActionPreference = 'Stop'
$root = Join-Path (Split-Path -Parent $Exe) 'webview2'
foreach ($name in 'msedgewebview2.exe', 'msedge.dll', "EBWebView\$Arch\EmbeddedBrowserWebView.dll") {
  if (!(Test-Path -LiteralPath (Join-Path $root $name) -PathType Leaf)) {
    throw "Missing WebView2 file $name"
  }
}
$files = Get-ChildItem -LiteralPath $root -File -Recurse | Where-Object { $_.Extension -in '.exe', '.dll' }
foreach ($file in $files) {
  $signature = Get-AuthenticodeSignature -LiteralPath $file.FullName
  if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch '(^|,\s*)CN=Microsoft Corporation(,|$)') {
    throw "Unexpected signature on $file ($($signature.Status), $($signature.SignerCertificate.Subject))"
  }
}
"Verified Microsoft signatures on $($files.Count) WebView2 binaries for $Arch."
