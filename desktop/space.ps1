$ErrorActionPreference = 'Stop'
Import-Module Hyper-V
$name = 'NEXUS AI Workspace'
$switchName = 'NEXUS AI Private'
$vm = Get-VM -Name $name -ErrorAction SilentlyContinue
if (!$vm -and !$env:NEXUS_BASE_IMAGE) { throw 'First launch requires a bootable Windows 11 Generation 2 VHDX.' }
$switch = Get-VMSwitch -Name $switchName -ErrorAction SilentlyContinue
if (!$switch) { $switch = New-VMSwitch -Name $switchName -SwitchType Internal }
if ($switch.SwitchType -ne 'Internal') { throw 'Unexpected switch type.' }
$nic = Get-NetAdapter -Name "vEthernet ($switchName)"
$ip = Get-NetIPAddress -IPAddress '192.168.231.1' -ErrorAction SilentlyContinue
if ($ip -and $ip.InterfaceIndex -ne $nic.ifIndex) { throw '192.168.231.1 conflicts with an existing adapter.' }
if (!$ip) { New-NetIPAddress -InterfaceIndex $nic.ifIndex -IPAddress 192.168.231.1 -PrefixLength 24 | Out-Null }
Set-NetIPInterface -InterfaceIndex $nic.ifIndex -Forwarding Disabled
$disk = Join-Path $env:NEXUS_VM_ROOT 'Desktop.vhdx'
if (!$vm) {
    $image = Get-Item -LiteralPath $env:NEXUS_BASE_IMAGE
    if ($image.Extension -ne '.vhdx') { throw 'Select a bootable Windows VHDX.' }
    $null = Get-VHD -Path $image.FullName
    if (!(Test-Path -LiteralPath $disk)) {
        $temp = "$disk.$([guid]::NewGuid()).tmp"
        try { Copy-Item -LiteralPath $image.FullName -Destination $temp; Move-Item -LiteralPath $temp -Destination $disk }
        finally { if (Test-Path $temp) { Remove-Item -LiteralPath $temp } }
    }
    $vm = New-VM -Name $name -Generation 2 -MemoryStartupBytes 4GB -VHDPath $disk -Path $env:NEXUS_VM_ROOT
}
$drives = @(Get-VMHardDiskDrive -VM $vm)
if ($drives.Count -ne 1 -or $drives[0].Path -ne $disk) { throw 'Unexpected VM disk. Check Hyper-V Manager.' }
$adapter = @(Get-VMNetworkAdapter -VM $vm)
if ($adapter.Count -ne 1) { throw 'Workspace must have exactly one adapter.' }
$adapter = $adapter[0]
if ($adapter.SwitchName -and $adapter.SwitchName -ne $switchName) { throw 'Unexpected network connection.' }
# The virtual switch enforces this restriction outside the guest.
$rules = @(Get-VMNetworkAdapterExtendedAcl -VMNetworkAdapter $adapter)
$record = Join-Path $env:NEXUS_VM_ROOT 'network-policy.json'
function Get-PolicyRecord {
    $current = @(Get-VMNetworkAdapterExtendedAcl -VMNetworkAdapter $adapter | Sort-Object Weight | Select-Object Weight,Direction,Action,LocalIPAddress,RemoteIPAddress,LocalPort,RemotePort,Protocol)
    if ($current.Count -ne 3) { throw 'Incomplete NEXUS network policy.' }
    return (ConvertTo-Json -InputObject $current -Compress)
}
if ($vm.State -eq 'Off') {
    Disconnect-VMNetworkAdapter -VMNetworkAdapter $adapter
    $rules | Remove-VMNetworkAdapterExtendedAcl
    Add-VMNetworkAdapterExtendedAcl -VMNetworkAdapter $adapter -Direction Outbound -Action Deny -RemoteIPAddress '0.0.0.0/0' -Weight 1
    Add-VMNetworkAdapterExtendedAcl -VMNetworkAdapter $adapter -Direction Outbound -Action Deny -RemoteIPAddress '::/0' -Weight 2
    Add-VMNetworkAdapterExtendedAcl -VMNetworkAdapter $adapter -Direction Outbound -Action Allow -Protocol TCP -RemoteIPAddress 192.168.231.1 -RemotePort 7898 -Weight 100
    Get-PolicyRecord | Set-Content -LiteralPath $record
    Connect-VMNetworkAdapter -VMNetworkAdapter $adapter -SwitchName $switchName
    Set-VM -VM $vm -AutomaticStartAction Nothing -AutomaticStopAction Save -ProcessorCount 2
    if (!(Get-VMSecurity -VM $vm).TpmEnabled) { Set-VMKeyProtector -VM $vm -NewLocalKeyProtector; Enable-VMTPM -VM $vm }
    $dvd = Get-VMDvdDrive -VM $vm | Select-Object -First 1
    if ($dvd) { Set-VMDvdDrive -VMDvdDrive $dvd -Path $env:NEXUS_SETUP_ISO } else { Add-VMDvdDrive -VM $vm -Path $env:NEXUS_SETUP_ISO }
    Start-VM -VM $vm
} elseif ($vm.State -eq 'Running' -or $vm.State -eq 'Saved') {
    if ($adapter.SwitchName -ne $switchName -or !(Test-Path $record) -or (Get-PolicyRecord) -ne (Get-Content -LiteralPath $record -Raw).Trim()) { throw 'Shut down the guest to reapply network isolation.' }
    if ($vm.State -eq 'Saved') { Start-VM -VM $vm }
} else { throw 'Wait for the current VM operation to finish.' }
if (!(Get-NetFirewallRule -Name NexusDesktopGateway -ErrorAction SilentlyContinue)) {
    New-NetFirewallRule -Name NexusDesktopGateway -DisplayName 'NEXUS guest gateway' -Direction Inbound -Action Allow -Protocol TCP -LocalAddress 192.168.231.1 -LocalPort 7898 -RemoteAddress 192.168.231.2 -InterfaceAlias $nic.Name | Out-Null
}
Start-Process "$env:SystemRoot\System32\vmconnect.exe" -ArgumentList 'localhost','"NEXUS AI Workspace"'
