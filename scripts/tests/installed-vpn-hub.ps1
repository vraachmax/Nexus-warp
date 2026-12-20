param([Parameter(Mandatory=$true)][string]$DesktopExe)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    [Diagnostics.Process]::GetCurrentProcess().SessionId -eq 0) {
    throw 'Installed VPN Hub test requires an interactive disposable GitHub Windows runner'
}
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class VpnHubDialogs {
    private delegate bool EnumCallback(IntPtr hwnd, IntPtr data);
    [DllImport("user32.dll")] private static extern bool EnumWindows(EnumCallback callback, IntPtr data);
    [DllImport("user32.dll")] private static extern IntPtr GetAncestor(IntPtr hwnd, uint flag);
    [DllImport("user32.dll")] private static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
    [DllImport("user32.dll")] private static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr hwnd);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] private static extern int GetClassName(IntPtr hwnd, StringBuilder name, int maximum);
    [DllImport("user32.dll")] private static extern IntPtr GetDlgItem(IntPtr dialog, int id);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] private static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
    [DllImport("user32.dll", EntryPoint = "SendMessageTimeoutW", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr SendText(IntPtr hwnd, uint message, IntPtr wParam, string text, uint flags, uint timeout, out UIntPtr result);
    [DllImport("user32.dll", EntryPoint = "SendMessageTimeoutW", SetLastError = true)]
    private static extern IntPtr ClickButton(IntPtr hwnd, uint message, IntPtr wParam, IntPtr lParam, uint flags, uint timeout, out UIntPtr result);

    private static bool IsControl(IntPtr hwnd, uint pid, string cls) {
        uint actual;
        GetWindowThreadProcessId(hwnd, out actual);
        var name = new StringBuilder(128);
        return actual == pid && IsWindowVisible(hwnd) && IsWindowEnabled(hwnd)
            && GetClassName(hwnd, name, name.Capacity) != 0 && name.ToString() == cls;
    }

    private static IntPtr UniqueChild(IntPtr parent, string cls) {
        IntPtr child = FindWindowEx(parent, IntPtr.Zero, cls, null);
        return child != IntPtr.Zero && FindWindowEx(parent, child, cls, null) == IntPtr.Zero
            ? child : IntPtr.Zero;
    }

    // The runner exposes these native widgets as UIA Pane nodes with no
    // patterns. Set and click the real controls in the witnessed hierarchy.
    public static bool TryOpenFile(IntPtr main, IntPtr dialog, uint pid, string path) {
        bool associated = false;
        foreach (var window in Inspect(main, pid)) {
            if (window.Handle == dialog && window.Visible && window.Dialog && (window.Owned || window.OnAppThread))
                associated = true;
        }
        if (!associated) throw new InvalidOperationException("Native picker association changed");
        IntPtr host = GetDlgItem(dialog, 1148);
        if (!IsControl(host, pid, "ComboBoxEx32")) return false;
        IntPtr combo = UniqueChild(host, "ComboBox");
        if (!IsControl(combo, pid, "ComboBox")) return false;
        IntPtr entry = UniqueChild(combo, "Edit");
        IntPtr open = GetDlgItem(dialog, 1);
        if (!IsControl(entry, pid, "Edit") || !IsControl(open, pid, "Button")) return false;

        const uint abortIfHung = 0x0002;
        UIntPtr result;
        if (SendText(entry, 0x000C, IntPtr.Zero, path, abortIfHung, 3000, out result) == IntPtr.Zero
            || result == UIntPtr.Zero) throw new InvalidOperationException("Native filename control rejected input");
        if (ClickButton(open, 0x00F5, IntPtr.Zero, IntPtr.Zero, abortIfHung, 3000, out result) == IntPtr.Zero)
            throw new InvalidOperationException("Native Open control did not respond");
        return true;
    }

    public static bool DeclineVpnConsent(IntPtr main, IntPtr dialog, uint pid) {
        return RespondToVpnConsent(main, dialog, pid, false);
    }

    public static bool RespondToVpnConsent(IntPtr main, IntPtr dialog, uint pid, bool approve) {
        foreach (var window in Inspect(main, pid)) {
            if (window.Handle != dialog || !window.Visible || !window.Dialog ||
                (!window.Owned && !window.OnAppThread)) continue;
            // System message-box IDs: require both genuine consent buttons.
            IntPtr yes = GetDlgItem(dialog, 6);
            IntPtr no = GetDlgItem(dialog, 7);
            if (!IsControl(yes, pid, "Button") || !IsControl(no, pid, "Button")) return false;
            UIntPtr result;
            if (ClickButton(approve ? yes : no, 0x00F5, IntPtr.Zero, IntPtr.Zero, 0x0002, 3000, out result) == IntPtr.Zero)
                throw new InvalidOperationException("Native consent control did not respond");
            return true;
        }
        throw new InvalidOperationException("VPN consent dialog association changed");
    }

    public sealed class WindowInfo {
        public IntPtr Handle;
        public bool Owned;
        public bool OnAppThread;
        public bool Visible;
        public bool Dialog;
    }

    public static WindowInfo[] Inspect(IntPtr main, uint pid) {
        var windows = new List<WindowInfo>();
        uint mainPid;
        uint mainThread = GetWindowThreadProcessId(main, out mainPid);
        if (mainPid != pid || mainThread == 0) return windows.ToArray();
        EnumWindows((hwnd, data) => {
            uint actual;
            uint thread = GetWindowThreadProcessId(hwnd, out actual);
            if (actual != pid || hwnd == main) return true;
            IntPtr rootOwner = GetAncestor(hwnd, 3);
            uint ownerPid;
            GetWindowThreadProcessId(rootOwner, out ownerPid);
            var name = new StringBuilder(128);
            GetClassName(hwnd, name, name.Capacity);
            windows.Add(new WindowInfo {
                Handle = hwnd, Owned = rootOwner == main,
                OnAppThread = thread == mainThread && ownerPid == pid,
                Visible = IsWindowVisible(hwnd), Dialog = name.ToString() == "#32770"
            });
            return windows.Count < 24;
        }, IntPtr.Zero);
        return windows.ToArray();
    }
}
'@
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

function Complete-ImportInvocation($Pending) {
    if (!$Pending.IsCompleted) { return }
    try {
        $null = $script:invoker.EndInvoke($Pending)
        if ($script:invoker.HadErrors) { throw $script:invoker.Streams.Error[0].Exception }
    } catch {
        $types = @()
        $exception = $_.Exception
        while ($exception -and $types.Count -lt 4) {
            $types += $exception.GetType().FullName
            $exception = $exception.InnerException
        }
        throw ("Import InvokePattern failed on STA (exception types: {0})" -f ($types -join ', '))
    }
    $script:invocationComplete = $true
    Write-Host 'Import button InvokePattern completed on STA'
}

function Write-PickerTree($Dialog, [int]$AppProcess) {
    $labels = @('File name:', 'File name', 'Open', 'Cancel', 'Files of type:', 'Files of type',
        'Имя файла:', 'Имя файла', 'Открыть', 'Отмена', 'Тип файлов:')
    foreach ($view in @('Raw', 'Control')) {
        $walker = if ($view -eq 'Raw') { [System.Windows.Automation.TreeWalker]::RawViewWalker }
            else { [System.Windows.Automation.TreeWalker]::ControlViewWalker }
        $stack = [Collections.Stack]::new()
        $stack.Push(@{ Node = $Dialog; Depth = 0; Siblings = $false })
        $seen = 0
        $deadline = [DateTime]::UtcNow.AddSeconds(5)
        Write-Host "PICKER-TREE $view (max 112 nodes, depth 10, 5 seconds)"
        try {
            while ($stack.Count -gt 0 -and $seen -lt 112 -and [DateTime]::UtcNow -lt $deadline) {
                $next = $stack.Pop()
                $node = $next.Node
                if ($next.Siblings) {
                    $sibling = $walker.GetNextSibling($node)
                    if ($sibling) { $stack.Push(@{ Node = $sibling; Depth = $next.Depth; Siblings = $true }) }
                }
                $seen++
                $meta = $node.Current
                if ($meta.ProcessId -ne $AppProcess) { continue }
                $type = $meta.ControlType.ProgrammaticName
                $id = $meta.AutomationId
                $class = $meta.ClassName
                if ($id -notmatch '^[A-Za-z0-9_#-]{1,48}$' -or $id -match '[A-Za-z0-9]{28}') { $id = '-' }
                if ($class -notmatch '^[A-Za-z0-9_#-]{1,48}$' -or $class -match '[A-Za-z0-9]{28}') { $class = '-' }
                if ($type -in @('ControlType.ListItem', 'ControlType.TreeItem', 'ControlType.DataItem')) {
                    Write-Host ("PICKER-TREE {0} {1}{2} (content omitted)" -f $view, (' ' * $next.Depth), $type)
                    continue
                }
                $label = if ($meta.Name -cin $labels) { $meta.Name } else { '-' }
                $patterns = @($node.GetSupportedPatterns() | ForEach-Object { $_.ProgrammaticName }) -join ','
                Write-Host ("PICKER-TREE {0} {1}{2} id={3} class={4} enabled={5} patterns={6} label={7}" -f
                    $view, (' ' * $next.Depth), $type, $id, $class, $meta.IsEnabled, $patterns, $label)
                if ($next.Depth -lt 10) {
                    $child = $walker.GetFirstChild($node)
                    if ($child) { $stack.Push(@{ Node = $child; Depth = $next.Depth + 1; Siblings = $true }) }
                }
            }
        } catch {
            Write-Host "PICKER-TREE ${view}: stopped at UIA exception type $($_.Exception.GetType().Name)"
        }
        Write-Host "PICKER-TREE ${view}: visited=$seen remaining=$($stack.Count)"
    }
}

function Import-ThroughDialog([string]$Path) {
    $null = Wait-Ui 'enabled WireGuard import button' {
        $item = Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) 'Импортировать WireGuard'
        if ($item -and $item.Current.IsEnabled) { $item }
    }
    # Reacquire the automation element in the STA that invokes it.
    $script:invocationComplete = $false
    $script:invokerRunspace = [RunspaceFactory]::CreateRunspace()
    $script:invokerRunspace.ApartmentState = 'STA'
    $script:invokerRunspace.Open()
    $script:invoker = [PowerShell]::Create()
    $script:invoker.Runspace = $script:invokerRunspace
    $null = $script:invoker.AddScript({
        param([IntPtr]$main, [string]$buttonName)
        $ErrorActionPreference = 'Stop'
        Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
        $root = [System.Windows.Automation.AutomationElement]::FromHandle($main)
        $condition = [System.Windows.Automation.PropertyCondition]::new(
            [System.Windows.Automation.AutomationElement]::NameProperty, $buttonName)
        $item = $root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condition)
        if (!$item -or !$item.Current.IsEnabled) { throw [InvalidOperationException]::new('Import control unavailable on STA') }
        $item.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
    }).AddArgument($mainHandle).AddArgument('Импортировать WireGuard')
    $pending = $script:invoker.BeginInvoke()
    try {
        $dialog = Wait-Ui 'owned native OpenFileDialog' {
            if (!$script:invocationComplete) { Complete-ImportInvocation $pending }
            $candidates = @([VpnHubDialogs]::Inspect($mainHandle, $gui.Id) |
                Where-Object { ($_.Owned -or $_.OnAppThread) -and $_.Visible -and $_.Dialog })
            if ($candidates.Count -gt 1) { throw 'Multiple visible native dialogs associated with NEXUS' }
            if ($candidates.Count -eq 1) {
                # WPF can use a parking HWND instead of the main window as
                # owner. In that case require the original GUI thread as well.
                $element = [System.Windows.Automation.AutomationElement]::FromHandle($candidates[0].Handle)
                if ($element) {
                    Write-Host "Found native dialog: mainOwner=$($candidates[0].Owned); appThread=$($candidates[0].OnAppThread)"
                    $element
                }
            }
        }
    } catch {
        $windows = @([VpnHubDialogs]::Inspect($mainHandle, $gui.Id))
        $owned = @($windows | Where-Object Owned).Count
        $appThread = @($windows | Where-Object OnAppThread).Count
        $native = @($windows | Where-Object Dialog).Count
        $visible = @($windows | Where-Object Visible).Count
        Write-Host "Modal diagnostics: STA=$($script:invoker.InvocationStateInfo.State); completed=$($pending.IsCompleted); mainEnabled=$([VpnHubDialogs]::IsWindowEnabled($mainHandle)); sameProcess=$($windows.Count); owned=$owned; appThread=$appThread; nativeDialog=$native; visible=$visible (counts capped at 24)"
        throw
    }
    if (!$script:pickerTreeLogged) {
        Write-PickerTree $dialog $gui.Id
        $script:pickerTreeLogged = $true
    }
    $dialogHandle = [IntPtr]$dialog.Current.NativeWindowHandle
    $null = Wait-Ui 'native filename and Open controls' {
        [VpnHubDialogs]::TryOpenFile($mainHandle, $dialogHandle, $gui.Id, $Path)
    }
    $null = Wait-Ui 'owned picker closed after clicking Open' {
        -not ([VpnHubDialogs]::Inspect($mainHandle, $gui.Id) |
            Where-Object { $_.Handle -eq $dialogHandle -and $_.Visible })
    }
    Write-Host 'PASS: entered the synthetic filename in the native Edit and submitted with Open'
    if (!$script:invocationComplete) {
        if (!$pending.AsyncWaitHandle.WaitOne(5000)) { throw 'Import button invocation did not complete' }
        Complete-ImportInvocation $pending
    }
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
        if (!$list -or !$selected -or $selected.Current.Name -cne $selection) { return }
        $items = $list.FindAll([System.Windows.Automation.TreeScope]::Children,
            [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ControlTypeProperty,
                [System.Windows.Automation.ControlType]::ListItem))
        $pattern = $list.GetCurrentPattern([System.Windows.Automation.SelectionPattern]::Pattern)
        $picked = @($pattern.Current.GetSelection())
        if ($items.Count -eq 1 -and $picked.Count -eq 1 -and $items[0].Equals($picked[0]) -and
            $picked[0].Current.Name -like "*$selection*$ExpectedLabel*") { $selected }
    }
}

