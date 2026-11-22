$ErrorActionPreference='Stop'
$scriptFile=Join-Path $PSScriptRoot 'NEXUS-DNS-Observer.ps1'
$src=[System.IO.File]::ReadAllText($scriptFile)
foreach($needle in @('Test-Idle','Test-NoFilters','Get-CountRows','--counters-only','--comp nics','filter add NEXUS_DNS53 -p 53','if($consent -ne')){
 if(-not $src.Contains($needle)){throw ('Missing gate: '+$needle)}
}
if($src -match '(?im)^\s*(Set-NetRoute|Set-DnsClientServerAddress|Disable-NetAdapter|Set-NetFirewallRule|Remove-NetRoute|netsh)\b'){throw 'Unexpected system mutation'}
& $scriptFile -SelfTest
if($LASTEXITCODE -ne 0){throw 'Synthetic check failed'}
& $scriptFile -SmokeTest
if($LASTEXITCODE -ne 0){throw 'Windows read-only smoke check failed'}
Write-Host 'PASS: mock PktMon state/parsing and Windows route queries'
Write-Host 'NOT TESTED: real PktMon privileges or Sota DNS egress'
