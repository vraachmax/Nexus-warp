$ErrorActionPreference = 'Stop'
if ((Get-CimInstance Win32_ComputerSystem).Model -ne 'Virtual Machine') { throw 'Run setup inside the NEXUS Hyper-V guest.' }
$adapters = @(Get-NetAdapter -Physical | Where-Object Status -eq Up)
if ($adapters.Count -eq 0) {$adapters = @(Get-NetAdapter | Where-Object Status -eq Up)}
if ($adapters.Count -ne 1) {throw 'A single guest adapter is required.'}
$index = $adapters[0].ifIndex
Set-NetIPInterface -InterfaceIndex $index -AddressFamily IPv4 -Dhcp Disabled
if (!(Get-NetIPAddress -InterfaceIndex $index -IPAddress 192.168.231.2 -ErrorAction SilentlyContinue)) {
    New-NetIPAddress -InterfaceIndex $index -IPAddress 192.168.231.2 -PrefixLength 24 | Out-Null
}
$proxy = 'http://192.168.231.1:7898'
$settings = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
Set-ItemProperty $settings ProxyServer '192.168.231.1:7898'
Set-ItemProperty $settings ProxyEnable 1
netsh winhttp set proxy 192.168.231.1:7898
$env:HTTPS_PROXY = $proxy
$env:HTTP_PROXY = $proxy
$privacy = 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\AppPrivacy'
New-Item $privacy -Force | Out-Null
foreach ($permission in 'LetAppsAccessCamera','LetAppsAccessMicrophone','LetAppsAccessLocation') {
    New-ItemProperty $privacy -Name $permission -Value 2 -PropertyType DWord -Force | Out-Null
}
foreach ($app in @(@('Anthropic.Claude','winget'),@('9NT1R1C2HH7J','msstore'))) {
    if (!(Get-Command winget -ErrorAction SilentlyContinue)) {
        Write-Warning 'App Installer is missing in the guest. Install it from Microsoft Store and use Retry on Nexus Desktop.'
        break
    }
    winget install --exact --id $app[0] --source $app[1] --accept-package-agreements --accept-source-agreements --proxy $proxy
    if ($LASTEXITCODE -ne 0) { Write-Warning "Check installation of $($app[0]) in the Start menu. Installer returned $LASTEXITCODE." }
}
$folder = Join-Path $env:LOCALAPPDATA 'NexusDesktop'
New-Item -ItemType Directory -Force -Path $folder | Out-Null
Copy-Item -LiteralPath "$PSScriptRoot\Desktop.ps1","$PSScriptRoot\Check.ps1","$PSScriptRoot\Node.ps1","$PSScriptRoot\Zones.json","$PSScriptRoot\Browser.ps1" -Destination $folder -Force
$browserLib = Join-Path $folder 'BrowserLib'
New-Item -ItemType Directory -Force -Path $browserLib | Out-Null
Copy-Item "$PSScriptRoot\BrowserLib\*" -Destination $browserLib -Force
$policy = 'HKCU:\Software\Policies\Microsoft\Edge'
New-Item $policy -Force | Out-Null
foreach ($item in 'DefaultGeolocationSetting','DefaultNotificationsSetting') {New-ItemProperty $policy -Name $item -Value 2 -PropertyType DWord -Force | Out-Null}
foreach ($item in 'AudioCaptureAllowed','VideoCaptureAllowed') {New-ItemProperty $policy -Name $item -Value 0 -PropertyType DWord -Force | Out-Null}
$shell = New-Object -ComObject WScript.Shell
foreach ($location in 'Startup','Desktop') {
    $link = $shell.CreateShortcut(([Environment]::GetFolderPath($location) + '\Nexus Desktop.lnk'))
    $link.TargetPath = "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe"
    $link.Arguments = "-WindowStyle Hidden -STA -NoProfile -ExecutionPolicy Bypass -File `"$folder\Desktop.ps1`""
    $link.Save()
}
Start-Process ([Environment]::GetFolderPath('Desktop') + '\Nexus Desktop.lnk')
