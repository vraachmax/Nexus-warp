param([Parameter(Mandatory=$true)][string]$DesktopExe)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    [Diagnostics.Process]::GetCurrentProcess().SessionId -eq 0) {
    throw 'Installed VPN Hub test requires an interactive disposable GitHub Windows runner'
}
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$driver = Join-Path $env:ProgramFiles 'WireGuard'
if ((Test-Path -LiteralPath $driver) -or (Get-Service -Name 'WireGuard*' -ErrorAction SilentlyContinue)) {
    throw 'The WireGuard fixture requires an unused dependency path and no WireGuard services'
}
$work = Join-Path $env:RUNNER_TEMP ("nexus-vpn-hub-" + [Guid]::NewGuid().ToString('N'))
$selection = 'ui-profile'
$marker = Join-Path $driver 'connect.log'
$gui = $null
$invoker = $null
$invokerRunspace = $null
$ownedDriver = $false

function Wait-Ui([string]$Stage, [scriptblock]$Read) {
    $deadline = [DateTime]::UtcNow.AddSeconds(25)
    do {
        if ($gui -and $gui.HasExited) { throw "NEXUS window exited during $Stage" }
        try {
            $found = & $Read
            if ($found) { return $found }
        } catch [System.Windows.Automation.ElementNotAvailableException] { }
        Start-Sleep -Milliseconds 150
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "UI Automation timeout: $Stage"
}

function Find-Ui($Parent, $Property, [string]$Value) {
    $condition = [System.Windows.Automation.PropertyCondition]::new($Property, $Value)
    $Parent.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condition)
}

function Find-Id($Parent, [string]$Id) {
    Find-Ui $Parent ([System.Windows.Automation.AutomationElement]::AutomationIdProperty) $Id
}

function Invoke-Button($Element) {
    $pattern = $Element.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern)
    $pattern.Invoke()
}

function Import-ThroughDialog([string]$Path) {
    $button = Wait-Ui 'enabled WireGuard import button' {
        $item = Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) 'Импортировать WireGuard'
        if ($item -and $item.Current.IsEnabled) { $item }
    }
    # Invoke on a separate STA so a provider that waits for the modal dialog
    # cannot block the automation thread that fills and closes it.
    $script:invokerRunspace = [RunspaceFactory]::CreateRunspace()
    $script:invokerRunspace.ApartmentState = 'STA'
    $script:invokerRunspace.Open()
    $script:invoker = [PowerShell]::Create()
    $script:invoker.Runspace = $script:invokerRunspace
    $null = $script:invoker.AddScript({
        param($item)
        Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
        $item.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
    }).AddArgument($button)
    $pending = $script:invoker.BeginInvoke()
    $dialog = Wait-Ui 'native OpenFileDialog' {
        $condition = [System.Windows.Automation.AndCondition]::new(
            [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $gui.Id),
            [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ClassNameProperty, '#32770'))
        [System.Windows.Automation.AutomationElement]::RootElement.FindFirst([System.Windows.Automation.TreeScope]::Children, $condition)
    }
    $entry = Wait-Ui 'file name field' {
        $edit = Find-Id $dialog '1001'
        if ($edit -and $edit.Current.ControlType -eq [System.Windows.Automation.ControlType]::Edit) { $edit }
        else {
            $hostField = Find-Id $dialog '1148'
            if (!$hostField) { $hostField = Find-Id $dialog 'FileNameControlHost' }
            if ($hostField) {
                if ($hostField.Current.ControlType -eq [System.Windows.Automation.ControlType]::Edit) { $hostField }
                else {
                    $condition = [System.Windows.Automation.PropertyCondition]::new(
                        [System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Edit)
                    $hostField.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condition)
                }
            }
        }
    }
    $entry.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).SetValue($Path)
    $open = Wait-Ui 'file dialog Open button' { Find-Id $dialog '1' }
    Invoke-Button $open
    if (!$pending.AsyncWaitHandle.WaitOne(5000)) { throw 'Import button invocation did not complete' }
    $null = $script:invoker.EndInvoke($pending)
    if ($script:invoker.HadErrors) { throw 'Import button invocation failed' }
    $script:invoker.Dispose()
    $script:invoker = $null
    $script:invokerRunspace.Dispose()
    $script:invokerRunspace = $null
}

function Assert-Feedback([string]$Expected) {
    $null = Wait-Ui $Expected {
        $notice = Find-Id $window 'Notice'
        if ($notice -and $notice.Current.Name -eq $Expected) { $notice }
    }
}

function Assert-Selection([string]$ExpectedLabel) {
    $null = Wait-Ui 'selected profile in installed window' {
        $list = Find-Id $window 'VpnProfiles'
        $selected = Find-Id $window 'SelectedVpn'
        if (!$list -or !$selected -or $selected.Current.Name -ne $selection) { return }
        $items = $list.FindAll([System.Windows.Automation.TreeScope]::Children,
            [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ControlTypeProperty,
                [System.Windows.Automation.ControlType]::ListItem))
        $picked = @($list.GetCurrentPattern([System.Windows.Automation.SelectionPattern]::Pattern).GetSelection())
        if ($items.Count -eq 1 -and $picked.Count -eq 1 -and $picked[0].Current.Name -like "*$selection*$ExpectedLabel*") { $selected }
    }
}

