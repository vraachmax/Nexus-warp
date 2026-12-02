param([Parameter(Mandatory=$true)][string]$PortableZip)
$ErrorActionPreference='Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') { throw 'Disposable GitHub-hosted CI only' }
$principal=New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Elevated disposable runner required' }
Write-Host 'Authenticode stage: create ephemeral non-exportable signing key'
$cert=New-SelfSignedCertificate -Type CodeSigningCert -Subject 'CN=NEXUS CI TEST ONLY' -CertStoreLocation 'Cert:\CurrentUser\My' -KeyExportPolicy NonExportable -HashAlgorithm SHA256 -NotAfter (Get-Date).AddDays(2)
$id=$cert.Thumbprint
$out=Join-Path $env:RUNNER_TEMP ('nexus-signed-'+[Guid]::NewGuid().ToString('N'))
$cer=Join-Path $env:RUNNER_TEMP "nexus-$id.cer"
try {
 Export-Certificate -Cert $cert -FilePath $cer | Out-Null
 # CurrentUser Root import can show an interactive security dialog.
 # Trust this exact ephemeral public certificate ONLY in the disposable
 # elevated runner machine store; never change user or production trust.
 Write-Host 'Authenticode stage: import ephemeral public certificate on disposable runner'
 $certutil=Join-Path $env:SystemRoot 'System32\certutil.exe'
 & $certutil -f -addstore Root $cer
 if ($LASTEXITCODE -ne 0) { throw 'Temporary test root import failed' }
 if (!(Test-Path -LiteralPath "Cert:\LocalMachine\Root\$id")) { throw 'Test root not present' }
 Write-Host 'Authenticode stage: sign and repackage'
 & (Join-Path $PSScriptRoot '..\sign-native-windows.ps1') -PortableZip $PortableZip -OutputDir $out -Thumbprint $id -TestOnly
 Write-Host 'Authenticode stage: install signed package'
 $installer=Join-Path $out 'NEXUS-Native-Setup-x64-TEST-SIGNED.exe'
 $installDir=Join-Path $env:ProgramFiles 'NEXUS Native'
 try {
  $p=Start-Process -FilePath $installer -ArgumentList '/S' -PassThru
  if (!$p.WaitForExit(120000)) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; throw 'Signed installer timed out' }
  if ($p.ExitCode -ne 0) { throw 'Signed installer failed' }
  foreach ($name in @('native\NEXUS-Connect.exe','native\NEXUS-Desktop.exe','Uninstall.exe')) {
   $s=Get-AuthenticodeSignature -LiteralPath (Join-Path $installDir $name)
   if ($s.Status -ne 'Valid' -or $s.SignerCertificate.Thumbprint -ne $id) { throw "Invalid installed signature: $name" }
  }
  Write-Host 'PASS: installed controller, GUI and uninstaller verified'
 } finally {
  $uninstaller=Join-Path $installDir 'Uninstall.exe'
  if (Test-Path $uninstaller) {
   Write-Host 'Authenticode stage: uninstall signed package'
   $p=Start-Process -FilePath $uninstaller -ArgumentList '/S' -PassThru
   if (!$p.WaitForExit(120000)) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; throw 'Signed uninstall timed out' }
   if ($p.ExitCode -ne 0) { throw 'Signed uninstall failed' }
  }
 }
} finally {
 Write-Host 'Authenticode stage: remove exact temporary trust anchor and key'
 Remove-Item -LiteralPath "Cert:\LocalMachine\Root\$id" -ErrorAction Stop
 Remove-Item -LiteralPath "Cert:\CurrentUser\My\$id" -ErrorAction SilentlyContinue
 Remove-Item -LiteralPath $cer -Force -ErrorAction SilentlyContinue
 Remove-Item -LiteralPath $out -Recurse -Force -ErrorAction SilentlyContinue
}
