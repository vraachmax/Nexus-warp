# Runs INSIDE Windows Sandbox. Synthetic files and an offline fake MCP only.
$ErrorActionPreference = 'Stop'
$failed = $false
function Report([string]$name, [bool]$ok) {
    if ($ok) { Write-Host ("PASS " + $name) -ForegroundColor Green }
    else { Write-Host ("FAIL " + $name) -ForegroundColor Red; $script:failed = $true }
}
Write-Host '======================================================='
Write-Host 'NEXUS PROTECTED AI WORKSPACE — OFFLINE SANDBOX PILOT'
Write-Host 'This is a MOCK test. No real Claude, no VPN, no real user files.'
Write-Host '======================================================='
$mount = 'C:\NexusPilot'
$proj = Join-Path $env:TEMP 'NEXUS-Guest-Project'
try {
    [void](New-Item -ItemType Directory -Force -Path $proj)
    $file = Join-Path $proj 'sample.txt'
    [System.IO.File]::WriteAllText($file, 'NEXUS_FAKE_PROJECT_CONTENT_ONLY')
    Report 'create and read/write inside guest project' ([System.IO.File]::ReadAllText($file) -eq 'NEXUS_FAKE_PROJECT_CONTENT_ONLY')
} catch { Report 'create and read/write inside guest project' $false }
try {
    $hostOnly = [System.IO.File]::ReadAllText((Join-Path $mount 'host-only-path.txt')).Trim()
    Report 'fake host-only sentinel is NOT visible inside sandbox' (-not (Test-Path -LiteralPath $hostOnly))
} catch { Report 'fake host-only sentinel is NOT visible inside sandbox' $false }
try {
    $testOutput = Join-Path $mount 'SHOULD_NOT_BE_WRITABLE.txt'
    [System.IO.File]::WriteAllText($testOutput, 'TEST')
    Report 'host staging mount is read-only' $false
} catch { Report 'host staging mount is read-only' $true }
try {
    $mcp = Join-Path $mount 'guest-mcp-mock.ps1'
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $mcp -Workspace $proj -Requested (Join-Path $proj 'sample.txt')
    Report 'mock MCP can access allowed project' ($LASTEXITCODE -eq 0)
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $mcp -Workspace $proj -Requested $hostOnly
    Report 'mock MCP denies outside-project path' ($LASTEXITCODE -eq 42)
} catch { Report 'mock MCP policy checks' $false }
Write-Host ''
Write-Host 'Network policy in the .wsb file: Disabled. No outside probes performed.'
Write-Host 'NOTE: mock MCP allowlist does NOT substitute for full OS isolation testing.'
Write-Host 'NOTE: closing Windows Sandbox discards guest changes.'
if ($failed) { Write-Host 'RESULT: FAIL / investigate before claiming protection.' -ForegroundColor Red }
else { Write-Host 'RESULT: preliminary sandbox demo passed; real Claude E2E remains pending.' -ForegroundColor Green }
[void](Read-Host 'Press Enter to close this guest test console')
if ($failed) { exit 1 }
