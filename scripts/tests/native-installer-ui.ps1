param([Parameter(Mandatory=$true)][string]$Installer)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    [Diagnostics.Process]::GetCurrentProcess().SessionId -eq 0) {
    throw 'Interactive disposable GitHub Windows runner required'
}
Add-Type -AssemblyName System.Drawing, UIAutomationClient, UIAutomationTypes
Add-Type -ReferencedAssemblies System.Drawing -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Text;

public static class NexusSetupUi {
    delegate bool Callback(IntPtr window, IntPtr param);
    [StructLayout(LayoutKind.Sequential)] struct Rect { public int Left, Top, Right, Bottom; }
    [StructLayout(LayoutKind.Sequential)] struct ThreadInfo {
        public int Size, Flags;
        public IntPtr Active, Focus, Capture, Menu, MoveSize, Caret;
        public Rect CaretRect;
    }
    [DllImport("user32.dll")] static extern bool EnumWindows(Callback callback, IntPtr param);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, Callback callback, IntPtr param);
    [DllImport("user32.dll")] public static extern IntPtr GetShellWindow();
    [DllImport("user32.dll")] static extern IntPtr GetParent(IntPtr window);
    [DllImport("user32.dll")] public static extern int GetDlgCtrlID(IntPtr window);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out int pid);
    [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr window);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")] static extern bool GetGUIThreadInfo(uint thread, ref ThreadInfo info);
    [DllImport("user32.dll")] public static extern uint GetDpiForWindow(IntPtr window);
    [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr window, IntPtr dc, uint flags);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr window);
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr window, StringBuilder text, int capacity);
    [DllImport("user32.dll", EntryPoint="SendMessageTimeoutW", CharSet=CharSet.Unicode)]
    static extern IntPtr GetControlText(IntPtr hwnd, uint msg, IntPtr count, StringBuilder text, uint flags, uint ms, out IntPtr result);
    [DllImport("user32.dll", EntryPoint="SendMessageTimeoutW")]
    static extern IntPtr Send(IntPtr hwnd, uint msg, IntPtr wp, IntPtr lp, uint flags, uint ms, out IntPtr result);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr hwnd, uint msg, IntPtr wp, IntPtr lp);
    [DllImport("advapi32.dll", SetLastError=true)] static extern bool OpenProcessToken(IntPtr process, uint access, out IntPtr token);
    [DllImport("advapi32.dll", SetLastError=true)] static extern bool GetTokenInformation(IntPtr token, int type, IntPtr buffer, int length, out int used);
    [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(uint access, bool inherit, int pid);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);

    public static int Pid(IntPtr window) {
        int pid; GetWindowThreadProcessId(window, out pid); return pid;
    }
    public static IntPtr[] Visible(int pid, IntPtr parent) {
        var list = new List<IntPtr>();
        Callback add = (window, _) => {
            if (IsWindowVisible(window) && Pid(window) == pid) list.Add(window);
            return list.Count < 256;
        };
        if (parent == IntPtr.Zero) EnumWindows(add, IntPtr.Zero);
        else EnumChildWindows(parent, add, IntPtr.Zero);
        return list.ToArray();
    }
    public static string Text(IntPtr window) {
        var text = new StringBuilder(512);
        IntPtr result;
        GetControlText(window, 0xD, (IntPtr)text.Capacity, text, 2, 200, out result);
        return text.ToString().Replace("&", "");
    }
    public static string Kind(IntPtr window) {
        var text = new StringBuilder(64);
        GetClassName(window, text, text.Capacity);
        return text.ToString();
    }
    public static void Click(IntPtr button) {
        if (Kind(button) != "Button" || !IsWindowVisible(button) || !IsWindowEnabled(button) ||
            !PostMessage(button, 0xF5, IntPtr.Zero, IntPtr.Zero)) throw new InvalidOperationException("Button unavailable");
    }
    public static int Check(IntPtr box) {
        IntPtr state;
        if (Send(box, 0xF0, IntPtr.Zero, IntPtr.Zero, 2, 1500, out state) == IntPtr.Zero)
            throw new InvalidOperationException("Checkbox did not respond");
        return state.ToInt32();
    }
    public static bool Focus(IntPtr button) {
        IntPtr result;
        var dialog = GetParent(button);
        if (Send(dialog, 0x28, button, (IntPtr)1, 2, 1500, out result) == IntPtr.Zero) return false;
        return HasFocus(button);
    }
    public static bool HasFocus(IntPtr button) {
        int pid;
        var info = new ThreadInfo { Size = Marshal.SizeOf(typeof(ThreadInfo)) };
        return GetGUIThreadInfo(GetWindowThreadProcessId(button, out pid), ref info) && info.Focus == button;
    }
    public static bool Within(IntPtr window, IntPtr control) {
        Rect outer, inner;
        return GetWindowRect(window, out outer) && GetWindowRect(control, out inner) &&
            inner.Left >= outer.Left && inner.Right <= outer.Right &&
            inner.Top >= outer.Top && inner.Bottom <= outer.Bottom;
    }
    public static void Capture(IntPtr window, string output) {
        Rect bounds;
        if (!GetWindowRect(window, out bounds)) throw new InvalidOperationException("Window bounds unavailable");
        using (var bitmap = new Bitmap(bounds.Right - bounds.Left, bounds.Bottom - bounds.Top))
        using (var graphics = Graphics.FromImage(bitmap)) {
            var dc = graphics.GetHdc();
            bool captured;
            try { captured = PrintWindow(window, dc, 2); }
            finally { graphics.ReleaseHdc(dc); }
            if (!captured) throw new InvalidOperationException("Installer capture failed");
            var colors = new HashSet<int>();
            for (int y = 0; y < bitmap.Height; y += 13)
                for (int x = 0; x < bitmap.Width; x += 13) colors.Add(bitmap.GetPixel(x, y).ToArgb());
            if (colors.Count < 5) throw new InvalidOperationException("Installer capture is blank");
            bitmap.Save(output, ImageFormat.Png);
        }
    }

    public sealed class TokenInfo {
        public bool Elevated;
        public string Integrity, User;
    }
    public static TokenInfo Token(int pid) {
        IntPtr process = OpenProcess(0x1000, false, pid);
        if (process == IntPtr.Zero) throw new InvalidOperationException("Cannot query process");
        try {
            IntPtr token;
            if (!OpenProcessToken(process, 8, out token))
                throw new InvalidOperationException("Cannot query process token");
            var buffer = Marshal.AllocHGlobal(256);
            try {
                int size;
                const int elevationSize = sizeof(int);
                if (!GetTokenInformation(token, 20, buffer, elevationSize, out size))
                    throw new InvalidOperationException("TokenElevation Win32 error: " + Marshal.GetLastWin32Error());
                bool elevated = Marshal.ReadInt32(buffer) != 0;
                GetTokenInformation(token, 25, IntPtr.Zero, 0, out size);
                if (size <= 0 || size > 256 || !GetTokenInformation(token, 25, buffer, size, out size))
                    throw new InvalidOperationException("TokenIntegrityLevel Win32 error: " + Marshal.GetLastWin32Error());
                using (var identity = new WindowsIdentity(token)) {
                    return new TokenInfo { Elevated = elevated,
                        Integrity = new SecurityIdentifier(Marshal.ReadIntPtr(buffer)).Value,
                        User = identity.User.Value };
                }
            } finally { Marshal.FreeHGlobal(buffer); CloseHandle(token); }
        } finally { CloseHandle(process); }
    }
}
'@
[NexusSetupUi]::SetProcessDPIAware() | Out-Null