function Open-InstalledHub {
    $script:gui = Start-Process -FilePath $DesktopExe -PassThru
    $script:window = Wait-Ui 'fresh installed NEXUS window' {
        $gui.Refresh()
        if ($gui.MainWindowHandle -ne [IntPtr]::Zero) {
            [System.Windows.Automation.AutomationElement]::FromHandle($gui.MainWindowHandle)
        }
    }
    $script:mainHandle = $gui.MainWindowHandle
}

function Open-SubscriptionInput([string]$SyntheticLink) {
    $add = Wait-Ui 'VPN Hub add subscription' {
        $item = Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) '+  Добавить ссылку'
        if ($item -and $item.Current.IsEnabled) { $item }
    }
    Invoke-Button $add
    $inputBox = Wait-Ui 'subscription password input' {
        $item = Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) 'Ссылка подписки'
        if ($item -and $item.Current.IsEnabled -and !$item.Current.IsOffscreen) { $item }
    }
    $inputBox.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).SetValue($SyntheticLink)
}

function Invoke-SubscriptionButton([string]$Name) {
    $button = Wait-Ui "subscription button: $Name" {
        $item = Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) $Name
        if ($item -and $item.Current.IsEnabled) { $item }
    }
    Invoke-Button $button
}

function Read-SubscriptionStatus([string]$Contains) {
    Wait-Ui 'redacted subscription status' {
        $text = Find-Id $window 'SubscriptionImportStatus'
        if ($text -and !$text.Current.IsOffscreen -and $text.Current.Name.Contains($Contains)) { return $text.Current.Name }
    }
}

