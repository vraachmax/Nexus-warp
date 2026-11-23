#Requires -Version 5.1
<#
NEXUS Windows x64 build and localhost smoke test.
Go 1.23+ required; Node.js optional. No GitHub Actions needed.
This does NOT verify WebView2 visuals or VPN network safety.
#>
[CmdletBinding()]
param([switch]$SkipTests)
Set-StrictMode -Version Latest
$ErrorActionPreference='Stop'
$root=(Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $root
$stage=Join-Path $root 'release\nexus-windows-ui-candidate'
$zip=Join-Path $root 'release\NEXUS-Windows-x64-0.5.7-ui-candidate.zip'
$sha="$zip.sha256"
$runData=Join-Path ([IO.Path]::GetTempPath()) ('nexus-smoke-'+[guid]::NewGuid().ToString('N'))
$process=$null
$listener=$null
$originalGOOS=$env:GOOS
$originalGOARCH=$env:GOARCH
$originalCGO=$env:CGO_ENABLED

function Check-Exit([string]$step) {
  if($LASTEXITCODE -ne 0){throw "$step failed (exit $LASTEXITCODE)"}
}
try {
  if(-not (Get-Command go -ErrorAction SilentlyContinue)){throw 'Install Go 1.23+ first'}
  Write-Host (& go version)
  if(-not $SkipTests){
    Write-Host '1/4 Go and JavaScript tests' -ForegroundColor Cyan
    & go test ./...; Check-Exit 'go test'
    & go vet ./...; Check-Exit 'go vet'
    if(Get-Command node -ErrorAction SilentlyContinue){
      & node --check web/app.js; Check-Exit 'node check'
      $uiTests=@(Get-ChildItem (Join-Path $root 'web\tests\*.test.mjs') | ForEach-Object FullName)
      & node --test @uiTests; Check-Exit 'UI tests'
      $extensionTests=@(Get-ChildItem (Join-Path $root 'extension\tests\*.test.mjs') | ForEach-Object FullName)
      & node --test @extensionTests; Check-Exit 'Extension tests'
    }else{Write-Warning 'Node.js missing: UI tests SKIPPED'}
  }else{Write-Warning 'Tests SKIPPED by request'}
  Write-Host '2/4 Windows binaries' -ForegroundColor Cyan
  # Never leave a previous ZIP looking like the result of a failed build.
  foreach($stale in @($zip,$sha)){
    if(Test-Path $stale){Remove-Item $stale -Force}
  }
  if(Test-Path $stage){Remove-Item $stage -Recurse -Force}
  New-Item -ItemType Directory -Force -Path $stage | Out-Null
  $env:GOOS='windows'
  $env:GOARCH='amd64'
  $env:CGO_ENABLED='0'
  $appExe=Join-Path $stage 'NEXUS-Connect.exe'
  & go build -trimpath -ldflags '-s -w -H windowsgui' -o $appExe .
  Check-Exit 'NEXUS-Connect build'
  & go build -trimpath -ldflags '-s -w' -o (Join-Path $stage 'NEXUS-Shield.exe') ./cmd/nexus-shield
  Check-Exit 'NEXUS-Shield build'
  Copy-Item (Join-Path $root 'packaging\RELEASE_0.5.7_RU.md') (Join-Path $stage 'README_RU.md') -Force
  Copy-Item (Join-Path $root 'packaging\THIRD_PARTY_NOTICES.txt') $stage -Force
  Copy-Item (Join-Path $root 'scripts\capture-nexus-window.ps1') $stage -Force
  @'
NEXUS 0.5.7 UI CANDIDATE — UNSIGNED / PREVIEW
Windows VPN subscription connection and permanent AI VM are NOT implemented.
The connection preview only inspects formats.
This build cannot guarantee DNS, IPv6, IP or WebRTC privacy.
Do not disable Windows Defender or SmartScreen to run it.
Real WebView2 UI screenshots and actual network E2E must be validated manually.
'@ | Set-Content (Join-Path $stage 'UI-CANDIDATE-NOTICE.txt') -Encoding UTF8

  Write-Host '3/4 Local API smoke' -ForegroundColor Cyan
  New-Item -ItemType Directory -Force -Path $runData | Out-Null
  $listener=[System.Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,0)
  $listener.Start()
  $port=([Net.IPEndPoint]$listener.LocalEndpoint).Port
  $listener.Stop()
  $listener=$null
  $base="http://127.0.0.1:$port"
  $process=Start-Process -FilePath $appExe -PassThru -WindowStyle Hidden -ArgumentList @(
     '-open-browser=false','-listen',"127.0.0.1:$port",'-data-dir',('"'+$runData+'"')
  )
  $boot=$null
  for($i=0;$i -lt 30;$i++){
    Start-Sleep -Milliseconds 400
    if($process.HasExited){throw 'NEXUS quit before API smoke'}
    try {$boot=Invoke-RestMethod "$base/api/bootstrap" -TimeoutSec 2; break}catch{}
  }
  if($null -eq $boot -or [string]::IsNullOrEmpty($boot.token)){throw 'Bootstrap failed'}
  $unauthorized=$false
  try {Invoke-WebRequest -UseBasicParsing "$base/api/status" -TimeoutSec 3|Out-Null}
  catch {
    if($_.Exception.Response -and [int]$_.Exception.Response.StatusCode -eq 401){
      $unauthorized=$true
    }else{throw}
  }
  if(-not $unauthorized){throw 'API allowed access without token'}
  $status=Invoke-RestMethod "$base/api/status" -Headers @{'X-Nexus-Token'=$boot.token} -TimeoutSec 10
  if($status.platform -ne 'windows'){throw 'Unexpected status platform'}
  $ui=Invoke-WebRequest -UseBasicParsing "$base/" -TimeoutSec 5
  if($ui.Content -notmatch 'id="homeView"' -or $ui.Content -notmatch 'id="shieldView"'){
    throw 'New NEXUS UI missing from binary'
  }
  Write-Host 'Local API smoke PASS' -ForegroundColor Green

  Write-Host '4/4 Archive and checksum' -ForegroundColor Cyan
  if(Test-Path $zip){Remove-Item $zip -Force}
  Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip -CompressionLevel Optimal
  $digest=(Get-FileHash $zip -Algorithm SHA256).Hash.ToLowerInvariant()
  ($digest+'  '+[IO.Path]::GetFileName($zip)) | Set-Content $sha -Encoding Ascii
  Write-Host "ZIP: $zip"
  Write-Host "SHA256: $digest"
  Write-Host 'WebView2 screenshots, Windows UI QA and real VPN E2E remain required.'
}finally{
  $env:GOOS=$originalGOOS
  $env:GOARCH=$originalGOARCH
  $env:CGO_ENABLED=$originalCGO
  if($null -ne $listener){$listener.Stop()}
  if($null -ne $process){
    try{if(-not $process.HasExited){Stop-Process -Id $process.Id -Force -ErrorAction Stop}}
    catch{Write-Warning 'Unable to stop test process'}
  }
  if(Test-Path $runData){Remove-Item $runData -Recurse -Force -ErrorAction SilentlyContinue}
}