$installRoot = Join-Path $env:ProgramFiles 'NEXUS Native'
$desktop = Join-Path $installRoot (Join-Path 'native' 'NEXUS-Desktop.exe')
$installerPath = (Resolve-Path -LiteralPath $Installer).Path
$screens = (New-Item -ItemType Directory -Path 'native-installer-screens' -Force).FullName
$service = 'NexusNativeController'
if ((Test-Path -LiteralPath $installRoot) -or (Get-Service $service -ErrorAction SilentlyContinue) -or
    (Get-Process NEXUS-Desktop -ErrorAction SilentlyContinue)) { throw 'Expected a clean installer runner' }

function Wait-Ui([scriptblock]$Find, [string]$Phase, [int]$Seconds = 30) {
    $clock = [Diagnostics.Stopwatch]::StartNew()
    do {
        $value = & $Find
        if ($value) { return $value }
        Start-Sleep -Milliseconds 80
    } while ($clock.Elapsed.TotalSeconds -lt $Seconds)
    throw "Timeout: $Phase"
}
function Get-Control([IntPtr]$Window,[int]$Owner,[string]$Name,[string]$Class) {
    foreach ($control in [NexusSetupUi]::Visible($Owner,$Window)) {
        if ([NexusSetupUi]::Kind($control) -eq $Class -and [NexusSetupUi]::Text($control) -like $Name) {
            return $control
        }
    }
}
function Start-Setup {
    $process = Start-Process -FilePath $installerPath -PassThru
    try {
        $window = Wait-Ui {
            foreach ($handle in [NexusSetupUi]::Visible($process.Id,[IntPtr]::Zero)) {
                if ([NexusSetupUi]::Text($handle) -eq 'Установка NEXUS' -and
                    (Get-Control $handle $process.Id 'Установка NEXUS' 'Static')) { return $handle }
            }
        } 'Russian installer welcome'
        return @{Process=$process; Window=$window; Id=$process.Id}
    } catch { if (!$process.HasExited) { $process.Kill() }; throw }
}
function Click-Control($Setup,[string]$Name) {
    $control = Wait-Ui { Get-Control $Setup.Window $Setup.Id $Name 'Button' } "button $Name"
    [NexusSetupUi]::Click($control)
}
function Find-Dialog($Setup,[string]$Text) {
    # Message-box button IDs are independent of the runner OS language.
    foreach ($window in [NexusSetupUi]::Visible($Setup.Id,[IntPtr]::Zero)) {
        if ($window -eq $Setup.Window -or [NexusSetupUi]::Kind($window) -ne '#32770') { continue }
        if (!(Get-Control $window $Setup.Id $Text 'Static')) { continue }
        return $window
    }
}
function Click-DialogId([IntPtr]$Window,[int]$Id,[switch]$SingleAck) {
    $owner = [NexusSetupUi]::Pid($Window)
    if (!$owner -or [NexusSetupUi]::Kind($Window) -ne '#32770') { throw 'Unexpected installer modal' }
    $button = Wait-Ui {
        $buttons = @([NexusSetupUi]::Visible($owner,$Window) | Where-Object {
            [NexusSetupUi]::Kind($_) -eq 'Button' -and [NexusSetupUi]::IsWindowEnabled($_)
        })
        $expected = @($buttons | Where-Object { [NexusSetupUi]::GetDlgCtrlID($_) -eq $Id })
        if ($expected.Count -eq 1) { return $expected[0] }
        # The localized informational fallback has exactly one acknowledgement.
        # Never use this for Yes/No, abort, or other multi-action dialogs.
        if ($SingleAck -and $Id -eq 1 -and $expected.Count -eq 0 -and $buttons.Count -eq 1) {
            Write-Host ('Single acknowledgement control ID: ' + [NexusSetupUi]::GetDlgCtrlID($buttons[0]))
            return $buttons[0]
        }
    } "installer modal action $Id" 8
    [NexusSetupUi]::Click($button)
}
function Save-Wizard([IntPtr]$Window,[string]$Name) {
    [NexusSetupUi]::Capture($Window,(Join-Path $screens "$Name.png"))
}
function Assert-NoDesktop([string]$Phase) {
    Start-Sleep -Milliseconds 700
    if (Get-Process NEXUS-Desktop -ErrorAction SilentlyContinue) { throw "NEXUS unexpectedly launched: $Phase" }
}
function Assert-Exit($Process,[bool]$Successful) {
    if (!$Process.WaitForExit(30000) -or (($Process.ExitCode -eq 0) -ne $Successful)) {
        throw 'Unexpected installer exit'
    }
}
function Remove-InstalledNexus {
    $uninstaller = Join-Path $installRoot 'Uninstall.exe'
    if (Test-Path -LiteralPath $uninstaller) {
        Assert-Exit (Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru) $true
    }
    if ((Test-Path -LiteralPath $installRoot) -or (Get-Service $service -ErrorAction SilentlyContinue)) {
        throw 'Installer UI fixture did not uninstall cleanly'
    }
    Assert-NoDesktop 'uninstall'
}
function Show-Finish($Setup,[string]$Mode) {
    Click-Control $Setup 'Установить'
    if ($Mode -eq 'checked') {
        $progress = Wait-Ui { Get-Control $Setup.Window $Setup.Id 'Копирование файлов и настройка службы Windows.' 'Static' } 'install progress'
        if (![NexusSetupUi]::Within($Setup.Window,$progress)) { throw 'Progress heading clipped' }
        Save-Wizard $Setup.Window 'progress'
    }
    $box = Wait-Ui { Get-Control $Setup.Window $Setup.Id 'Запустить NEXUS' 'Button' } 'finish checkbox' 60
    $title = Get-Control $Setup.Window $Setup.Id 'NEXUS установлен' 'Static'
    if (!$title -or ![NexusSetupUi]::Within($Setup.Window,$title) -or
        ![NexusSetupUi]::Within($Setup.Window,$box) -or [NexusSetupUi]::Check($box) -ne 1) {
        throw 'Expected a visible, checked-by-default finish checkbox'
    }
    [NexusSetupUi]::SetForegroundWindow($Setup.Window) | Out-Null
    if (![NexusSetupUi]::Focus($box)) {
        [System.Windows.Automation.AutomationElement]::FromHandle($box).SetFocus()
        if (![NexusSetupUi]::HasFocus($box)) { throw 'Finish checkbox could not receive keyboard focus' }
    }
    Save-Wizard $Setup.Window "finish-$Mode-default"
    return $box
}
function Assert-NoActiveVpn {
    $pipe = New-Object IO.Pipes.NamedPipeClientStream('.', 'NexusNativeController.v1', [IO.Pipes.PipeDirection]::InOut,
        [IO.Pipes.PipeOptions]::Asynchronous, [Security.Principal.TokenImpersonationLevel]::Identification)
    try {
        $pipe.Connect(5000)
        $utf8 = New-Object Text.UTF8Encoding($false)
        $writer = New-Object IO.StreamWriter($pipe,$utf8,4096,$true)
        $reader = New-Object IO.StreamReader($pipe,$utf8,$false,4096,$true)
        $writer.WriteLine('{"path":"api/vpn-tun","method":"POST","body":{"action":"state"}}')
        $writer.Flush()
        $line = $reader.ReadLineAsync()
        if (!$line.Wait(5000) -or !$line.Result) { throw 'Controller state unavailable after Finish' }
        $reply = $line.Result | ConvertFrom-Json
        if ($reply.status -ne 200 -or $reply.body.active -ne $false -or $reply.body.adapter -ne $false) {
            throw 'Unexpected VPN activation after Finish'
        }
    } finally { $pipe.Dispose() }
}
function Test-CheckedLaunch($Setup) {
    $shell = [NexusSetupUi]::GetShellWindow()
    $shellToken = $null
    if ($shell -ne [IntPtr]::Zero) {
        $shellPid = [NexusSetupUi]::Pid($shell)
        $shellToken = [NexusSetupUi]::Token($shellPid)
        $ordinaryShell = !$shellToken.Elevated -and $shellToken.Integrity -eq 'S-1-16-8192' -and
            (Get-Process -Id $shellPid).SessionId -eq $Setup.Process.SessionId
    } else { $ordinaryShell = $false }

    Write-Host "Eligible ordinary shell in the installer session: $ordinaryShell"
    Click-Control $Setup 'Готово'
    if ($ordinaryShell) {
        $gui = Wait-Ui {
            if (Find-Dialog $Setup 'Откройте NEXUS через меню*') { throw 'Safe fallback appeared despite an eligible shell' }
            $processes = @(Get-Process NEXUS-Desktop -ErrorAction SilentlyContinue)
            if ($processes.Count -gt 1) { throw 'Finish launched multiple desktop processes' }
            if ($processes.Count -eq 1 -and $processes[0].MainWindowHandle -ne 0) { return $processes[0] }
        } 'installed app launched by Finish'
        $token = [NexusSetupUi]::Token($gui.Id)
        if ($token.Elevated -or $token.Integrity -ne 'S-1-16-8192' -or $token.User -ne $shellToken.User -or
            $gui.SessionId -ne $Setup.Process.SessionId -or $gui.Path -ne $desktop) {
            throw 'Finish launched outside the verified ordinary interactive user token'
        }
        Assert-Exit $Setup.Process $true
        if (@(Get-Process NEXUS-Desktop).Count -ne 1) { throw 'Expected one installed desktop process' }
        Assert-NoActiveVpn
        if (!$gui.CloseMainWindow() -or !$gui.WaitForExit(10000)) { throw 'Desktop did not close normally' }
        Write-Host 'PASS: checked Finish opened the real installed app once with the medium, non-elevated shell user token in the same interactive session'
    } else {
        $fallback = Wait-Ui {
            Find-Dialog $Setup 'Откройте NEXUS через меню*'
        } 'localized Start menu fallback'
        Save-Wizard $fallback 'finish-start-menu-fallback'
        Click-DialogId $fallback 1 -SingleAck
        Assert-Exit $Setup.Process $true
        Assert-NoDesktop 'checked Finish without ordinary shell'
        Write-Host 'UNVERIFIED: checked Finish launch under an ordinary user; this runner has no eligible interactive shell. PASS: localized fallback and no elevated launch.'
    }
}


