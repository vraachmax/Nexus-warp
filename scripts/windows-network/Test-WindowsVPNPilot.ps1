$ErrorActionPreference='Stop'
$here = $PSScriptRoot
$source = [System.IO.File]::ReadAllText((Join-Path $here 'NEXUS-VPN-Check.ps1'))
if ($source -notmatch '\[switch\]\$SelfTest') { throw 'Self-test entrypoint is missing' }
if ($source -notmatch 'Invoke-RestMethod') { throw 'Explicit external probe is missing' }
if ($source -notmatch 'if \(\$agree -ne .9.\)') { throw 'Optional network confirmation missing' }
if ($source -match '(?im)^\s*(Set-NetRoute|Set-DnsClientServerAddress|New-NetRoute|Remove-NetRoute|Start-Process|Remove-Item|Set-NetIPInterface)\b') { throw 'Unexpected mutating command' }
& (Join-Path $here 'NEXUS-VPN-Check.ps1') -SelfTest
if ($LASTEXITCODE -ne 0) { throw 'Synthetic comparison failed' }
& (Join-Path $here 'NEXUS-VPN-Check.ps1') -SnapshotTest
if ($LASTEXITCODE -ne 0) { throw 'Windows local API snapshot smoke test failed' }
Write-Host 'PASS: default pilot is read-only; synthetic comparison works; network opt-in is explicit.'
Write-Host 'NOT TESTED: Sota/Amnezia on a real user PC, DNS leaks, split-tunnel policy or Internet egress.'
