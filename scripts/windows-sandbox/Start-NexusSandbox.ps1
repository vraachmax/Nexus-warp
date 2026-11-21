# NEXUS Windows Sandbox pilot launcher. Never elevates or changes VPN/system settings.
# This is an experimental OFFLINE mock-agent test, not Claude Code or full host protection.
[CmdletBinding()]
param([switch]$PrepareOnly)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT') { throw 'This pilot is for Windows only.' }

$edition = (Get-CimInstance -ClassName Win32_OperatingSystem).Caption
if (-not $PrepareOnly) {
    if ($edition -notmatch '\b(Pro|Professional|Enterprise|Education)\b') {
        throw "Windows Sandbox requires a supported edition; detected: $edition"
    }
    try {
        $feature = Get-WindowsOptionalFeature -Online -FeatureName 'Containers-DisposableClientVM' -ErrorAction Stop
        if ($feature.State -ne 'Enabled') {
            throw 'Windows Sandbox is not enabled. Run optionalfeatures.exe, select Windows Sandbox, then reboot.'
        }
    } catch {
        if ($_.Exception.Message -match 'Windows Sandbox is not enabled') { throw }
        Write-Warning 'Cannot verify the optional feature without elevation; attempting to open the .wsb using Windows association.'
    }
}

$root = Join-Path $env:LOCALAPPDATA 'NEXUS\SandboxPilot'
$stage = Join-Path $root 'stage'
$hostOnly = Join-Path $root 'host-only'
[void](New-Item -ItemType Directory -Force -Path $stage)
[void](New-Item -ItemType Directory -Force -Path $hostOnly)

# This sentinel is synthetic data created by NEXUS, not a real secret.
$hostOnlyFile = Join-Path $hostOnly 'fake-secret.txt'
[System.IO.File]::WriteAllText($hostOnlyFile, 'NEXUS_FAKE_HOST_ONLY_DATA_NOT_A_SECRET')
[System.IO.File]::WriteAllText((Join-Path $stage 'host-only-path.txt'), $hostOnlyFile)
foreach ($name in @('guest-mock-agent.ps1', 'guest-mcp-mock.ps1')) {
    $source = Join-Path $PSScriptRoot $name
    if (-not (Test-Path -LiteralPath $source -PathType Leaf)) { throw "Missing bundled file: $name" }
    Copy-Item -LiteralPath $source -Destination (Join-Path $stage $name) -Force
}

# A single read-only mapping, with no user project/drive or Windows credential store.
$escapedStage = [System.Security.SecurityElement]::Escape($stage)
$wsbText = @'
<Configuration>
  <vGPU>Disable</vGPU>
  <Networking>Disable</Networking>
  <AudioInput>Disable</AudioInput>
  <VideoInput>Disable</VideoInput>
  <ProtectedClient>Enable</ProtectedClient>
  <PrinterRedirection>Disable</PrinterRedirection>
  <ClipboardRedirection>Disable</ClipboardRedirection>
  <MappedFolders>
    <MappedFolder>
      <HostFolder>__STAGE__</HostFolder>
      <SandboxFolder>C:\NexusPilot</SandboxFolder>
      <ReadOnly>true</ReadOnly>
    </MappedFolder>
  </MappedFolders>
  <LogonCommand>
    <Command>powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\NexusPilot\guest-mock-agent.ps1</Command>
  </LogonCommand>
</Configuration>
'@
$wsbText = $wsbText.Replace('__STAGE__', $escapedStage)
$wsbFile = Join-Path $stage 'NEXUS-Offline-Pilot.wsb'
[System.IO.File]::WriteAllText($wsbFile, $wsbText, (New-Object System.Text.UTF8Encoding($false)))
Write-Host "NEXUS Sandbox Pilot prepared. Windows edition: $edition"
Write-Host 'Networking, clipboard, audio/video, printer and vGPU redirection: DISABLED'
Write-Host 'Only a tiny synthetic staging directory is mapped READ-ONLY.'
Write-Host 'Host-only synthetic sentinel is outside the mapped directory.'
Write-Host ("Sandbox config: " + $wsbFile)
if ($PrepareOnly) {
    Write-Host 'PREPARE_ONLY_PASS: no sandbox launched and no system settings changed.'
    return
}
Write-Host 'Launching Windows Sandbox. It runs a fake agent, NOT Claude or MCP.'
Start-Process -FilePath $wsbFile