$setup = $null
$occupiedPath = $false
try {
    $setup = Start-Setup
    $dpi = [NexusSetupUi]::GetDpiForWindow($setup.Window)
    if ($dpi -lt 96) { throw 'Could not measure installer DPI' }
    Write-Host "Installer UI actual window DPI: $dpi (96 = 100%, 144 = 150%)"
    if ($dpi -ne 144) { Write-Host 'UNVERIFIED: actual 150% installer rendering was not exercised on this desktop' }
    Save-Wizard $setup.Window 'welcome'
    $null = Show-Finish $setup 'checked'
    Test-CheckedLaunch $setup
    $setup = $null
    if (Test-Path -LiteralPath (Join-Path $installRoot 'NexusInstallerLaunch.exe')) { throw 'Launch helper survived exit' }
    Remove-InstalledNexus
    Write-Host 'PASS: uninstall after checked Finish did not launch the desktop'

    $setup = Start-Setup
    $check = Show-Finish $setup 'unchecked'
    [NexusSetupUi]::Click($check)
    $null = Wait-Ui { if ([NexusSetupUi]::Check($check) -eq 0) { return $true } } 'unchecked finish control'
    Save-Wizard $setup.Window 'finish-unchecked'
    Click-Control $setup 'Готово'
    Assert-Exit $setup.Process $true
    $setup = $null
    Assert-NoDesktop 'unchecked Finish'
    Remove-InstalledNexus
    Write-Host 'PASS: unchecked Finish and uninstall did not launch the desktop'

    $setup = Start-Setup
    Click-Control $setup 'Отмена'
    $confirm = Wait-Ui { Find-Dialog $setup 'Вы действительно хотите отменить установку*' } 'cancel confirmation'
    Click-DialogId $confirm 6
    Assert-Exit $setup.Process $false
    $setup = $null
    Assert-NoDesktop 'cancel'
    if (Test-Path -LiteralPath $installRoot) { throw 'Cancelled welcome installed files' }
    Write-Host 'PASS: cancelled welcome did not install or launch NEXUS'

    # A test-owned ordinary file at the expected directory makes creation fail before deployment.
    [IO.File]::WriteAllText($installRoot,'NEXUS installer test fixture')
    $occupiedPath = $true
    $setup = Start-Setup
    Click-Control $setup 'Установить'
    $failed = Wait-Ui { Get-Control $setup.Window $setup.Id 'Установка прервана' 'Static' } 'installation failure'
    if (Get-Control $setup.Window $setup.Id 'Запустить NEXUS' 'Button') { throw 'Failed install offered desktop launch' }
    Save-Wizard $setup.Window 'failed'
    $dismiss = Wait-Ui {
        foreach ($label in @('Закрыть*','Отмена')) {
            $candidate = Get-Control $setup.Window $setup.Id $label 'Button'
            if ($candidate -and [NexusSetupUi]::IsWindowEnabled($candidate)) { return $candidate }
        }
    } 'enabled dismissal on the aborted install page'
    [NexusSetupUi]::Click($dismiss)
    $null = Wait-Ui {
        if ($setup.Process.HasExited) { return $true }
        $abortConfirm = Find-Dialog $setup 'Вы действительно хотите отменить установку*'
        if ($abortConfirm) {
            Click-DialogId $abortConfirm 6
            return $true
        }
    } 'aborted install dismissed'
    Assert-Exit $setup.Process $false
    $setup = $null
    Assert-NoDesktop 'failure'
    Remove-Item -LiteralPath $installRoot
    $occupiedPath = $false
    Write-Host 'PASS: controlled installation failure did not offer or launch NEXUS'

    Assert-Exit (Start-Process -FilePath $installerPath -ArgumentList '/S' -Wait -PassThru) $true
    if (!(Get-Service $service) -or !(Test-Path -LiteralPath $desktop)) { throw 'Silent install incomplete' }
    Assert-NoDesktop 'silent installation'
    Remove-InstalledNexus
    Write-Host 'PASS: silent install and uninstall did not launch NEXUS'
} catch {
    if ($setup -and !$setup.Process.HasExited) {
        try {
            Save-Wizard $setup.Window 'interrupted'
            $buttons = foreach ($control in [NexusSetupUi]::Visible($setup.Id,$setup.Window)) {
                if ([NexusSetupUi]::Kind($control) -eq 'Button') { [NexusSetupUi]::Text($control) }
            }
            Write-Host ('Visible wizard buttons: ' + ($buttons -join ' | '))
        } catch { Write-Host 'Interrupted window capture unavailable' }
    }
    throw
} finally {
    if ($setup -and !$setup.Process.HasExited) { $setup.Process.Kill() }
    foreach ($gui in @(Get-Process NEXUS-Desktop -ErrorAction SilentlyContinue)) {
        if ($gui.Path -eq $desktop -and (!$gui.CloseMainWindow() -or !$gui.WaitForExit(5000))) { $gui.Kill() }
    }
    if ($occupiedPath -and (Test-Path -LiteralPath $installRoot -PathType Leaf)) {
        Remove-Item -LiteralPath $installRoot
    }
    Remove-InstalledNexus
}
