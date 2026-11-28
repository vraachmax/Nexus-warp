# Run only on an isolated GitHub-hosted Windows CI machine.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {throw 'Disposable GitHub runner required.'}
Import-Module Hyper-V
$vmName = 'NEXUS AI Workspace'
if (Get-VM $vmName -ErrorAction SilentlyContinue) {throw 'Existing VM found.'}
$env:NEXUS_VM_ROOT = Join-Path $env:RUNNER_TEMP 'nexus-hyperv-test'
$null = New-Item $env:NEXUS_VM_ROOT -ItemType Directory
$env:NEXUS_BASE_IMAGE = Join-Path $env:RUNNER_TEMP 'fixture.vhdx'
$null = New-VHD -Path $env:NEXUS_BASE_IMAGE -Dynamic -SizeBytes 128MB
# Create genuine empty optical media. No guest OS or accounts are required for
# testing VM creation, TPM, network ACLs and offline disk backup/recovery.
$env:NEXUS_SETUP_ISO = Join-Path $env:RUNNER_TEMP 'nexus-fixture.iso'
python -c "import os,pycdlib; i=pycdlib.PyCdlib(); i.new(vol_ident='NEXUS'); i.write(os.environ['NEXUS_SETUP_ISO']); i.close()"
if ($LASTEXITCODE) {throw 'Failed to create optical media'}
& .\desktop\space.ps1 -Headless -StartupMemoryBytes 512MB
$vm = Get-VM $vmName
if ($vm.State -ne 'Running') {throw 'Hyper-V did not start the fixture'}
$acl = @(Get-VMNetworkAdapterExtendedAcl -VMName $vmName)
if ($acl.Count -ne 3) {throw 'Missing network rules'}
& .\desktop\space.ps1 -Headless -StartupMemoryBytes 512MB
$env:NEXUS_DISK_ACTION = 'backup'
try { & .\desktop\backup.ps1; $accepted = $true } catch { $accepted = $false }
if ($accepted) {throw 'Backup accepted a running VM'}
Stop-VM -VM $vm -TurnOff -Force
& .\desktop\backup.ps1
$copies = @(Get-ChildItem "$env:NEXUS_VM_ROOT\Backups" -Filter '*.vhdx')
if ($copies.Count -ne 1) {throw 'Expected one backup'}
$env:NEXUS_DISK_ACTION = 'restore'
$env:NEXUS_BACKUP_NAME = $copies[0].Name
& .\desktop\backup.ps1
if (@(Get-ChildItem "$env:NEXUS_VM_ROOT\Backups" -Filter '*.vhdx').Count -ne 2) {throw 'Previous disk was not preserved'}
& .\desktop\space.ps1 -Headless -StartupMemoryBytes 512MB
if ((Get-VM $vmName).State -ne 'Running') {throw 'Restored VM did not start'}
