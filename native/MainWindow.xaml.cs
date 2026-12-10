using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Threading;
using System.Text.Json;
using System.Threading.Tasks;
using System.Windows;
using Microsoft.Win32;

namespace Nexus.Desktop;
public partial class MainWindow : Window
{
    private string previousId = "";
    private bool busy, prepared, hyperv, admin, ready;
    private string currentPage = "vpn";
    private bool chooseSpaceServer;
    private string spaceStatus = "Состояние пространства не проверено";
    private sealed record VpnProfile(string Name, string Label, bool Connected);
    private sealed record Node(string Id, string Label)
    {
        // Provider label only; not a verified exit location.
        private string Code => Label.Contains("🇩🇪") || Label.Contains("Германия", StringComparison.OrdinalIgnoreCase) || Label.Contains("Germany", StringComparison.OrdinalIgnoreCase) ? "DE" :
            Label.Contains("🇳🇱") || Label.Contains("Нидерланды", StringComparison.OrdinalIgnoreCase) || Label.Contains("Netherlands", StringComparison.OrdinalIgnoreCase) ? "NL" :
            Label.Contains("🇫🇮") || Label.Contains("Финляндия", StringComparison.OrdinalIgnoreCase) || Label.Contains("Finland", StringComparison.OrdinalIgnoreCase) ? "FI" :
            Label.Contains("🇵🇱") || Label.Contains("Польша", StringComparison.OrdinalIgnoreCase) || Label.Contains("Poland", StringComparison.OrdinalIgnoreCase) ? "PL" : "";
        public string Region => Code switch { "DE" => "Германия", "NL" => "Нидерланды", "FI" => "Финляндия", "PL" => "Польша", _ => "Сервер провайдера" };
        public string RegionFallback => Code == "" ? "VPN" : "";
        public System.Windows.Media.Brush FlagBrush
        {
            get
            {
                string[] colors = Code switch { "DE" => new[] { "#161616", "#D62D31", "#F4C74D" }, "NL" => new[] { "#B63043", "#F1F3F6", "#234C9D" }, "PL" => new[] { "#F5F5F5", "#F5F5F5", "#DC3553" }, _ => Array.Empty<string>() };
                if (Code == "FI")
                {
                    var group = new System.Windows.Media.DrawingGroup();
                    group.Children.Add(new System.Windows.Media.GeometryDrawing(System.Windows.Media.Brushes.White, null, new System.Windows.Media.RectangleGeometry(new Rect(0,0,37,26))));
                    group.Children.Add(new System.Windows.Media.GeometryDrawing(new System.Windows.Media.SolidColorBrush(System.Windows.Media.Color.FromRgb(34,65,132)), null, new System.Windows.Media.RectangleGeometry(new Rect(0,10,37,6))));
                    group.Children.Add(new System.Windows.Media.GeometryDrawing(new System.Windows.Media.SolidColorBrush(System.Windows.Media.Color.FromRgb(34,65,132)), null, new System.Windows.Media.RectangleGeometry(new Rect(10,0,6,26))));
                    return new System.Windows.Media.DrawingBrush(group);
                }
                if (Code == "PL") return new System.Windows.Media.LinearGradientBrush { StartPoint=new Point(0,0), EndPoint=new Point(0,1), GradientStops=new System.Windows.Media.GradientStopCollection { new System.Windows.Media.GradientStop(System.Windows.Media.Colors.White,0), new System.Windows.Media.GradientStop(System.Windows.Media.Colors.White,.499), new System.Windows.Media.GradientStop(System.Windows.Media.Color.FromRgb(220,53,83),.5), new System.Windows.Media.GradientStop(System.Windows.Media.Color.FromRgb(220,53,83),1) } };
                if (colors.Length == 0) return new System.Windows.Media.SolidColorBrush(System.Windows.Media.Color.FromRgb(27,60,72));
                var brush = new System.Windows.Media.LinearGradientBrush { StartPoint = new Point(0,0), EndPoint = new Point(0,1) };
                for (int i=0;i<3;i++) {
                    var color = (System.Windows.Media.Color)System.Windows.Media.ColorConverter.ConvertFromString(colors[i]);
                    brush.GradientStops.Add(new System.Windows.Media.GradientStop(color,i/3.0));
                    brush.GradientStops.Add(new System.Windows.Media.GradientStop(color,(i+1)/3.0-.001));
                }
                return brush;
            }
        }
    }
    private readonly System.Windows.Threading.DispatcherTimer tunTimer = new() { Interval = TimeSpan.FromSeconds(5) };
    private bool pollingTun, wireGuardStatusConfirmed;
    private readonly OrdinaryVpnConnection ordinaryVpn = new();
    private readonly System.Windows.Controls.TextBlock spaceAppsStatus;
    private readonly System.Windows.Controls.Button spaceAddApp;
    private readonly FrameworkElement spaceAppsHeading;
    private string? vpnConnectionNotice;
    public MainWindow()
    {
        InitializeComponent();
        var apps = (System.Windows.Controls.StackPanel)AppsPanel.Child;
        var title = (System.Windows.Controls.StackPanel)apps.Children[0];
        // The original 24px header and 14px gap have a combined 38px budget.
        // Let the larger action use six pixels of the card inset and retain four before the tiles.
        var header = new System.Windows.Controls.DockPanel { Margin = new Thickness(0, -6, 0, 4) };
        title.Margin = new Thickness(0);
        title.VerticalAlignment = VerticalAlignment.Center;
        spaceAppsHeading = title;
        apps.Children.RemoveAt(0);
        var spaceApps = new SpaceAppsEntry();
        System.Windows.Controls.DockPanel.SetDock(spaceApps, System.Windows.Controls.Dock.Right);
        header.Children.Add(spaceApps);
        header.Children.Add(title);
        apps.Children.Insert(0, header);
        spaceAppsStatus = (System.Windows.Controls.TextBlock)apps.Children[apps.Children.Count - 1];
        spaceAppsStatus.Text = "Мои приложения хранятся в гостевой Windows.";
        System.Windows.Automation.AutomationProperties.SetAutomationId(spaceAppsStatus, "SpaceAppsStatus");
        System.Windows.Automation.AutomationProperties.SetLiveSetting(spaceAppsStatus, System.Windows.Automation.AutomationLiveSetting.Polite);
        spaceAddApp = spaceApps.AddApp;
        spaceAddApp.Click += AddSpaceAppClick;
        ordinaryVpn.Changed += RenderVpnConnection;
        tunTimer.Tick += async (_,_) =>
        {
            if (busy || pollingTun || currentPage != "vpn" ||
                ordinaryVpn.Snapshot is not { IsIdle: false, Occupied: false }) return;
            pollingTun = true;
            try { await RefreshTunState(); }
            finally { pollingTun = false; }
        };
    }