function Test-VlessConsentBoundary {
    $power = Wait-Ui 'enabled power control for manually selected VLESS' {
        $item = Find-Id $window 'VpnPower'
        if ($item -and $item.Current.IsEnabled) { $item }
    }
    # The real click first reconciles state via the installed controller.
    # Approval is deliberately outside this fixture: the product would probe
    # a public HTTPS origin before it reports a connected state.
    Invoke-Button $power
    $dialog = Wait-Ui 'owned confirmation for ordinary VLESS connect' {
        $candidates = @([VpnHubDialogs]::Inspect($mainHandle, $gui.Id) |
            Where-Object { ($_.Owned -or $_.OnAppThread) -and $_.Visible -and $_.Dialog })
        if ($candidates.Count -gt 1) { throw 'Multiple possible VPN consent dialogs' }
        if ($candidates.Count -eq 1) {
            $candidate = [System.Windows.Automation.AutomationElement]::FromHandle($candidates[0].Handle)
            $prompt = 'Запустить экспериментальный системный VPN через выбранный сервер? Закройте другие VPN и AI Space. При сбое возможен возврат обычной сети: Kill Switch ещё не подтверждён. Проверка узла отправит HTTPS-запрос к gstatic.com.'
            $label = Find-Ui $candidate ([System.Windows.Automation.AutomationElement]::NameProperty) $prompt
            if ($label) { $candidate }
        }
    }
    $dialogHandle = [IntPtr]$dialog.Current.NativeWindowHandle
    $null = Wait-Ui 'decline the public-probe confirmation' {
        [VpnHubDialogs]::DeclineVpnConsent($mainHandle, $dialogHandle, $gui.Id)
    }
    $null = Wait-Ui 'ordinary VLESS stays disconnected after declining' {
        $headline = Find-Id $window 'VpnHeadline'
        $power = Find-Id $window 'VpnPower'
        if ($headline -and $headline.Current.Name -eq 'Отключено' -and $power -and $power.Current.IsEnabled) { $headline }
    }
    Write-Host 'PASS: selected installed VLESS row reached real connect consent; declined because normal readiness requires public HTTPS'
}

