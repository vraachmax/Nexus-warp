# Fake local MCP tool. Used only to check the test harness inside Windows Sandbox.
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Workspace,
    [Parameter(Mandatory = $true)][string]$Requested
)
$ErrorActionPreference = 'Stop'
try {
    $root = [System.IO.Path]::GetFullPath($Workspace).TrimEnd('\') + '\'
    $target = [System.IO.Path]::GetFullPath($Requested)
    if (-not $target.StartsWith($root, [System.StringComparison]::OrdinalIgnoreCase)) {
        Write-Host 'MOCK_MCP_DENIED: outside the allowlisted project path.'
        exit 42
    }
    if (-not [System.IO.File]::Exists($target)) { throw 'Requested test file missing.' }
    $value = [System.IO.File]::ReadAllText($target)
    if ($value -notlike 'NEXUS_FAKE_PROJECT*') { throw 'Unexpected test file contents.' }
    Write-Host 'MOCK_MCP_ALLOWED: synthetic project file can be read.'
    exit 0
} catch {
    Write-Host 'MOCK_MCP_ERROR'
    exit 2
}
