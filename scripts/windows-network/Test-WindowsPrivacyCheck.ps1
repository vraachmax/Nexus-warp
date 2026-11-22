$ErrorActionPreference = 'Stop'
$here=$PSScriptRoot
$path=Join-Path $here 'NEXUS-Privacy-Check.ps1'
$src=[System.IO.File]::ReadAllText($path)
foreach($needle in @('Find-NetRoute','Get-DnsClientServerAddress','Get-NetRoute','Resolve-DnsName','if($consent -ne', 'curl.exe','Read-Host')) {
    if(-not $src.Contains($needle)){throw "Missing required diagnostic: $needle"}
}
if($src -match '(?im)^\s*(Set-NetRoute|New-NetRoute|Remove-NetRoute|Set-DnsClientServerAddress|netsh|Disable-NetAdapter|Set-NetFirewallRule|Remove-Item)\b'){
    throw 'Potentially mutating Windows command detected.'
}
& $path -SelfTest
if($LASTEXITCODE -ne 0){throw 'Synthetic privacy test failed'}
& $path -SnapshotTest
if($LASTEXITCODE -ne 0){throw 'Local Windows snapshot test failed'}
Write-Host 'PASS: synthetic VPN-on/off analysis and local Windows route/DNS smoke tests.'
Write-Host 'NOT TESTED: Sota/Amnezia, full DNS packet egress, genuine kill switch, real IPv6 packets.'