try {
    $null = New-Item -ItemType Directory -Path $work
    $null = New-Item -ItemType Directory -Path $driver
    $ownedDriver = $true
    # This surrogate records and reports one synthetic profile.
    # It never invokes a process, creates a service, or changes network settings.
    Add-Type -Language CSharp -OutputAssembly (Join-Path $driver 'wireguard.exe') -OutputType ConsoleApplication -TypeDefinition @'
using System;
using System.IO;
public static class WireGuardFixture {
    public static int Main(string[] args) {
        string root = AppDomain.CurrentDomain.BaseDirectory;
        string marker = Path.Combine(root, "connect.log");
        string program = Path.GetFileName(Environment.GetCommandLineArgs()[0]);
        if (String.Equals(program, "wireguard.exe", StringComparison.OrdinalIgnoreCase)) {
            if (args.Length != 2 || args[0] != "/installtunnelservice" || Path.GetFileName(args[1]) != "ui-profile.conf") return 2;
            File.AppendAllText(marker, "ui-profile" + Environment.NewLine);
            return 0;
        }
        if (args.Length == 2 && args[0] == "show" && args[1] == "interfaces") {
            if (File.Exists(marker)) Console.WriteLine("ui-profile");
            return 0;
        }
        if (args.Length == 3 && args[0] == "show" && args[1] == "ui-profile" && args[2] == "latest-handshakes") return 0;
        return 2;
    }
}
'@
    Copy-Item -LiteralPath (Join-Path $driver 'wireguard.exe') -Destination (Join-Path $driver 'wg.exe')
    $valid = Join-Path $work "$selection.conf"
    $invalid = Join-Path $work 'rejected.conf'
    $key = 'AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8='
    @"
[Interface]
PrivateKey = $key
Address = 10.77.0.2/32
[Peer]
PublicKey = $key
Endpoint = 192.0.2.1:51820
AllowedIPs = 192.0.2.0/24
"@ | Set-Content -LiteralPath $valid -Encoding ascii
    Set-Content -LiteralPath $invalid -Encoding ascii -Value 'https://synthetic.invalid/private'
    $gui = Start-Process -FilePath $DesktopExe -PassThru
    $window = Wait-Ui 'fresh installed NEXUS window' {
        $gui.Refresh()
        if ($gui.MainWindowHandle -ne [IntPtr]::Zero) {
            [System.Windows.Automation.AutomationElement]::FromHandle($gui.MainWindowHandle)
        }
    }

    Import-ThroughDialog $valid
    Assert-Feedback 'Профиль импортирован и выбран. Подключение можно запустить вручную.'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Import initiated an unsolicited connect' }
    Write-Host 'PASS: installed WPF window imported and selected a local profile without connecting'

    Import-ThroughDialog $valid
    Assert-Feedback 'Профиль с таким именем уже есть. Выберите его или переименуйте файл.'
    Assert-Selection 'статус не проверен'
    Import-ThroughDialog $invalid
    Assert-Feedback 'Проверьте формат WireGuard и имя файла (1–15 латинских букв, цифр, _ или -).'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Duplicate or rejected import initiated a connect' }
    Write-Host 'PASS: installed WPF duplicate and rejected-file feedback retained the selection and omitted input'

    $connect = Wait-Ui 'enabled explicit Connect button' {
        $item = Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) 'Подключить'
        if ($item -and $item.Current.IsEnabled) { $item }
    }
    Invoke-Button $connect
    Assert-Selection 'интерфейс активен'
    $null = Wait-Ui 'controller-confirmed active headline' {
        $headline = Find-Id $window 'VpnHeadline'
        if ($headline -and $headline.Current.Name -eq 'Интерфейс активен') { $headline }
    }
    $requests = @(Get-Content -LiteralPath $marker)
    if ($requests.Count -ne 1 -or $requests[0] -ne $selection) { throw 'Unexpected simulated connect invocation' }
    Write-Host 'PASS: installed WPF explicit Connect invoked the selected profile once and displayed confirmed simulated state'
} finally {
    if ($gui -and !$gui.HasExited) {
        $null = $gui.CloseMainWindow()
        if (!$gui.WaitForExit(3000)) { $gui.Kill(); $gui.WaitForExit() }
    }
    if ($invoker) { $invoker.Dispose() }
    if ($invokerRunspace) { $invokerRunspace.Dispose() }
    if ($ownedDriver) {
        foreach ($file in @('wireguard.exe', 'wg.exe', 'connect.log')) {
            $fullPath = Join-Path $driver $file
            if (Test-Path -LiteralPath $fullPath) { Remove-Item -LiteralPath $fullPath -ErrorAction Stop }
        }
        [IO.Directory]::Delete($driver)
    }
    if (Test-Path -LiteralPath $work) {
        foreach ($file in @("$selection.conf", 'rejected.conf')) {
            $fullPath = Join-Path $work $file
            if (Test-Path -LiteralPath $fullPath) { Remove-Item -LiteralPath $fullPath -ErrorAction Stop }
        }
        [IO.Directory]::Delete($work)
    }
}