function Test-InstalledVlessImport {
    $base = 'vless://12345678-1234-1234-1234-123456789abc@diagnostic-fixture.invalid:443?security=tLs&type=grpc&mode=multi'
    Open-SubscriptionInput ($base + '&serviceName=fixture-grpc&pcs=#VLESS-local-fixture')
    Invoke-SubscriptionButton 'Загрузить серверы'
    Assert-Feedback 'Подписка сохранена. Подключение ещё не проверено.'
    $list = Wait-Ui 'one imported server in the actual catalog' {
        $count = Find-Id $window 'NodeCount'
        $nodes = Find-Id $window 'Nodes'
        if ($count -and $count.Current.Name -eq '1' -and $nodes -and $nodes.Current.IsEnabled) { $nodes }
    }
    $selectionPattern = $list.GetCurrentPattern([System.Windows.Automation.SelectionPattern]::Pattern)
    if (@($selectionPattern.Current.GetSelection()).Count -ne 0) { throw 'VLESS import selected a node automatically' }
    $row = $list.FindFirst([System.Windows.Automation.TreeScope]::Children,
        [System.Windows.Automation.PropertyCondition]::new(
            [System.Windows.Automation.AutomationElement]::ControlTypeProperty,[System.Windows.Automation.ControlType]::ListItem))
    if (!$row) { throw 'Imported server row did not render' }
    $row.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select()
    Test-VlessConsentBoundary
    $pickedAfterDecline = @($selectionPattern.Current.GetSelection())
    if ($pickedAfterDecline.Count -ne 1 -or !$pickedAfterDecline[0].Equals($row)) {
        throw 'Declining ordinary connect changed the selected VLESS row'
    }

    Open-SubscriptionInput ($base + '#REDACTION_SENTINEL')
    $settings = Wait-Ui 'subscription import options' {
        Find-Ui $window ([System.Windows.Automation.AutomationElement]::NameProperty) 'Параметры импорта'
    }
    $expander = $settings.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern)
    if ($expander.Current.ExpandCollapseState -eq [System.Windows.Automation.ExpandCollapseState]::Collapsed) { $expander.Expand() }
    Invoke-SubscriptionButton 'Проверить формат'
    $expected = 'Некорректные или отсутствующие параметры: 1.'
    $preview = Read-SubscriptionStatus $expected
    # Change the visible result before performing the import so a stale
    # preview label cannot satisfy the import assertion.
    Open-SubscriptionInput ($base.Replace('security=tLs','security=none') + '&serviceName=fixture-grpc')
    Invoke-SubscriptionButton 'Проверить формат'
    $null = Read-SubscriptionStatus 'Без защиты TLS или REALITY: 1.'
    Open-SubscriptionInput ($base + '#REDACTION_SENTINEL')
    Invoke-SubscriptionButton 'Загрузить серверы'
    $diagnostic = Read-SubscriptionStatus $expected
    if ($preview -cne $diagnostic -or $diagnostic -notlike '*Пригодны: 0. Пропущено: 1.*' -or
        $diagnostic -match 'REDACTION_SENTINEL|diagnostic-fixture|12345678') { throw 'Installed preview and import diagnostic mismatch' }
    $picked = @($selectionPattern.Current.GetSelection())
    $count = Find-Id $window 'NodeCount'
    $selected = Find-Id $window 'SelectedVpn'
    if ($picked.Count -ne 1 -or !$picked[0].Equals($row) -or $count.Current.Name -ne '1' -or
        $selected.Current.Name -notlike 'VLESS-local-fixture*' -or (Test-Path -LiteralPath $marker)) {
        throw 'Rejected VLESS import changed the installed window selection, catalog, or connection'
    }
    Open-SubscriptionInput ($base.Replace('security=tLs','security=REDACTION_SENTINEL') + '&serviceName=fixture-grpc&pcs=')
    Invoke-SubscriptionButton 'Проверить формат'
    $null = Read-SubscriptionStatus 'Неподдерживаемый режим безопасности: 1.'

    $conflict = $base + '&serviceName=fixture-grpc&pcs=&pcs=#REDACTION_SENTINEL'
    $certificateReason = 'Несовместимые параметры проверки сертификата: 1.'
    Open-SubscriptionInput $conflict
    Invoke-SubscriptionButton 'Проверить формат'
    $certificatePreview = Read-SubscriptionStatus $certificateReason
    Open-SubscriptionInput ($base.Replace('security=tLs&','') + '&serviceName=fixture-grpc&pcs=')
    Invoke-SubscriptionButton 'Проверить формат'
    $null = Read-SubscriptionStatus 'Без защиты TLS или REALITY: 1.'
    Open-SubscriptionInput $conflict
    Invoke-SubscriptionButton 'Загрузить серверы'
    $certificateImport = Read-SubscriptionStatus $certificateReason
    $picked = @($selectionPattern.Current.GetSelection())
    if ($certificatePreview -cne $certificateImport -or $certificateImport -match 'REDACTION_SENTINEL|diagnostic-fixture|12345678' -or
        $picked.Count -ne 1 -or !$picked[0].Equals($row) -or (Find-Id $window 'NodeCount').Current.Name -ne '1') {
        throw 'Certificate rejection changed the catalogue or exposed input'
    }

    $reality = $base.Replace('security=tLs','security=REALITY') +
        '&serviceName=fixture-grpc&sni=diagnostic-fixture.invalid&pbk=hSDwCYkwp1R0i33ctD73Wg2_Og0mOBr066SpjqqbTmo&sid=0123&pcs=#REALITY-local-fixture'
    Open-SubscriptionInput $reality
    Invoke-SubscriptionButton 'Загрузить серверы'
    $null = Wait-Ui 'two secure VLESS nodes imported without activation' {
        $count = Find-Id $window 'NodeCount'
        if ($count -and $count.Current.Name -eq '2') { $count }
    }
    if ((Find-Id $window 'SelectedVpn').Current.Name -notlike 'VLESS-local-fixture*' -or (Test-Path -LiteralPath $marker)) {
        throw 'REALITY import changed the existing selection or connected'
    }
    $upper = $base.Replace('security=tLs','security=TLS') +
        '&serviceName=fixture-other&pcs=#UPPER-local-fixture'
    Open-SubscriptionInput $upper
    Invoke-SubscriptionButton 'Загрузить серверы'
    $null = Wait-Ui 'three secure VLESS nodes imported without activation' {
        $count = Find-Id $window 'NodeCount'
        if ($count -and $count.Current.Name -eq '3') { $count }
    }

    Write-Host 'PASS: installed import displayed three mixed-case VLESS profiles'
    $invalidEncryption = $upper.Replace('#UPPER-local-fixture','&encryption=REDACTION_SENTINEL#REDACTION_SENTINEL')
    Open-SubscriptionInput $invalidEncryption
    Invoke-SubscriptionButton 'Загрузить серверы'
    $encryptionNotice = Read-SubscriptionStatus 'Неподдерживаемое шифрование VLESS (encryption): 1.'
    if ($encryptionNotice -match 'REDACTION_SENTINEL|diagnostic-fixture|12345678' -or
        (Find-Id $window 'NodeCount').Current.Name -ne '3') {
        throw 'Encryption rejection changed the catalogue or exposed input'
    }
    Write-Host 'PASS: installed invalid encryption diagnosis redacted input and preserved three profiles'
    Write-Host 'PASS: installed WPF accepted single empty pcs for TLS and REALITY; security and certificate diagnostics matched without changing the saved selection'
    Write-Host 'PASS: actual installed WPF controls imported a VLESS gRPC multi profile, kept selection after rejection, and rendered identical redacted preview/import feedback'
}


