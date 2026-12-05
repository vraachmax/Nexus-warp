# Read-only query of the existing NEXUS Hyper-V guest. No guest logon or share.
$ErrorActionPreference = 'Stop'
try {
    if (!(Test-Path -LiteralPath (Join-Path $env:SystemRoot 'System32\vmconnect.exe') -PathType Leaf)) { 'viewer-missing'; return }
    Import-Module Hyper-V
    $vm = Get-VM -Name 'NEXUS AI Workspace' -ErrorAction SilentlyContinue
    if (!$vm -or $vm.State -ne 'Running') { 'stopped'; return }
    $disk = @(Get-VMHardDiskDrive -VM $vm)
    $nic = @(Get-VMNetworkAdapter -VM $vm)
    $state = Join-Path $env:NEXUS_VM_ROOT 'network-policy.json'
    if ($disk.Count -ne 1 -or $disk[0].Path -ne (Join-Path $env:NEXUS_VM_ROOT 'Desktop.vhdx') -or
        $nic.Count -ne 1 -or $nic[0].SwitchName -ne 'NEXUS AI Private' -or
        (Get-VMSwitch -Name 'NEXUS AI Private').SwitchType -ne 'Internal' -or
        !(Test-Path -LiteralPath $state -PathType Leaf)) { 'unavailable'; return }
    $rules = @(Get-VMNetworkAdapterExtendedAcl -VMNetworkAdapter $nic[0] | Sort-Object Weight |
        Select-Object Weight,Direction,Action,LocalIPAddress,RemoteIPAddress,LocalPort,RemotePort,Protocol)
    if ($rules.Count -ne 3 -or (ConvertTo-Json -InputObject $rules -Compress) -ne
        (Get-Content -LiteralPath $state -Raw).Trim()) { 'unavailable'; return }
    $media = @(Get-VMDvdDrive -VM $vm | Where-Object Path -eq $env:NEXUS_SETUP_ISO)
    if ($media.Count -ne 1 -or !(Test-Path -LiteralPath $env:NEXUS_SETUP_ISO -PathType Leaf)) { 'media-missing'; return }
    # This proves the configured VM is running, not that Windows has finished booting.
    'ready'
} catch { 'unavailable' }