    private static string Str(JsonElement e, string key) => e.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() ?? "" : "";
    private static bool Bool(JsonElement e, string key) => e.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.True;
    private Task<JsonElement> Api(object body) => Request("api/desktop-space", HttpMethod.Post, body);
    private readonly ControllerTransport controller = new();
    private Task<JsonElement> Request(string path, HttpMethod method, object? body = null) => controller.Request(path, method, body);
    private void OnLoaded(object sender, RoutedEventArgs e)
    {
        ShowPage("vpn");
        try { using var key = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run"); AutoStart.IsChecked = key?.GetValue("NEXUS") is string; } catch { AutoStart.IsEnabled = false; }
        HostState.Text = ControllerTransport.ServiceRunning(out _) ? "Служба запущена" : "Служба не запущена";
        Notice.Text = "При первом импорте или подключении Windows запросит разрешение.";
        Controls.IsEnabled = true;
        tunTimer.Start();
    }
    private async Task EnsureAuthorized()
    {
        if (!ControllerTransport.ServiceRunning(out _)) throw new InvalidOperationException("Служба NEXUS не запущена. Проверьте установку.");
        await controller.Authorize();
        ready = true;
        HostState.Text = "Управление разрешено";
        AuthorizeButton.ToolTip = "Управление разрешено";
    }
    private async void AuthorizeClick(object sender, RoutedEventArgs e) => await Run(currentPage == "vpn" ? RefreshVpn : Refresh, currentPage == "vpn" ? ordinaryVpn.LoseContact : null);
    private async Task Run(Func<Task> work, Action? onFailure = null)
    {
        if (busy || pollingTun) return;
        busy = true; Controls.IsEnabled = false; AuthorizeButton.IsEnabled = false; VpnNav.IsEnabled = SpaceNav.IsEnabled = SettingsNav.IsEnabled = false; Progress.Visibility = Visibility.Visible;
        try { if (!controller.IsAuthorized) await EnsureAuthorized(); await work(); }
        catch (Exception ex) { if (onFailure is null) Notice.Text = ex.Message; else onFailure(); if (SavedHint.Text == "Загрузка списка серверов…") SavedHint.Text = "Импорт не завершён. Причина указана в строке состояния."; }
        finally { busy = false; ready = controller.IsAuthorized; Controls.IsEnabled = true; AuthorizeButton.IsEnabled = !ready; if (!ready) AuthorizeButton.ToolTip = "Разрешить управление"; Progress.Visibility = Visibility.Collapsed; VpnNav.IsEnabled = SpaceNav.IsEnabled = SettingsNav.IsEnabled = true; }
    }
    private async Task Refresh()
    {
        var host = await Api(new { action = "preflight" });
        hyperv = Bool(host, "hyperv"); admin = Bool(host, "admin");
        var hostDetail = Str(host, "edition") + "\nHyper-V: " + (hyperv ? "доступен" : "требует подготовки") + "\nПрава: " + (admin ? "получены" : "недостаточно");
        var state = await Api(new { action = "state" });
        prepared = Bool(state, "prepared");
        spaceStatus = (prepared ? "Диск сохранён" : "Первый запуск") + " • " + (Bool(state, "connected") ? "Шлюз запущен (гостевой интернет не проверен)" : "Шлюз остановлен");
        SpaceHeadline.Text = prepared ? "Диск подготовлен" : "Первый запуск";
        HypervState.Text = hyperv ? "Компонент доступен" : "Требует подготовки";
        GatewayState.Text = Bool(state, "connected") ? "Запущен, интернет не проверен" : "Остановлен";
        DiskMetric.Text = prepared ? "Сохранён" : "Не создан";
        DiskState.Text = prepared ? "Постоянный диск существует" : "Требуется создание";
        SessionState.Text = Bool(state, "saved") ? "Есть сохранённая подписка" : "Сохранённая подписка отсутствует";
        DiagnosticState.Text = hostDetail;
        HostState.Text = admin ? "Управление разрешено" : "Недостаточно прав";
        SpaceActivity.Text = "Последняя проверка: " + DateTime.Now.ToString("HH:mm:ss") + " · " + GatewayState.Text;
        if (currentPage == "space") WorkspaceState.Text = spaceStatus;
        if (Bool(state, "saved") && Nodes.Items.Count == 0) SavedHint.Text = "Есть сохранённая подписка. Нажмите «Загрузить серверы», чтобы восстановить выбор.";
        var notice = Str(state, "notice"); if (notice.Length > 0) Notice.Text = notice;
    }
    private void ShowPage(string page)
    {
        currentPage = page;
        if (page != "vpn" && Nodes is not null) Nodes.ContextMenu = null;
        PageHeader.Margin = new Thickness(16, page == "vpn" ? 12 : page == "space" ? 3 : 0, 0, page == "settings" ? 23 : 27);
        MainColumn.Width = new GridLength(page == "settings" ? 57 : page == "space" ? 67.2 : 65.6, GridUnitType.Star);
        SideColumn.Width = new GridLength(page == "settings" ? 43 : page == "space" ? 32.8 : 34.4, GridUnitType.Star);
        PageTitle.Text = page == "vpn" ? "VPN Hub" : page == "space" ? "AI Space" : "Настройки";
        chooseSpaceServer = false;
        PageScroll.ScrollToTop();
        CatalogPanel.Visibility = ImportPanel.Visibility = page == "vpn" ? Visibility.Visible : Visibility.Collapsed;
        SpaceActivityPanel.Visibility = page == "space" ? Visibility.Visible : Visibility.Collapsed;
        VpnDetailsPanel.Visibility = ActivityPanel.Visibility = page == "vpn" ? Visibility.Visible : Visibility.Collapsed;
        AppsPanel.Visibility = SessionPanel.Visibility = page == "space" ? Visibility.Visible : Visibility.Collapsed;
        DiagnosticsPanel.Visibility = page == "settings" ? Visibility.Visible : Visibility.Collapsed;
        VpnPanel.Visibility = page == "vpn" ? Visibility.Visible : Visibility.Collapsed;
        PreparationPanel.Visibility = SpacePanel.Visibility = page == "space" ? Visibility.Visible : Visibility.Collapsed;
        SettingsPanel.Visibility = page == "settings" ? Visibility.Visible : Visibility.Collapsed;
        if (page == "settings") ServiceState.Text = ControllerTransport.ServiceRunning(out _) ? "Служба Windows запущена" : "Служба не запущена";
        WorkspaceState.Text = page == "vpn" ? "Подписки и сетевые профили • без виртуальной машины" : page == "space" ? spaceStatus : "Состояние компонентов Windows";
        VpnNav.Tag = page == "vpn" ? "selected" : "";
        SpaceNav.Tag = page == "space" ? "selected" : "";
        SettingsNav.Tag = page == "settings" ? "selected" : "";
        VpnNav.IsEnabled = SpaceNav.IsEnabled = SettingsNav.IsEnabled = !busy;
        UpdatePowerAppearance();
    }
    private void AddSubscriptionClick(object sender, RoutedEventArgs e)
    {
        if (currentPage == "space") { chooseSpaceServer = true; CatalogPanel.Visibility = ImportPanel.Visibility = Visibility.Visible; }
        SubscriptionEntryPanel.Visibility = Visibility.Visible;
        ImportPanel.BringIntoView();
        Link.Focus();
    }
    private void ChooseSpaceServerClick(object sender, RoutedEventArgs e)
    {
        chooseSpaceServer = !chooseSpaceServer;
        CatalogPanel.Visibility = ImportPanel.Visibility = chooseSpaceServer ? Visibility.Visible : Visibility.Collapsed;
    }
    private async void VpnNavClick(object sender, RoutedEventArgs e)
    {
        ShowPage("vpn");
        if (controller.IsAuthorized) await Run(RefreshVpn, ordinaryVpn.LoseContact);
        else if (ordinaryVpn.Snapshot is not null) ordinaryVpn.LoseContact();
    }
    private async void SpaceNavClick(object sender, RoutedEventArgs e) { ShowPage("space"); if (controller.IsAuthorized) await Run(Refresh); }
    private async void SettingsNavClick(object sender, RoutedEventArgs e) { ShowPage("settings"); if (controller.IsAuthorized) await Run(Refresh); }
    private async void PreviewClick(object sender, RoutedEventArgs e) => await Run(async () =>
    {
        if (string.IsNullOrWhiteSpace(Link.Password)) { Notice.Text = "Введите ссылку для проверки формата."; return; }
        var result = await Request("api/subscription-preview", HttpMethod.Post, new { link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true });
        var protocols = new System.Collections.Generic.List<string>();
        foreach (var item in result.GetProperty("protocols").EnumerateObject()) protocols.Add(item.Name + ": " + item.Value);
        Notice.Text = "Формат: " + Str(result, "format") + " • " + string.Join(", ", protocols) + ". Это проверка импорта, не подключения.";
    });
    private Task<JsonElement> ReadTunState() => controller.Request("api/vpn-tun", HttpMethod.Post,
        new { action = "state" }, TimeSpan.FromSeconds(10));

    private Task<bool> RefreshTunState() => ordinaryVpn.Refresh(ReadTunState);

    private void RenderVpnConnection()
    {
        if (currentPage != "vpn") return;
        var phase = ordinaryVpn.Phase;
        if (phase == VpnConnectionPhase.Unknown) wireGuardStatusConfirmed = false;
        if (phase == VpnConnectionPhase.Disconnected && wireGuardStatusConfirmed &&
            VpnProfiles.SelectedItem is VpnProfile { Connected: true })
        {
            VpnHeadline.Text = "Интерфейс активен";
            VpnStatus.Text = "Интерфейс WireGuard подтверждён службой.";
            UpdatePowerAppearance();
            return;
        }
        var (headline, detail) = phase switch
        {
            VpnConnectionPhase.Connecting => ("Подключение…", "Ожидаем подтверждения службы."),
            VpnConnectionPhase.Connected => (ordinaryVpn.Snapshot?.Engine == "xray" ? "Xray TUN активен" : "Mihomo TUN активен", "Подключение подтверждено службой."),
            VpnConnectionPhase.Disconnected => ("Отключено", "Нажмите кнопку питания для подключения."),
            VpnConnectionPhase.Failed => ("Не удалось подключиться", "Нажмите кнопку питания для повтора."),
            VpnConnectionPhase.Unknown => ("Состояние неизвестно", "Кнопка питания сначала проверит состояние VPN."),
            VpnConnectionPhase.Occupied => ("VPN занят", "Управление недоступно для этого профиля Windows."),
            VpnConnectionPhase.NeedsRecovery when ordinaryVpn.Snapshot?.Reconnecting == true =>
                ("Переподключение…", "Служба восстанавливает подключение."),
            VpnConnectionPhase.NeedsRecovery => ("Требуется восстановление", "Подключение не подтверждено службой."),
            _ => ("Не проверено", "Состояние VPN ещё не получено.")
        };
        VpnHeadline.Text = headline;
        VpnStatus.Text = detail;
        if (phase is VpnConnectionPhase.Connecting or VpnConnectionPhase.Failed or VpnConnectionPhase.Unknown ||
            Notice.Text == vpnConnectionNotice)
            Notice.Text = vpnConnectionNotice = detail;
        UpdatePowerAppearance();
    }
    private async Task RefreshVpn()
    {
        var result = await Request("api/status", HttpMethod.Get);
        wireGuardStatusConfirmed = true;
        var selected = (VpnProfiles.SelectedItem as VpnProfile)?.Name;
        VpnProfiles.Items.Clear();
        foreach (var p in result.GetProperty("profiles").EnumerateArray())
        {
            var item = new VpnProfile(Str(p, "name"), Str(p, "name") + " • " + (Bool(p, "connected") ? "интерфейс активен" : "отключён") + " • handshake: " + Str(p, "handshakeState"), Bool(p, "connected"));
            VpnProfiles.Items.Add(item);
            if (item.Name == selected) VpnProfiles.SelectedItem = item;
        }
        UpdatePowerAppearance();
        VpnHeadline.Text = "Подключение не проверено";
        foreach (var p in result.GetProperty("profiles").EnumerateArray()) if (Bool(p, "connected")) { VpnHeadline.Text = "Интерфейс активен"; break; }
        var diag = Str(result, "diagnostic");
        LastActivity.Text = "Последняя проверка: " + DateTime.Now.ToString("HH:mm:ss") + " · " + VpnHeadline.Text;
        VpnStatus.Text = diag.Length > 0 ? "WireGuard недоступен или требует настройки. Проверьте установленный клиент." : "Интерфейсы проверены; активный интерфейс не гарантирует интернет.";
        if (currentPage == "vpn") { await RestoreVpnCatalog(); await RefreshTunState(); }
    }
    private async void RefreshVpnClick(object sender, RoutedEventArgs e) => await Run(RefreshVpn, ordinaryVpn.LoseContact);
    private async void ImportWireGuardClick(object sender, RoutedEventArgs e)
    {
        var dlg = new OpenFileDialog { Filter = "WireGuard configuration|*.conf", CheckFileExists = true };
        if (dlg.ShowDialog() != true) return;
        await Run(async () =>
        {
            string name = Path.GetFileNameWithoutExtension(dlg.FileName);
            var result = await LocalProfileImport.Run(name,
                async () => new FileInfo(dlg.FileName).Length <= LocalProfileImport.MaxBytes
                    ? await File.ReadAllTextAsync(dlg.FileName) : null,
                config => Request("api/profiles", HttpMethod.Post, new { name, config }));
            if (result.ImportedName is string importedName)
            {
                var item = new VpnProfile(importedName, importedName + " • статус не проверен", false);
                for (int i = 0; i < VpnProfiles.Items.Count; i++)
                {
                    if (VpnProfiles.Items[i] is not VpnProfile existing ||
                        !string.Equals(existing.Name, importedName, StringComparison.OrdinalIgnoreCase)) continue;
                    VpnProfiles.Items.RemoveAt(i);
                    break;
                }
                VpnProfiles.Items.Add(item);
                wireGuardStatusConfirmed = false;
                VpnProfiles.SelectedItem = item;
                VpnDetailsPanel.IsExpanded = true;
            }
            Notice.Text = result.Message;
        }, () => Notice.Text = LocalProfileImport.ControllerUnavailable);
    }
    private async Task ToggleVpn(bool connect)
    {
        if (VpnProfiles.SelectedItem is not VpnProfile p) { Notice.Text = "Выберите профиль WireGuard."; return; }
        await Request(connect ? "api/connect" : "api/disconnect", HttpMethod.Post, new { name = p.Name });
        Notice.Text = "Команда выполнена. Проверяем интерфейс.";
        await RefreshVpn();
    }
    private async void PowerClick(object sender, RoutedEventArgs e) => await Run(async () =>
    {
        if (!await ordinaryVpn.PreparePowerAction(ReadTunState)) return;
        if (ordinaryVpn.Snapshot?.CanDisconnect == true) {
            var stopped = await Request("api/vpn-tun", HttpMethod.Post, new { action = "disconnect", consent = true });
            ordinaryVpn.Apply(stopped); await RefreshVpn(); return;
        }
        if (ordinaryVpn.Snapshot?.IsIdle != true) return;
        if (Nodes.SelectedItem is Node node && VpnProfiles.SelectedItem is not VpnProfile)
        {
            if (catalogMode != "vpn") { Notice.Text = "Восстановите каталог VPN Hub."; return; }
            if (!vpnSourcesByNode.TryGetValue(node.Id, out var sourceID)) { Notice.Text = "Обновите подписку."; return; }
            if (MessageBox.Show("Запустить экспериментальный системный VPN через выбранный сервер? Закройте другие VPN и AI Space. При сбое возможен возврат обычной сети: Kill Switch ещё не подтверждён. Проверка узла отправит HTTPS-запрос к gstatic.com.", "NEXUS", MessageBoxButton.YesNo, MessageBoxImage.Warning) != MessageBoxResult.Yes) return;
            await ordinaryVpn.Connect(node.Id, () => controller.Request("api/vpn-tun", HttpMethod.Post,
                new { action = "connect", sourceID, nodeID = node.Id, consent = true }, TimeSpan.FromSeconds(90)));
            return;
        }
        if (!wireGuardStatusConfirmed || VpnProfiles.SelectedItem is not VpnProfile)
        {
            await RefreshVpn();
            if (ordinaryVpn.Snapshot?.IsIdle != true) return;
            if (VpnProfiles.Items.Count == 1) VpnProfiles.SelectedIndex = 0;
        }
        if (VpnProfiles.SelectedItem is VpnProfile selected) await ToggleVpn(!selected.Connected);
        else { VpnDetailsPanel.IsExpanded = true; Notice.Text = "Выберите профиль WireGuard в правой колонке."; }
    }, ordinaryVpn.LoseContact);
    private void UpdatePowerAppearance()
    {
        if (VpnPower is null || Nodes is null || VpnProfiles is null) return;
        var phase = ordinaryVpn.Phase;
        bool active = phase == VpnConnectionPhase.Connected ||
            (wireGuardStatusConfirmed && (phase is VpnConnectionPhase.Unchecked or VpnConnectionPhase.Disconnected) &&
             VpnProfiles.SelectedItem is VpnProfile { Connected: true });
        bool available = catalogAvailable || Nodes.Items.Count > 0 || VpnProfiles.Items.Count > 0;
        VpnPower.Tag = active ? "active" : available ? "ready" : "idle";
        VpnPower.ToolTip = phase switch
        {
            VpnConnectionPhase.Unknown => "Проверить состояние VPN",
            VpnConnectionPhase.Connecting => "Подключение выполняется",
            VpnConnectionPhase.Failed => "Повторить подключение",
            _ => active ? "Интерфейс активен; интернет не проверен" : available ? "Профиль доступен; подключение не подтверждено" : "Добавьте подписку или профиль"
        };
    }
    private void SubscriptionPasswordChanged(object sender, RoutedEventArgs e)
    {
        if (SubscriptionPlaceholder is not null && sender is System.Windows.Controls.PasswordBox box)
            SubscriptionPlaceholder.Visibility = box.SecurePassword.Length == 0 ? Visibility.Visible : Visibility.Collapsed;
    }
    private void VpnSelected(object sender, System.Windows.Controls.SelectionChangedEventArgs e)
    {
        if (currentPage == "vpn" && VpnProfiles.SelectedItem is VpnProfile && Nodes is not null) Nodes.SelectedItem = null;
        if (SelectedVpn is not null) SelectedVpn.Text = VpnProfiles.SelectedItem is VpnProfile p ? p.Name : Nodes?.SelectedItem is Node selected ? selected.Label : "Выберите WireGuard";
        UpdatePowerAppearance();
    }
    private void NodeSelected(object sender, System.Windows.Controls.SelectionChangedEventArgs e)
    {
        if (SelectedSpace is not null) SelectedSpace.Text = Nodes.SelectedItem is Node n ? n.Label : "Сервер не выбран";
        if (currentPage == "vpn" && Nodes.SelectedItem is Node node && SelectedVpn is not null) { if (!applyingCatalog) { vpnCatalogSelection = node.Id; if (vpnEnginesByNode.TryGetValue(node.Id, out var engine)) Notice.Text = engine == "xray" ? "Движок: Xray (авто)" : engine == "mihomo" ? "Движок: Mihomo (авто)" : "Движок определяется при подключении"; } if (VpnProfiles is not null) VpnProfiles.SelectedItem = null; SelectedVpn.Text = node.Label; }
        UpdatePowerAppearance();
    }
    private void SearchChanged(object sender, System.Windows.Controls.TextChangedEventArgs e)
    {
        if (Nodes is null) return;
        string query = ServerSearch.Text.Trim();
        Nodes.Items.Filter = item => item is Node n && n.Label.Contains(query, StringComparison.OrdinalIgnoreCase);
        EmptyNodes.Visibility = Nodes.Items.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
    }
    private void ReleasesClick(object sender, RoutedEventArgs e)
    {
        try { Process.Start(new ProcessStartInfo("https://github.com/vraachmax/Nexus-warp/releases") { UseShellExecute = true }); }
        catch { Notice.Text = "Не удалось открыть страницу релизов."; }
    }
    private void RefreshServiceClick(object sender, RoutedEventArgs e)
    {
        ServiceState.Text = ControllerTransport.ServiceRunning(out _) ? "Служба Windows запущена" : "Служба не запущена";
        Notice.Text = "Состояние службы обновлено.";
    }
    private void AutoStartClick(object sender, RoutedEventArgs e)
    {
        try
        {
            using var key = Registry.CurrentUser.CreateSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run");
            if (AutoStart.IsChecked == true) key.SetValue("NEXUS", "\"" + Environment.ProcessPath + "\"");
            else key.DeleteValue("NEXUS", false);
            Notice.Text = "Настройка автозапуска сохранена.";
        }
        catch { AutoStart.IsChecked = AutoStart.IsChecked != true; Notice.Text = "Не удалось изменить автозапуск."; }
    }
    private async void ConnectVpnClick(object sender, RoutedEventArgs e) => await Run(() => ToggleVpn(true));
    private async void DisconnectVpnClick(object sender, RoutedEventArgs e) => await Run(() => ToggleVpn(false));
    private string catalogMode = "";
    private string vpnCatalogSelection = "";
    private readonly System.Collections.Generic.Dictionary<string,string> vpnSourcesByNode = new();
    private readonly System.Collections.Generic.Dictionary<string,string> vpnEnginesByNode = new();
    private JsonElement savedVpnSources;
    private bool applyingCatalog;
    private bool catalogAvailable;
    private void ApplyVpnCatalog(JsonElement r)
    {
        string selected = (Nodes.SelectedItem as Node)?.Id ?? vpnCatalogSelection;
        applyingCatalog = true;
        try
        {
            catalogMode = "vpn";
            vpnSourcesByNode.Clear(); vpnEnginesByNode.Clear();
            ServerSearch.Clear(); Nodes.Items.Clear();
            foreach (var n in r.GetProperty("nodes").EnumerateArray())
            {
                var item = new Node(Str(n,"id"),Str(n,"label"));
                vpnSourcesByNode[item.Id] = Str(n,"sourceID"); vpnEnginesByNode[item.Id] = Str(n,"engine");
                Nodes.Items.Add(item);
                if (item.Id == selected) Nodes.SelectedItem = item;
            }
            savedVpnSources = r.GetProperty("sources").Clone();
            NodeCount.Text = Nodes.Items.Count.ToString();
            EmptyNodes.Visibility = Nodes.Items.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
            catalogAvailable = Nodes.Items.Count > 0;
            UpdatePowerAppearance();
            SavedHint.Text = Nodes.Items.Count == 0 ? "Добавьте подписку провайдера." : Str(r,"summary") + " · сохранено локально";
            SetupCatalogMenu();
        }
        finally { applyingCatalog = false; }
    }
    private async Task RestoreVpnCatalog()
    {
        var r = await Request("api/vpn-catalog", HttpMethod.Post, new { action = "list" });
        ApplyVpnCatalog(r);
    }
    private void SetupCatalogMenu()
    {
        var menu = new System.Windows.Controls.ContextMenu();
        var crypt = new System.Windows.Controls.MenuItem { Header = "NEXUS Crypt — копировать публичный ключ" };
        crypt.Click += async (_,_) => await Run(async () => {
            var r = await Request("api/vpn-catalog", HttpMethod.Post, new { action = "crypt-key", consent = true });
            Clipboard.SetText(Str(r,"publicKey")); Notice.Text = "Публичный ключ NEXUS Crypt скопирован. Передайте его провайдеру.";
        });
        menu.Items.Add(crypt);
        if (savedVpnSources.ValueKind != JsonValueKind.Array) { Nodes.ContextMenu = menu; return; }
        foreach (var source in savedVpnSources.EnumerateArray())
        {
            string id = Str(source,"id"), label = Str(source,"label");
            var group = new System.Windows.Controls.MenuItem { Header = label + " · " + id.Substring(0, Math.Min(6,id.Length)) };
            var refresh = new System.Windows.Controls.MenuItem { Header = "Обновить подписку" };
            refresh.Click += async (_,_) => await Run(async () => {
                var result = await Request("api/vpn-catalog", HttpMethod.Post, new { action = "refresh", sourceID = id, consent = true });
                ApplyVpnCatalog(result); Notice.Text = "Подписка обновлена.";
            });
            var remove = new System.Windows.Controls.MenuItem { Header = "Удалить подписку" };
            remove.Click += async (_,_) => {
                if (MessageBox.Show("Удалить сохранённую подписку " + label + "?", "NEXUS", MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes) return;
                await Run(async () => {
                    var result = await Request("api/vpn-catalog", HttpMethod.Post, new { action = "remove", sourceID = id, consent = true });
                    ApplyVpnCatalog(result); Notice.Text = "Подписка удалена.";
                });
            };
            group.Items.Add(refresh); group.Items.Add(remove); menu.Items.Add(group);
        }
        Nodes.ContextMenu = menu.Items.Count > 0 ? menu : null;
    }
    private async Task LoadNodes()
    {
        if (currentPage == "vpn")
        {
            if (string.IsNullOrWhiteSpace(Link.Password)) { await RestoreVpnCatalog(); Notice.Text = "Каталог восстановлен."; return; }
            SavedHint.Text = "Загрузка списка серверов…";
            var result = await Request("api/vpn-catalog", HttpMethod.Post, new { action = "import", link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true });
            ApplyVpnCatalog(result);
            SubscriptionEntryPanel.Visibility = Visibility.Collapsed;
            // Do not clear a link that may still be needed for explicitly launching AI Space.
            Notice.Text = "Подписка сохранена. Подключение ещё не проверено.";
            return;
        }
        Nodes.ContextMenu = null;

        catalogAvailable = false;
        ServerSearch.Clear(); Nodes.Items.Clear(); UpdatePowerAppearance(); NodeCount.Text = "0"; EmptyNodes.Visibility = Visibility.Visible; SavedHint.Text = "Загрузка списка серверов…";
        catalogMode = "";
        var r = currentPage == "vpn"
            ? await Request("api/vpn-catalog", HttpMethod.Post, new { action = "import", link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true })
            : await Api(new { action = "nodes", link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true });
        catalogMode = currentPage;
        if (currentPage == "space") previousId = Str(r, "saved");
        Nodes.Items.Clear();
        foreach (var n in r.GetProperty("nodes").EnumerateArray())
        {
            var item = new Node(Str(n, "id"), Str(n, "label"));
            Nodes.Items.Add(item);
            if (currentPage == "space" && item.Id == previousId) Nodes.SelectedItem = item;
        }
        NodeCount.Text = Nodes.Items.Count.ToString();
        EmptyNodes.Visibility = Nodes.Items.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        catalogAvailable = Nodes.Items.Count > 0;
        UpdatePowerAppearance();
        SavedHint.Text = Nodes.SelectedItem is Node selected ? "Ранее выбранный сервер: " + selected.Label : "Выберите сервер из списка.";
        SubscriptionEntryPanel.Visibility = Visibility.Collapsed;
        var skipped = r.TryGetProperty("skippedByEngine", out var skippedValue) && skippedValue.TryGetInt32(out int nSkipped) ? nSkipped : 0;
        Notice.Text = "Список загружен. Подключение ещё не проверено." + (skipped > 0 ? $" Не поддержано движком: {skipped}." : "");
    }
    private async void LoadNodesClick(object sender, RoutedEventArgs e) => await Run(LoadNodes);
    private async void RefreshClick(object sender, RoutedEventArgs e) => await Run(currentPage == "vpn" ? RefreshVpn : Refresh, currentPage == "vpn" ? ordinaryVpn.LoseContact : null);
    private void PickImageClick(object sender, RoutedEventArgs e)
    {
        var dlg = new OpenFileDialog { Filter = "Windows ISO или VHDX|*.iso;*.vhdx", CheckFileExists = true };
        if (dlg.ShowDialog() == true) ImagePath.Text = dlg.FileName;
    }
    private async void OpenClick(object sender, RoutedEventArgs e) => await Run(async () =>
    {
        await Refresh();
        if (!admin) throw new InvalidOperationException("Служба не обладает необходимыми полномочиями.");
        if (!hyperv)
        {
            if (MessageBox.Show("Для AI-пространства требуется Hyper-V. Включить компоненты Windows? Может потребоваться перезагрузка. На Windows Home Hyper-V недоступен.", "Подготовка Windows", MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes) return;
            Notice.Text = "Включаем Hyper-V. Не закрывайте окно.";
            await Api(new { action = "enable-hyperv", consent = true });
            await Refresh();
            if (!hyperv) { Notice.Text = "Компоненты включены. Перезагрузите Windows и снова откройте NEXUS."; return; }
        }
        // Refresh the AI-specific pin before using a catalog loaded in VPN Hub.
        if (catalogMode != "space" && Nodes.SelectedItem is Node vpnNode)
        {
            await LoadNodes();
            foreach (var entry in Nodes.Items) if (entry is Node candidate && candidate.Id == vpnNode.Id) { Nodes.SelectedItem = candidate; break; }
        }
        if (Nodes.SelectedItem is not Node chosen)
        {
            chooseSpaceServer = true; CatalogPanel.Visibility = ImportPanel.Visibility = Visibility.Visible;
            if (string.IsNullOrWhiteSpace(Link.Password) && Nodes.Items.Count == 0) SubscriptionEntryPanel.Visibility = Visibility.Visible;
            await LoadNodes();
            if (Nodes.SelectedItem is not Node) { chooseSpaceServer = true; CatalogPanel.Visibility = ImportPanel.Visibility = Visibility.Visible; Notice.Text = "Выберите сервер и повторите запуск."; return; }
            chosen = (Node)Nodes.SelectedItem;
        }
        if (!prepared && !File.Exists(ImagePath.Text)) { ImageOptions.IsExpanded = true; Notice.Text = "Для первого запуска выберите официальный образ Windows ISO или подготовленный VHDX."; return; }
        if (MessageBox.Show("Запустить пространство через " + chosen.Label + "?", "NEXUS", MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes) return;
        Notice.Text = "Готовим виртуальную машину и локальный шлюз…";
        var result = await Api(new { action = "open", nodeID = chosen.Id, previousID = previousId, link = Link.Password.Trim(), image = ImagePath.Text, remember = Remember.IsChecked == true, deviceID = DeviceRegistration.IsChecked == true, consent = true });
        previousId = chosen.Id;
        LastSessionLocation.Text = "Расположение: " + chosen.Label;
        if (Remember.IsChecked == true) Link.Clear();
        Notice.Text = Str(result, "message");
        await Refresh();
        OpenSpaceViewer();
    });
    private async void AddSpaceAppClick(object sender, RoutedEventArgs e) => await Run(async () =>
    {
        spaceAppsStatus.Text = "Проверяем гостевую Windows…";
        var guest = await Api(new { action = "state", guestApps = true });
        var state = Str(guest, "guest");
        if (state != "ready")
        {
            spaceAppsStatus.Text = state == "stopped" ? "Сначала откройте пространство."
                : state == "viewer-missing" ? "Нужны средства управления Hyper-V."
                : state == "media-missing" ? "Закройте гостевую Windows и снова откройте пространство."
                : "Гостевая среда пока недоступна.";
            return;
        }

        const string instruction = "В гостевой Windows откройте диск NEXUS, запустите WorkspaceApps.exe и выберите локальный установщик или EXE уже установленного приложения.";
        spaceAppsStatus.Text = "В гостевой Windows: диск NEXUS → WorkspaceApps.exe.";
        if (MessageBox.Show(instruction, "Добавить приложение", MessageBoxButton.OKCancel,
            MessageBoxImage.Information) == MessageBoxResult.OK)
            OpenSpaceViewer();
    }, () => spaceAppsStatus.Text = "Не удалось открыть гостевую Windows. Проверьте состояние среды.");

    private static void OpenSpaceViewer()
    {
        var viewer = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Windows), "System32", "vmconnect.exe");
        var start = new ProcessStartInfo(viewer) { UseShellExecute = true, Verb = "runas" };
        start.ArgumentList.Add("localhost"); start.ArgumentList.Add("NEXUS AI Workspace");
        Process.Start(start);
    }
    private async void StopClick(object sender, RoutedEventArgs e) => await Run(async () => { var result = await Api(new { action = "stop" }); Notice.Text = Str(result, "message"); await Refresh(); });
    internal void CapturePages(string directory)
    {
        Directory.CreateDirectory(directory);
        foreach (string page in new[] { "vpn", "space", "settings" })
        {
            ShowPage(page);
            DesignSurface.UpdateLayout();
            // Capture layout geometry independently of screenshots to identify clipped defaults.
            var layout = new System.Collections.Generic.List<object>();
            foreach (var card in new FrameworkElement[] { VpnPanel, SpacePanel, CatalogPanel, AppsPanel, SpaceActivityPanel, SettingsPanel, ImportPanel, ActivityPanel, SessionPanel, PreparationPanel, DiagnosticsPanel })
            {
                if (!card.IsVisible) continue;
                var p = card.TranslatePoint(new Point(0,0), DesignSurface);
                layout.Add(new { name=card.Name, x=p.X, y=p.Y, width=card.ActualWidth, height=card.ActualHeight });
            }
            var viewportOrigin = PageScroll.TranslatePoint(new Point(0,0), DesignSurface);
            File.WriteAllText(Path.Combine(directory, page + "-layout.json"), JsonSerializer.Serialize(new { page, viewport=PageScroll.ViewportHeight, viewportTop=viewportOrigin.Y, viewportBottom=viewportOrigin.Y+PageScroll.ViewportHeight, overflow=PageScroll.ScrollableHeight, cards=layout }, new JsonSerializerOptions { WriteIndented=true }));
            int width = (int)Math.Ceiling(DesignSurface.ActualWidth), height = (int)Math.Ceiling(DesignSurface.ActualHeight);
            if (width != 1536 || height != 960) throw new InvalidOperationException("Unexpected reference canvas size");
            var bitmap = new System.Windows.Media.Imaging.RenderTargetBitmap(width, height, 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
            bitmap.Render(DesignSurface);
            var encoder = new System.Windows.Media.Imaging.PngBitmapEncoder();
            encoder.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(bitmap));
            using (var file = File.Create(Path.Combine(directory, page + ".png"))) encoder.Save(file);
            var fitted = new System.Windows.Media.Imaging.RenderTargetBitmap((int)Math.Ceiling(RootLayout.ActualWidth), (int)Math.Ceiling(RootLayout.ActualHeight), 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
            fitted.Render(RootLayout);
            var fitEncoder = new System.Windows.Media.Imaging.PngBitmapEncoder();
            fitEncoder.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(fitted));
            using (var file = File.Create(Path.Combine(directory, page + "-fit.png"))) fitEncoder.Save(file);
        }
        CaptureSpaceAppGeometry(directory);
        // Isolated visual fixture: only invoked by --capture-ui after all genuine
        // empty-state captures; never sends requests or persists any sample nodes.
        ShowPage("vpn");
        Nodes.Items.Clear();
        foreach (var node in new[] { new Node("fixture-de", "Германия / Франкфурт"), new Node("fixture-nl", "Нидерланды / Амстердам"), new Node("fixture-fi", "Финляндия / Хельсинки"), new Node("fixture-pl", "Польша / Варшава") }) Nodes.Items.Add(node);
        Nodes.SelectedIndex = 0;
        NodeCount.Text = Nodes.Items.Count.ToString();
        EmptyNodes.Visibility = Visibility.Collapsed;
        SavedHint.Text = "Демонстрационные строки для визуального теста; не VPN-серверы.";
        Notice.Text = "ТЕСТОВЫЕ ДАННЫЕ · подключение не выполнялось";
        DesignSurface.UpdateLayout();
        var sample = new System.Windows.Media.Imaging.RenderTargetBitmap(1536, 960, 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
        sample.Render(DesignSurface);
        var sampleEncoder = new System.Windows.Media.Imaging.PngBitmapEncoder();
        sampleEncoder.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(sample));
        using (var file = File.Create(Path.Combine(directory, "vpn-design-fixture.png"))) sampleEncoder.Save(file);
        if (!Equals(VpnPower.Tag, "ready")) throw new InvalidOperationException("Imported subscription should illuminate power without claiming connection");
        VpnPower.ApplyTemplate();
        if (VpnPower.Template.FindName("FocusRing", VpnPower) is not System.Windows.Shapes.Ellipse)
            throw new InvalidOperationException("Power focus indicator must be circular");
        SubscriptionEntryPanel.Visibility = Visibility.Visible;
        Link.Clear();
        Link.Focus();
        ImportPanel.BringIntoView();
        DesignSurface.UpdateLayout();
        Link.ApplyTemplate();
        if (Link.Template.FindName("InputBorder", Link) is not System.Windows.Controls.Border input || input.CornerRadius.TopLeft != 10)
            throw new InvalidOperationException("Subscription input must have rounded border");
        Link.Password = "visual-fixture";
        if (SubscriptionPlaceholder.Visibility != Visibility.Collapsed) throw new InvalidOperationException("Subscription placeholder overlaps input");
        Link.Clear();
        if (SubscriptionPlaceholder.Visibility != Visibility.Visible) throw new InvalidOperationException("Missing empty subscription placeholder");
        var formImage = new System.Windows.Media.Imaging.RenderTargetBitmap(1536, 960, 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
        formImage.Render(DesignSurface);
        var formEncoder = new System.Windows.Media.Imaging.PngBitmapEncoder();
        formEncoder.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(formImage));
        using (var file = File.Create(Path.Combine(directory, "vpn-import-fixture.png"))) formEncoder.Save(file);
        SubscriptionEntryPanel.Visibility = Visibility.Collapsed;
        Nodes.Items.Clear();
        UpdatePowerAppearance();
        if (!Equals(VpnPower.Tag, "idle")) throw new InvalidOperationException("Empty fixture should not illuminate power");
    }
    private void CaptureSpaceAppGeometry(string directory)
    {
        ShowPage("space");
        RootLayout.UpdateLayout();

        Rect Bounds(FrameworkElement element, FrameworkElement canvas) =>
            element.TransformToAncestor(canvas).TransformBounds(new Rect(element.RenderSize));

        var tiles = (FrameworkElement)((System.Windows.Controls.StackPanel)AppsPanel.Child).Children[1];
        var logical = Bounds(spaceAddApp, DesignSurface);
        var fit = Bounds(spaceAddApp, RootLayout);
        var fitViewport = RootLayout.RenderSize;
        double width = Width, height = Height;
        try
        {
            Width = MinWidth;
            Height = MinHeight;
            RootLayout.UpdateLayout();
            var narrowViewport = RootLayout.RenderSize;
            var narrow = Bounds(spaceAddApp, RootLayout);
            double narrowOverflow = PageScroll.ScrollableWidth;
            var narrowBitmap = new System.Windows.Media.Imaging.RenderTargetBitmap(
                (int)Math.Ceiling(narrowViewport.Width), (int)Math.Ceiling(narrowViewport.Height),
                96, 96, System.Windows.Media.PixelFormats.Pbgra32);
            narrowBitmap.Render(RootLayout);
            var encoder = new System.Windows.Media.Imaging.PngBitmapEncoder();
            encoder.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(narrowBitmap));
            using (var file = File.Create(Path.Combine(directory, "space-narrow.png"))) encoder.Save(file);

            static object Report(Rect bounds, Size viewport) => new
            {
                x = bounds.X, y = bounds.Y, width = bounds.Width, height = bounds.Height,
                viewportWidth = viewport.Width, viewportHeight = viewport.Height
            };
            File.WriteAllText(Path.Combine(directory, "space-add-layout.json"), JsonSerializer.Serialize(new
            {
                logical = Report(logical, DesignSurface.RenderSize), fit = Report(fit, fitViewport),
                narrow = Report(narrow, narrowViewport), narrowOverflow
            }));

            static bool Fits(Rect bounds, Size viewport) => new Rect(viewport).Contains(bounds);
            var card = Bounds(AppsPanel, DesignSurface);
            if (Math.Abs(logical.Width - 233) > 0.1 || Math.Abs(logical.Height - 40) > 0.1 ||
                !card.Contains(logical) || Math.Abs(card.Right - logical.Right - 26) > 0.1 ||
                logical.Left < Bounds(spaceAppsHeading, DesignSurface).Right - 0.1 ||
                logical.Bottom > Bounds(tiles, DesignSurface).Top - 1 ||
                !Fits(fit, fitViewport) || !Fits(narrow, narrowViewport) ||
                narrowViewport.Width > MinWidth + 1 || narrowOverflow > 0.1 ||
                !Bounds(AppsPanel, RootLayout).Contains(narrow))
                throw new InvalidOperationException("AI Space Add app size, alignment or viewport bounds are invalid.");
        }
        finally
        {
            Width = width;
            Height = height;
            RootLayout.UpdateLayout();
        }
    }

    private void TitleDrag(object sender, System.Windows.Input.MouseButtonEventArgs e)
    {
        if (e.ClickCount == 2) { MaximizeClick(sender, e); return; }
        if (e.LeftButton == System.Windows.Input.MouseButtonState.Pressed && WindowState == WindowState.Normal) DragMove();
    }
    private void MinimizeClick(object sender, RoutedEventArgs e) => SystemCommands.MinimizeWindow(this);
    private void MaximizeClick(object sender, RoutedEventArgs e)
    {
        if (WindowState == WindowState.Maximized) SystemCommands.RestoreWindow(this);
        else SystemCommands.MaximizeWindow(this);
    }
    private void CloseClick(object sender, RoutedEventArgs e) => Close();
    private void OnClosing(object? sender, CancelEventArgs e)
    {
        if (busy || pollingTun) { e.Cancel = true; return; }
        tunTimer.Stop();
        controller.Dispose();
        // The SCM-owned controller and its network processes are independent of the window.
    }
}
