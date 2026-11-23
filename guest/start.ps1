$ErrorActionPreference = 'Stop'
try {
    Copy-Item -Path 'C:\NexusRuntime' -Destination 'C:\NexusBrowser' -Recurse -ErrorAction Stop
    $edge = 'C:\NexusBrowser\msedge.exe'
    if (!(Test-Path $edge)) { throw 'Microsoft Edge runtime is missing.' }
    $gateway = '__IP__'
    $port = __PORT__
    # Configure the disposable guest before opening any AI service.
    Set-NetFirewallProfile -Profile Domain,Private,Public -Enabled True -DefaultOutboundAction Block
    Get-NetFirewallRule -Direction Outbound -Enabled True -Action Allow | Disable-NetFirewallRule
    New-NetFirewallRule -DisplayName 'Nexus browser gateway' -Direction Outbound -Action Allow -Program $edge -Protocol TCP -RemoteAddress $gateway -RemotePort $port | Out-Null
    $policy = 'HKLM:\SOFTWARE\Policies\Microsoft\Edge'
    New-Item -Path $policy -Force | Out-Null
    foreach ($name in 'DefaultGeolocationSetting','DefaultNotificationsSetting','DefaultClipboardSetting') {
        New-ItemProperty $policy -Name $name -Value 2 -PropertyType DWord -Force | Out-Null
    }
    foreach ($name in 'AudioCaptureAllowed','VideoCaptureAllowed','QuicAllowed','BackgroundModeEnabled','StartupBoostEnabled') {
        New-ItemProperty $policy -Name $name -Value 0 -PropertyType DWord -Force | Out-Null
    }
    $proxy = "https://${gateway}:${port}"
    $argsBase = "--user-data-dir=C:\NexusProfile --no-first-run --no-default-browser-check --disable-quic --force-webrtc-ip-handling-policy=disable_non_proxied_udp --proxy-server=$proxy"
    $desktop = [Environment]::GetFolderPath('Desktop')
    $shell = New-Object -ComObject WScript.Shell
    $apps = @{'ChatGPT'='https://chatgpt.com/';'Claude'='https://claude.ai/';'Codex'='https://chatgpt.com/codex'}
    foreach ($name in $apps.Keys) {
        $shortcut = $shell.CreateShortcut("$desktop\$name.lnk")
        $shortcut.TargetPath = $edge
        $shortcut.Arguments = "$argsBase --app=$($apps[$name])"
        $shortcut.Save()
    }
    $shortcut = $shell.CreateShortcut("$desktop\Nexus Browser.lnk")
    $shortcut.TargetPath = $edge
    $shortcut.Arguments = "$argsBase about:blank"
    $shortcut.Save()
    Start-Process $edge -ArgumentList "$argsBase --app=__URL__"
} catch {
    Add-Type -AssemblyName PresentationFramework
    [System.Windows.MessageBox]::Show($_.Exception.Message, 'Nexus Browser')
    exit 1
}