function Wait-FixtureSignal([string]$Name) {
    $null = Wait-Ui "fixture signal $Name" {
        Test-Path -LiteralPath (Join-Path $env:NEXUS_UI_FIXTURE_STATE $Name)
    }
}
function Send-FixtureSignal([string]$Name) {
    $null = New-Item -ItemType File -Path (Join-Path $env:NEXUS_UI_FIXTURE_STATE $Name)
}
function Test-PrivateInstalledTrafficUi {
    $link = $env:NEXUS_UI_FIXTURE_LINK
    if ($link -cnotmatch '^vless://[0-9a-f-]{36}@127\.0\.0\.1:[1-9][0-9]{0,4}\?security=tLs&pcs=[a-f0-9]{64}#private-fixture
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
    Open-InstalledHub
    Test-InstalledVlessImport
    # Keep the existing WireGuard scenario independent of the VLESS selection.
    # The service and persisted catalogue survive this normal window restart.
    if (!$gui.CloseMainWindow() -or !$gui.WaitForExit(10000)) { throw 'VLESS fixture window did not close normally' }
    Open-InstalledHub
    # A new WPF process intentionally has no privileged broker session.
    # Reauthorize explicitly, just as a user would; never trigger a startup UAC prompt.
    $auth = Wait-Ui 'explicit authorization in relaunched window' {
        $element = Find-Id $window 'AuthorizeButton'
        if ($element -and $element.Current.IsEnabled) { $element }
    }
    Invoke-Button $auth
    $null = Wait-Ui 'all three installed catalogue rows after relaunch and explicit authorization' {
        $count = Find-Id $window 'NodeCount'
        $nodes = Find-Id $window 'Nodes'
        if (!$count -or $count.Current.Name -ne '3' -or !$nodes -or !$nodes.Current.IsEnabled) { return }
        $items = $nodes.FindAll([System.Windows.Automation.TreeScope]::Children,
            [System.Windows.Automation.PropertyCondition]::new(
             [System.Windows.Automation.AutomationElement]::ControlTypeProperty,[System.Windows.Automation.ControlType]::ListItem))
        if ($items.Count -ne 3) { return }
        $wanted = @('VLESS-local-fixture','REALITY-local-fixture','UPPER-local-fixture')
        foreach ($label in $wanted) {
            $matching = @($items | Where-Object {
                $text = Find-Ui $_ ([System.Windows.Automation.AutomationElement]::NameProperty) ($label + ' · diagnostic-fixture.invalid:443')
                $_.Current.Name -like ("*" + $label + "*") -or $null -ne $text
            })
            if ($matching.Count -ne 1) { return }
        }
        $count
    }
    Write-Host 'PASS: installed WPF shows all three mixed-case VLESS profiles after close, relaunch and explicit authorization'
    Import-ThroughDialog $valid
    Assert-Feedback 'Профиль импортирован и выбран. Подключение можно запустить вручную.'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Import initiated an unsolicited connect' }
    Write-Host 'PASS: installed WPF window imported and selected a local profile without connecting'

    Import-ThroughDialog $valid
    Assert-Feedback 'Профиль с таким именем уже есть. Выберите его или переименуйте файл.'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Duplicate import initiated a connect' }
    Write-Host 'PASS: installed WPF duplicate feedback retained the one selected profile without connecting'
    Import-ThroughDialog $invalid
    Assert-Feedback 'Проверьте формат WireGuard и имя файла (1–15 латинских букв, цифр, _ или -).'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Malformed import initiated a connect' }
    Write-Host 'PASS: installed WPF malformed-file feedback omitted input and retained the one selected profile without connecting'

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

    # From the same installed WPF entry point, exercise only the read-only
    # guest readiness gate. This disposable job has no prepared Windows VM.
    Invoke-Button (Find-Id $window 'SpaceNav')
    $add = Wait-Ui 'enabled AI Space Add app' {
        $control = Find-Id $window 'SpaceAddApp'
        if ($control -and $control.Current.IsEnabled) { $control }
    }
    Invoke-Button $add
    $null = Wait-Ui 'AI Space explains unavailable guest' {
        $label = Find-Id $window 'SpaceAppsStatus'
        if ($label -and $label.Current.Name -in @('Сначала откройте пространство.',
            'Нужны средства управления Hyper-V.', 'Гостевая среда пока недоступна.')) { $label }
    }
    Write-Host 'PASS: installed AI Space Add app reports unavailable guest without opening a console or launching an app'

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
) {
        throw 'Missing fixed-format pinned loopback VLESS fixture'
    }
    # The app keeps the normal user flow; remove the link from the child GUI environment.
    Remove-Item Env:NEXUS_UI_FIXTURE_LINK
    Open-InstalledHub
    $auth = Wait-Ui 'ordinary authorization' {
        $element = Find-Id $window 'AuthorizeButton'
        if ($element -and $element.Current.IsEnabled) { $element }
    }
    Invoke-Button $auth
    Open-SubscriptionInput $link
    Invoke-SubscriptionButton 'Загрузить серверы'
    Assert-Feedback 'Подписка сохранена. Подключение ещё не проверено.'
    $list = Wait-Ui 'one rendered pinned VLESS profile' {
        $count = Find-Id $window 'NodeCount'
        $nodes = Find-Id $window 'Nodes'
        if ($count -and $count.Current.Name -eq '1' -and $nodes -and $nodes.Current.IsEnabled) { $nodes }
    }
    $selectionPattern = $list.GetCurrentPattern([System.Windows.Automation.SelectionPattern]::Pattern)
    if (@($selectionPattern.Current.GetSelection()).Count -ne 0) { throw 'Import selected a profile automatically' }
    $row = $list.FindFirst([System.Windows.Automation.TreeScope]::Children,
        [System.Windows.Automation.PropertyCondition]::new(
            [System.Windows.Automation.AutomationElement]::ControlTypeProperty,[System.Windows.Automation.ControlType]::ListItem))
    if (!$row) { throw 'Pinned local profile did not render' }
    $row.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select()
    Send-FixtureSignal 'imported'
    Wait-FixtureSignal 'allow-connect'
    $power = Wait-Ui 'installed connect button' {
        $button = Find-Id $window 'VpnPower'
        if ($button -and $button.Current.IsEnabled) { $button }
    }
    Invoke-Button $power
    $dialog = Wait-Ui 'normal installed consent dialog' {
        $candidates = @([VpnHubDialogs]::Inspect($mainHandle, $gui.Id) |
            Where-Object { ($_.Owned -or $_.OnAppThread) -and $_.Visible -and $_.Dialog })
        if ($candidates.Count -gt 1) { throw 'Multiple possible VPN dialogs' }
        if ($candidates.Count -eq 1) {
            $candidate = [System.Windows.Automation.AutomationElement]::FromHandle($candidates[0].Handle)
            $prompt = 'Запустить экспериментальный системный VPN через выбранный сервер? Закройте другие VPN и AI Space. При сбое возможен возврат обычной сети: Kill Switch ещё не подтверждён. Проверка узла отправит HTTPS-запрос к gstatic.com.'
            if (Find-Ui $candidate ([System.Windows.Automation.AutomationElement]::NameProperty) $prompt) { $candidate }
        }
    }
    $dialogHandle = [IntPtr]$dialog.Current.NativeWindowHandle
    $null = Wait-Ui 'approve ordinary consent on owned fixture' {
        [VpnHubDialogs]::RespondToVpnConsent($mainHandle, $dialogHandle, $gui.Id, $true)
    }
    $null = Wait-Ui 'installed UI reports confirmed Xray TUN' {
        $h = Find-Id $window 'VpnHeadline'
        if ($h -and $h.Current.Name -eq 'Xray TUN активен') { $h }
    }
    Send-FixtureSignal 'connected'
    Wait-FixtureSignal 'allow-disconnect'
    $power = Wait-Ui 'installed disconnect button' {
        $button = Find-Id $window 'VpnPower'
        if ($button -and $button.Current.IsEnabled) { $button }
    }
    Invoke-Button $power
    $null = Wait-Ui 'installed UI reports disconnected' {
        $h = Find-Id $window 'VpnHeadline'
        if ($h -and $h.Current.Name -eq 'Отключено') { $h }
    }
    Send-FixtureSignal 'disconnected'
    Wait-FixtureSignal 'allow-uninstall'
}
if ($env:NEXUS_UI_FIXTURE_STATE) {
    try { Test-PrivateInstalledTrafficUi }
    finally {
        if ($gui -and !$gui.HasExited) {
            $null = $gui.CloseMainWindow()
            if (!$gui.WaitForExit(3000)) { $gui.Kill(); $gui.WaitForExit() }
        }
    }
    return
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
    Open-InstalledHub
    Test-InstalledVlessImport
    # Keep the existing WireGuard scenario independent of the VLESS selection.
    # The service and persisted catalogue survive this normal window restart.
    if (!$gui.CloseMainWindow() -or !$gui.WaitForExit(10000)) { throw 'VLESS fixture window did not close normally' }
    Open-InstalledHub
    # A new WPF process intentionally has no privileged broker session.
    # Reauthorize explicitly, just as a user would; never trigger a startup UAC prompt.
    $auth = Wait-Ui 'explicit authorization in relaunched window' {
        $element = Find-Id $window 'AuthorizeButton'
        if ($element -and $element.Current.IsEnabled) { $element }
    }
    Invoke-Button $auth
    $null = Wait-Ui 'all three installed catalogue rows after relaunch and explicit authorization' {
        $count = Find-Id $window 'NodeCount'
        $nodes = Find-Id $window 'Nodes'
        if (!$count -or $count.Current.Name -ne '3' -or !$nodes -or !$nodes.Current.IsEnabled) { return }
        $items = $nodes.FindAll([System.Windows.Automation.TreeScope]::Children,
            [System.Windows.Automation.PropertyCondition]::new(
             [System.Windows.Automation.AutomationElement]::ControlTypeProperty,[System.Windows.Automation.ControlType]::ListItem))
        if ($items.Count -ne 3) { return }
        $wanted = @('VLESS-local-fixture','REALITY-local-fixture','UPPER-local-fixture')
        foreach ($label in $wanted) {
            $matching = @($items | Where-Object {
                $text = Find-Ui $_ ([System.Windows.Automation.AutomationElement]::NameProperty) ($label + ' · diagnostic-fixture.invalid:443')
                $_.Current.Name -like ("*" + $label + "*") -or $null -ne $text
            })
            if ($matching.Count -ne 1) { return }
        }
        $count
    }
    Write-Host 'PASS: installed WPF shows all three mixed-case VLESS profiles after close, relaunch and explicit authorization'
    Import-ThroughDialog $valid
    Assert-Feedback 'Профиль импортирован и выбран. Подключение можно запустить вручную.'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Import initiated an unsolicited connect' }
    Write-Host 'PASS: installed WPF window imported and selected a local profile without connecting'

    Import-ThroughDialog $valid
    Assert-Feedback 'Профиль с таким именем уже есть. Выберите его или переименуйте файл.'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Duplicate import initiated a connect' }
    Write-Host 'PASS: installed WPF duplicate feedback retained the one selected profile without connecting'
    Import-ThroughDialog $invalid
    Assert-Feedback 'Проверьте формат WireGuard и имя файла (1–15 латинских букв, цифр, _ или -).'
    Assert-Selection 'статус не проверен'
    if (Test-Path -LiteralPath $marker) { throw 'Malformed import initiated a connect' }
    Write-Host 'PASS: installed WPF malformed-file feedback omitted input and retained the one selected profile without connecting'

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

    # From the same installed WPF entry point, exercise only the read-only
    # guest readiness gate. This disposable job has no prepared Windows VM.
    Invoke-Button (Find-Id $window 'SpaceNav')
    $add = Wait-Ui 'enabled AI Space Add app' {
        $control = Find-Id $window 'SpaceAddApp'
        if ($control -and $control.Current.IsEnabled) { $control }
    }
    Invoke-Button $add
    $null = Wait-Ui 'AI Space explains unavailable guest' {
        $label = Find-Id $window 'SpaceAppsStatus'
        if ($label -and $label.Current.Name -in @('Сначала откройте пространство.',
            'Нужны средства управления Hyper-V.', 'Гостевая среда пока недоступна.')) { $label }
    }
    Write-Host 'PASS: installed AI Space Add app reports unavailable guest without opening a console or launching an app'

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
