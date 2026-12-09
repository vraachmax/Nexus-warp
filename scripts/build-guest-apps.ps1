param([string]$Output = 'WorkspaceApps.exe', [switch]$Verify)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$dotnet = (Get-Command dotnet).Source
$sdk = & $dotnet --version
$compiler = Join-Path (Split-Path $dotnet -Parent) "sdk/$sdk/Roslyn/bincore/csc.dll"
$framework = Join-Path ${env:ProgramFiles(x86)} 'Reference Assemblies\Microsoft\Framework\.NETFramework\v4.8'
$references = @('mscorlib.dll','System.dll','System.Core.dll','System.Management.dll','WindowsBase.dll',
    'PresentationCore.dll','PresentationFramework.dll','System.Xaml.dll','UIAutomationTypes.dll') |
    ForEach-Object { "/reference:$(Join-Path $framework $_)" }
$sources = @((Join-Path $root 'guest\apps\AppCatalog.cs'), (Join-Path $root 'guest\apps\WorkspaceApps.cs'), (Join-Path $root 'guest\apps\GuestInstaller.cs'))
& $dotnet exec $compiler /noconfig /nostdlib+ /nologo /optimize+ /codepage:65001 /target:winexe "/out:$Output" $references $sources
if ($LASTEXITCODE -ne 0) { throw 'Guest App Manager compile failed' }
if ($Verify) {
    $fixture = Join-Path $env:RUNNER_TEMP 'workspace-apps-fixture.exe'
    & $dotnet exec $compiler /noconfig /nostdlib+ /nologo /codepage:65001 /target:exe /main:Nexus.GuestApps.AppsFixture "/out:$fixture" $references $sources (Join-Path $PSScriptRoot 'tests\guest-apps-fixture.cs')
    if ($LASTEXITCODE -ne 0) { throw 'Guest App Manager fixture compile failed' }
    & $fixture (Join-Path $root 'guest-apps-fixture.png')
    if ($LASTEXITCODE -ne 0) { throw 'Guest App Manager fixture failed' }
}
