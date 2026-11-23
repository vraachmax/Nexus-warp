$ErrorActionPreference = 'Stop'
$vm = Get-VM -Name 'NEXUS AI Workspace'
$disk = Join-Path $env:NEXUS_VM_ROOT 'Desktop.vhdx'
$drives = @(Get-VMHardDiskDrive -VM $vm)
if ($vm.State -ne 'Off' -or $drives.Count -ne 1 -or $drives[0].Path -ne $disk -or (Get-VMSnapshot -VM $vm)) { throw 'Shut down the NEXUS guest and merge any Hyper-V checkpoints before copying its disk.' }
if ((Get-VHD $disk).ParentPath) { throw 'A standalone VHDX is required.' }
$folder = Join-Path $env:NEXUS_VM_ROOT 'Backups'
$null = New-Item -Path $folder -ItemType Directory -Force
$stamp = [datetime]::UtcNow.ToString('yyyyMMddTHHmmssfffffffZ')
if ($env:NEXUS_DISK_ACTION -eq 'backup') {
    $temp = Join-Path $folder "$stamp.pending"
    try {
        Copy-Item -LiteralPath $disk -Destination $temp
        Move-Item -LiteralPath $temp -Destination (Join-Path $folder "$stamp.vhdx")
    } finally {if (Test-Path $temp) {Remove-Item -LiteralPath $temp}}
} elseif ($env:NEXUS_DISK_ACTION -eq 'restore') {
    if ($env:NEXUS_BACKUP_NAME -notmatch '^\d{8}T\d{13}Z\.vhdx$') { throw 'Invalid backup name.' }
    $source = Join-Path $folder $env:NEXUS_BACKUP_NAME
    $info = Get-VHD -Path $source
    if ($info.ParentPath -or $info.VhdFormat -ne 'VHDX') {throw 'Invalid standalone backup.'}
    $temp = Join-Path $env:NEXUS_VM_ROOT "$stamp.restore.vhdx"
    try {
        Copy-Item -LiteralPath $source -Destination $temp
        [IO.File]::Replace($temp,$disk,(Join-Path $folder "$stamp.vhdx"))
    } finally {if (Test-Path $temp) {Remove-Item -LiteralPath $temp}}
} else { throw 'Unknown action.' }
