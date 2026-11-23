$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
$admin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$service = Get-Service vmms -ErrorAction SilentlyContinue
$hyper = (Get-Command Get-VM -ErrorAction SilentlyContinue) -and $service -and ($service.Status -eq 'Running')
$os = Get-CimInstance Win32_OperatingSystem
$vm = if ($hyper -and $admin) { Get-VM -Name 'NEXUS AI Workspace' -ErrorAction SilentlyContinue }
[pscustomobject]@{
    admin = $admin
    hyperv = [bool]$hyper
    edition = $os.Caption
    freeMemoryGiB = [math]::Round($os.FreePhysicalMemory / 1MB,1)
    machine = if ($vm) { [string]$vm.State } else { '' }
} | ConvertTo-Json -Compress
