param(
    [Parameter(Mandatory=$true)][string]$Installer,
    [Parameter(Mandatory=$true)][string]$FixtureController
)
$ErrorActionPreference = 'Stop'
function Get-Sha256([string]$Path) {
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $sha = [System.Security.Cryptography.SHA256]::Create()
        try {
            return [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '')
        } finally { $sha.Dispose() }
    } finally { $stream.Dispose() }
}
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    -not $env:NEXUS_UI_FIXTURE_STATE -or -not $env:NEXUS_UI_TEST_STAGE) {
    throw 'UI traffic fixture requires a disposable GitHub-hosted Windows runner'
}
$install = Join-Path $env:ProgramFiles 'NEXUS Native'
$native = Join-Path $install 'native'
$uninstaller = Join-Path $install 'Uninstall.exe'
$service = 'NexusNativeController'
if ((Test-Path -LiteralPath $install) -or (Get-Service -Name $service -ErrorAction SilentlyContinue)) {
    throw 'Refusing to use a pre-existing NEXUS installation'
}
$fixture = (Resolve-Path -LiteralPath $FixtureController).Path
$installerPath = (Resolve-Path -LiteralPath $Installer).Path
try {
    $setup = Start-Process -FilePath $installerPath -ArgumentList '/S' -Wait -PassThru
    if ($setup.ExitCode -ne 0) { throw "Windows fixture installer exit $($setup.ExitCode)" }
    $installedService = Get-Service -Name $service
    if ($installedService.Status -ne 'Running') { throw 'Installed SCM service did not start' }
    foreach ($name in @('NEXUS-Desktop.exe', 'xray.exe', 'wintun.dll')) {
        $fromPackage = Join-Path $env:NEXUS_UI_TEST_STAGE ('native\' + $name)
        $onDisk = Join-Path $native $name
        if ((Get-Sha256 $fromPackage) -cne (Get-Sha256 $onDisk)) {
            throw "Installed binary mismatch: $name"
        }
    }
    # Keep SCM registration and installed WPF, Wintun and Xray unchanged.
    # The disposable service controller only can dial the reserved fixture scope.
    Stop-Service -Name $service
    $installedService.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(15))
    Copy-Item -LiteralPath $fixture -Destination (Join-Path $native 'NEXUS-Connect.exe') -Force
    Start-Service -Name $service
    (Get-Service -Name $service).WaitForStatus('Running', [TimeSpan]::FromSeconds(15))
    Write-Host 'PASS: original installed WPF and engine binaries with real SCM and route/TLS-scoped test controller'
    & (Join-Path $PSScriptRoot 'installed-vpn-hub.ps1') (Join-Path $native 'NEXUS-Desktop.exe')
    if ((Get-Service -Name $service).Status -ne 'Running') {
        throw 'Controller service stopped before normal UI cleanup was verified'
    }
}
finally {
    if (Test-Path -LiteralPath $uninstaller) {
        $removal = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
        if ($removal.ExitCode -ne 0) { throw "Fixture uninstall exit $($removal.ExitCode)" }
        if (Get-Service -Name $service -ErrorAction SilentlyContinue) { throw 'Fixture SCM service remains after uninstall' }
    }
}
