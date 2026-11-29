param([Parameter(Mandatory=$true)][string]$PortableZip)
$ErrorActionPreference='Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') { throw 'Disposable GitHub-hosted CI only' }
$cert=New-SelfSignedCertificate -Type CodeSigningCert -Subject 'CN=NEXUS CI TEST ONLY' -CertStoreLocation 'Cert:\CurrentUser\My' -KeyExportPolicy NonExportable -HashAlgorithm SHA256 -NotAfter (Get-Date).AddDays(2)
$id=$cert.Thumbprint
$out=Join-Path $env:RUNNER_TEMP ('nexus-signed-'+[Guid]::NewGuid().ToString('N'))
$cer=Join-Path $env:RUNNER_TEMP "nexus-$id.cer"
try {
 Export-Certificate -Cert $cert -FilePath $cer | Out-Null
 Import-Certificate -FilePath $cer -CertStoreLocation 'Cert:\CurrentUser\Root' | Out-Null
 & (Join-Path $PSScriptRoot '..\sign-native-windows.ps1') -PortableZip $PortableZip -OutputDir $out -Thumbprint $id -TestOnly
 $installer=Join-Path $out 'NEXUS-Native-Setup-x64-TEST-SIGNED.exe'
 $installDir=Join-Path $env:ProgramFiles 'NEXUS Native'
 try {
  $p=Start-Process -FilePath $installer -ArgumentList '/S' -Wait -PassThru
  if ($p.ExitCode -ne 0) { throw 'Signed installer failed' }
  foreach ($name in @('native\NEXUS-Connect.exe','native\NEXUS-Desktop.exe','Uninstall.exe')) {
   $s=Get-AuthenticodeSignature -LiteralPath (Join-Path $installDir $name)
   if ($s.Status -ne 'Valid' -or $s.SignerCertificate.Thumbprint -ne $id) { throw "Invalid installed signature: $name" }
  }
  Write-Host 'PASS: installed controller, GUI and uninstaller verified'
 } finally {
  $uninstaller=Join-Path $installDir 'Uninstall.exe'
  if (Test-Path $uninstaller) {
   $p=Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
   if ($p.ExitCode -ne 0) { throw 'Signed uninstall failed' }
  }
 }
} finally {
 Remove-Item -LiteralPath "Cert:\CurrentUser\Root\$id" -ErrorAction SilentlyContinue
 Remove-Item -LiteralPath "Cert:\CurrentUser\My\$id" -ErrorAction SilentlyContinue
 Remove-Item -LiteralPath $cer -Force -ErrorAction SilentlyContinue
 Remove-Item -LiteralPath $out -Recurse -Force -ErrorAction SilentlyContinue
}
