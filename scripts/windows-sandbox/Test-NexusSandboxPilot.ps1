# Static config regression on GitHub-hosted Windows. Does NOT start Windows Sandbox.
$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
& (Join-Path $here 'Start-NexusSandbox.ps1') -PrepareOnly
$stage = Join-Path $env:LOCALAPPDATA 'NEXUS\SandboxPilot\stage'
$xmlPath = Join-Path $stage 'NEXUS-Offline-Pilot.wsb'
[xml]$config = Get-Content -LiteralPath $xmlPath -Raw
if ($config.Configuration.Networking -ne 'Disable') { throw 'Networking not disabled' }
foreach ($name in @('vGPU', 'AudioInput', 'VideoInput','PrinterRedirection','ClipboardRedirection')) {
    if ($config.Configuration.$name -ne 'Disable') { throw "$name not disabled" }
}
if ($config.Configuration.ProtectedClient -ne 'Enable') { throw 'ProtectedClient is not enabled' }
$folder = @($config.Configuration.MappedFolders.MappedFolder)
if ($folder.Count -ne 1) { throw 'Expected exactly one mapped directory' }
if ($folder[0].ReadOnly -ne 'true') { throw 'Host staging mapping must be read-only' }
if ($folder[0].SandboxFolder -ne 'C:\NexusPilot') { throw 'Sandbox destination unexpected' }
if ([System.IO.Path]::GetFullPath($folder[0].HostFolder) -ne [System.IO.Path]::GetFullPath($stage)) { throw 'Unexpected mapped host folder' }
$expected = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\NexusPilot\guest-mock-agent.ps1'
if ($config.Configuration.LogonCommand.Command -ne $expected) { throw 'Unexpected guest logon command' }
if (-not (Test-Path -LiteralPath (Join-Path $stage 'guest-mock-agent.ps1'))) { throw 'Guest script missing' }
if (-not (Test-Path -LiteralPath (Join-Path $stage 'guest-mcp-mock.ps1'))) { throw 'Mock MCP script missing' }
$hostOnly = [System.IO.File]::ReadAllText((Join-Path $stage 'host-only-path.txt')).Trim()
if (-not (Test-Path -LiteralPath $hostOnly)) { throw 'Synthetic host-only sentinel missing' }
if ($hostOnly.StartsWith($stage, [System.StringComparison]::OrdinalIgnoreCase)) { throw 'Host-only sentinel accidentally mapped' }
Write-Host 'PASS: generated WSB is offline, read-only, and maps only synthetic test files.'
Write-Host 'NOT TESTED: running Windows Sandbox, OS boundary, VPN route, Claude and MCP.'
