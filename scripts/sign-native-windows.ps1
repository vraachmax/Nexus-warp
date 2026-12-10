param(
 [Parameter(Mandatory=$true)][string]$PortableZip,
 [Parameter(Mandatory=$true)][string]$OutputDir,
 [Parameter(Mandatory=$true)][ValidatePattern('^[a-fA-F0-9]{40}$')][string]$Thumbprint,
 [ValidatePattern('^https?://[a-zA-Z0-9./:_-]+$')][string]$TimestampUrl='http://timestamp.digicert.com',
 [switch]$TestOnly
)
$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
$source=(Resolve-Path -LiteralPath $PortableZip).Path
$dest=[IO.Path]::GetFullPath($OutputDir)
if (Test-Path $dest) { throw 'Output directory must not already exist' }
$cert=Get-Item -LiteralPath "Cert:\CurrentUser\My\$Thumbprint"
if (!$cert.HasPrivateKey -or $cert.NotAfter -le (Get-Date)) { throw 'Signing key unavailable or expired' }
if (!$TestOnly -and $cert.Subject -eq $cert.Issuer) { throw 'Self-signed certificate not allowed for production' }
$x86=[Environment]::GetEnvironmentVariable('ProgramFiles(x86)')
$signTool=Get-ChildItem -Path "$x86\Windows Kits\10\bin\*\x64\signtool.exe" -ErrorAction Stop | Sort-Object FullName -Descending | Select-Object -First 1 -ExpandProperty FullName
if (!$signTool) { throw 'Windows SDK SignTool not installed' }
$nsis=Join-Path $x86 'NSIS\makensis.exe'
if (!(Test-Path $nsis)) { throw 'NSIS not installed' }
$stage=Join-Path $env:TEMP ('nexus-sign-'+[Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
try {
 $bundle=Join-Path $stage 'bundle'
 Expand-Archive -LiteralPath $source -DestinationPath $bundle
 $owned=@('NEXUS-Desktop.exe','NEXUS-Connect.exe','NexusWfpGuard.exe')
 $external=@('xray.exe','mihomo.exe','wintun.dll')
 $before=@{}
 foreach ($name in $external) { $before[$name]=(Get-FileHash (Join-Path $bundle "native\$name") -Algorithm SHA256).Hash }
 $signArgs=@('sign','/sha1',$Thumbprint,'/s','My','/fd','SHA256','/d','NEXUS Native')
 if (!$TestOnly) { $signArgs+=@('/tr',$TimestampUrl,'/td','SHA256') }
 function Assert-Signed([string]$Path) {
  & $signTool verify /pa /all $Path
  if ($LASTEXITCODE -ne 0) { throw "Authenticode verification failed: $Path" }
  $s=Get-AuthenticodeSignature -LiteralPath $Path
  if ($s.Status -ne 'Valid' -or $s.SignerCertificate.Thumbprint -ne $Thumbprint) { throw "Unexpected signer: $Path" }
  if (!$TestOnly -and !$s.TimeStamperCertificate) { throw "Missing timestamp: $Path" }
 }
 foreach ($name in $owned) {
  $path=Join-Path $bundle "native\$name"
  & $signTool @signArgs $path
  if ($LASTEXITCODE -ne 0) { throw "Signing failed: $name" }
  Assert-Signed $path
 }
 # NSIS calls this local command for uninstaller and final installer.
 # No private key, password, token or PFX in the build directory.
 $command='"'+$signTool+'" sign /sha1 '+$Thumbprint+' /s My /fd SHA256 /d "NEXUS Native"'
 if (!$TestOnly) { $command+=' /tr "'+$TimestampUrl+'" /td SHA256' }
 [IO.File]::WriteAllLines((Join-Path $stage 'nexus-sign.cmd'),[string[]]@('@echo off',($command+' "%~1"'),'exit /b %errorlevel%'))
 Copy-Item (Join-Path $root 'packaging\native-installer.nsi') $stage
 New-Item -ItemType Directory -Path (Join-Path $stage 'native-brand') | Out-Null
 Copy-Item (Join-Path $root 'packaging\native-brand\*.bmp') (Join-Path $stage 'native-brand')
 Push-Location $root
 $previousArch = $env:GOARCH
 try {
  $env:GOARCH = 'amd64'
  go build -trimpath -ldflags '-s -w -H=windowsgui' -o (Join-Path $stage 'NexusInstallerLaunch.exe') ./packaging/native-launch
  if ($LASTEXITCODE -ne 0) { throw 'Installer handoff build failed' }
 } finally {
  $env:GOARCH = $previousArch
  Pop-Location
 }
 Push-Location $stage
 try {
  & $nsis /DNEXUS_SIGN /V2 native-installer.nsi
  if ($LASTEXITCODE -ne 0) { throw 'Signed NSIS build failed' }
 } finally { Pop-Location }
 $setup=Join-Path $stage 'NEXUS-Native-Setup-x64.exe'
 Assert-Signed $setup
 foreach ($name in $external) {
  if ((Get-FileHash (Join-Path $bundle "native\$name") -Algorithm SHA256).Hash -ne $before[$name]) { throw "Third-party binary modified: $name" }
 }
 New-Item -ItemType Directory -Path $dest | Out-Null
 $suffix=if ($TestOnly) {'-TEST-SIGNED'} else {'-SIGNED'}
 $setupName="NEXUS-Native-Setup-x64$suffix.exe"
 $zipName="NEXUS-Native-Windows-x64$suffix.zip"
 Copy-Item $setup (Join-Path $dest $setupName)
 Add-Type -AssemblyName System.IO.Compression.FileSystem
 [IO.Compression.ZipFile]::CreateFromDirectory($bundle,(Join-Path $dest $zipName))
 $lines=foreach ($name in @($setupName,$zipName)) {
  ((Get-FileHash (Join-Path $dest $name) -Algorithm SHA256).Hash.ToLowerInvariant()+'  '+$name)
 }
 [IO.File]::WriteAllLines((Join-Path $dest 'SHA256SUMS.txt'),[string[]]$lines)
 Write-Host 'PASS: Authenticode installer and NEXUS EXEs verified; external hashes unchanged'
} finally { Remove-Item -LiteralPath $stage -Recurse -Force }
