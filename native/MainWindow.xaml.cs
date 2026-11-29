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
    private string spaceStatus = "Состояние пространства не проверено";
    private sealed record VpnProfile(string Name, string Label);
    private sealed record Node(string Id, string Label);
    public MainWindow() => InitializeComponent();

    private static string Str(JsonElement e, string key) => e.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() ?? "" : "";
    private static bool Bool(JsonElement e, string key) => e.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.True;
    private Task<JsonElement> Api(object body) => Request("api/desktop-space", HttpMethod.Post, body);
    private readonly ControllerTransport controller = new();
    private Task<JsonElement> Request(string path, HttpMethod method, object? body = null) => controller.Request(path, method, body);
    private void OnLoaded(object sender, RoutedEventArgs e)
    {
        ShowPage("vpn");
        HostState.Text = ControllerTransport.ServiceRunning(out _) ? "Служба NEXUS запущена" : "Служба NEXUS не запущена. Проверьте установку.";
        WorkspaceState.Text = "Для изменения сетевых настроек разрешите управление.";
    }
    private async void AuthorizeClick(object sender, RoutedEventArgs e)
    {
        if (busy) return;
        AuthorizeButton.IsEnabled = false;
        try
        {
            await controller.Authorize();
            ready = true;
            Controls.IsEnabled = true;
            HostState.Text = "Сеанс управления разрешён";
            AuthorizeButton.Content = "Управление разрешено";
            ShowPage(currentPage);
            await Run(currentPage == "vpn" ? RefreshVpn : Refresh);
        }
        catch (Exception ex)
        {
            ready = false; Controls.IsEnabled = false;
            HostState.Text = "Сеанс не открыт: " + ex.Message;
        }
        finally { AuthorizeButton.IsEnabled = !controller.IsAuthorized; }
    }
    private async Task Run(Func<Task> work)
    {
        if (busy || !ready) return;
        busy = true; Controls.IsEnabled = false; VpnNav.IsEnabled = SpaceNav.IsEnabled = SettingsNav.IsEnabled = false; Progress.Visibility = Visibility.Visible;
        try { await work(); }
        catch (Exception ex) { Notice.Text = ex.Message; }
        finally { busy = false; ready = controller.IsAuthorized; Controls.IsEnabled = ready; AuthorizeButton.IsEnabled = !ready; if (!ready) AuthorizeButton.Content = "Разрешить управление"; Progress.Visibility = Visibility.Collapsed; VpnNav.IsEnabled = SpaceNav.IsEnabled = SettingsNav.IsEnabled = true; }
    }
    private async Task Refresh()
    {
        var host = await Api(new { action = "preflight" });
        hyperv = Bool(host, "hyperv"); admin = Bool(host, "admin");
        HostState.Text = Str(host, "edition") + "\nHyper-V: " + (hyperv ? "доступен" : "требует подготовки") + "\nПрава: " + (admin ? "получены" : "недостаточно");
        var state = await Api(new { action = "state" });
        prepared = Bool(state, "prepared");
        spaceStatus = (prepared ? "Диск сохранён" : "Первый запуск") + " • " + (Bool(state, "connected") ? "Шлюз запущен (гостевой интернет не проверен)" : "Шлюз остановлен");
        if (currentPage == "space") WorkspaceState.Text = spaceStatus;
        if (Bool(state, "saved") && Nodes.Items.Count == 0) SavedHint.Text = "Есть сохранённая подписка. Нажмите «Загрузить серверы», чтобы восстановить выбор.";
        var notice = Str(state, "notice"); if (notice.Length > 0) Notice.Text = notice;
    }
    private void ShowPage(string page)
    {
        currentPage = page;
        PageTitle.Text = page == "vpn" ? "VPN Hub" : page == "space" ? "AI Space" : "Настройки";
        CatalogPanel.Visibility = page == "settings" ? Visibility.Collapsed : Visibility.Visible;
        VpnPanel.Visibility = page == "vpn" ? Visibility.Visible : Visibility.Collapsed;
        PreparationPanel.Visibility = SpacePanel.Visibility = page == "space" ? Visibility.Visible : Visibility.Collapsed;
        SettingsPanel.Visibility = page == "settings" ? Visibility.Visible : Visibility.Collapsed;
        WorkspaceState.Text = page == "vpn" ? "Подписки и сетевые профили • без виртуальной машины" : page == "space" ? spaceStatus : "Состояние компонентов Windows";
        VpnNav.Tag = page == "vpn" ? "selected" : "";
        SpaceNav.Tag = page == "space" ? "selected" : "";
        SettingsNav.Tag = page == "settings" ? "selected" : "";
        VpnNav.IsEnabled = SpaceNav.IsEnabled = SettingsNav.IsEnabled = !busy;
    }
    private void VpnNavClick(object sender, RoutedEventArgs e) => ShowPage("vpn");
    private async void SpaceNavClick(object sender, RoutedEventArgs e) { ShowPage("space"); await Run(Refresh); }
    private async void SettingsNavClick(object sender, RoutedEventArgs e) { ShowPage("settings"); await Run(Refresh); }
    private async void PreviewClick(object sender, RoutedEventArgs e) => await Run(async () =>
    {
        if (string.IsNullOrWhiteSpace(Link.Password)) { Notice.Text = "Введите ссылку для проверки формата."; return; }
        var result = await Request("api/subscription-preview", HttpMethod.Post, new { link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true });
        var protocols = new System.Collections.Generic.List<string>();
        foreach (var item in result.GetProperty("protocols").EnumerateObject()) protocols.Add(item.Name + ": " + item.Value);
        Notice.Text = "Формат: " + Str(result, "format") + " • " + string.Join(", ", protocols) + ". Это проверка импорта, не подключения.";
    });
    private async Task RefreshVpn()
    {
        var result = await Request("api/status", HttpMethod.Get);
        var selected = (VpnProfiles.SelectedItem as VpnProfile)?.Name;
        VpnProfiles.Items.Clear();
        foreach (var p in result.GetProperty("profiles").EnumerateArray())
        {
            var item = new VpnProfile(Str(p, "name"), Str(p, "name") + " • " + (Bool(p, "connected") ? "интерфейс активен" : "отключён") + " • handshake: " + Str(p, "handshakeState"));
            VpnProfiles.Items.Add(item);
            if (item.Name == selected) VpnProfiles.SelectedItem = item;
        }
        VpnHeadline.Text = "Подключение не проверено";
        foreach (var p in result.GetProperty("profiles").EnumerateArray()) if (Bool(p, "connected")) { VpnHeadline.Text = "Интерфейс активен"; break; }
        var diag = Str(result, "diagnostic");
        VpnStatus.Text = diag.Length > 0 ? "WireGuard недоступен или требует настройки. Проверьте установленный клиент." : "Интерфейсы проверены; активный интерфейс не гарантирует интернет.";
    }
    private async void RefreshVpnClick(object sender, RoutedEventArgs e) => await Run(RefreshVpn);
    private async void ImportWireGuardClick(object sender, RoutedEventArgs e)
    {
        var dlg = new OpenFileDialog { Filter = "WireGuard configuration|*.conf", CheckFileExists = true };
        if (dlg.ShowDialog() != true) return;
        await Run(async () =>
        {
            if (new FileInfo(dlg.FileName).Length > 16000) throw new InvalidOperationException("Конфигурация слишком велика.");
            await Request("api/profiles", HttpMethod.Post, new { name = Path.GetFileNameWithoutExtension(dlg.FileName), config = await File.ReadAllTextAsync(dlg.FileName) });
            Notice.Text = "Профиль импортирован.";
            await RefreshVpn();
        });
    }
    private async Task ToggleVpn(bool connect)
    {
        if (VpnProfiles.SelectedItem is not VpnProfile p) { Notice.Text = "Выберите профиль WireGuard."; return; }
        await Request(connect ? "api/connect" : "api/disconnect", HttpMethod.Post, new { name = p.Name });
        Notice.Text = "Команда выполнена. Проверяем интерфейс.";
        await RefreshVpn();
    }
    private async void ConnectVpnClick(object sender, RoutedEventArgs e) => await Run(() => ToggleVpn(true));
    private async void DisconnectVpnClick(object sender, RoutedEventArgs e) => await Run(() => ToggleVpn(false));
    private async Task LoadNodes()
    {
        var r = await Api(new { action = "nodes", link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true });
        previousId = Str(r, "saved");
        Nodes.Items.Clear();
        foreach (var n in r.GetProperty("nodes").EnumerateArray())
        {
            var item = new Node(Str(n, "id"), Str(n, "label"));
            Nodes.Items.Add(item);
            if (item.Id == previousId) Nodes.SelectedItem = item;
        }
        NodeCount.Text = Nodes.Items.Count.ToString();
        SavedHint.Text = Nodes.SelectedItem is Node selected ? "Ранее выбранный сервер: " + selected.Label : "Выберите сервер из списка.";
        Notice.Text = "Список загружен. Подключение ещё не проверено.";
    }
    private async void LoadNodesClick(object sender, RoutedEventArgs e) => await Run(async () => { if (Link.Password.Trim().Length > 0) { try { await LoadNodes(); } catch { var p = await Request("api/subscription-preview", HttpMethod.Post, new { link = Link.Password.Trim(), deviceID = DeviceRegistration.IsChecked == true, consent = true }); Notice.Text = "Формат: " + Str(p, "format") + ". Не удалось загрузить совместимые серверы. Системное подключение этого формата может быть недоступно."; } } else await LoadNodes(); });
    private async void RefreshClick(object sender, RoutedEventArgs e) => await Run(currentPage == "vpn" ? RefreshVpn : Refresh);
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
        if (Nodes.SelectedItem is not Node chosen)
        {
            await LoadNodes();
            if (Nodes.SelectedItem is not Node) { Notice.Text = "Выберите сервер и повторите запуск."; return; }
            chosen = (Node)Nodes.SelectedItem;
        }
        if (!prepared && !File.Exists(ImagePath.Text)) { Notice.Text = "Для первого запуска выберите официальный образ Windows ISO или подготовленный VHDX."; return; }
        if (MessageBox.Show("Запустить пространство через " + chosen.Label + "?", "NEXUS", MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes) return;
        Notice.Text = "Готовим виртуальную машину и локальный шлюз…";
        var result = await Api(new { action = "open", nodeID = chosen.Id, previousID = previousId, link = Link.Password.Trim(), image = ImagePath.Text, remember = Remember.IsChecked == true, deviceID = DeviceRegistration.IsChecked == true, consent = true });
        previousId = chosen.Id;
        if (Remember.IsChecked == true) Link.Clear();
        Notice.Text = Str(result, "message");
        await Refresh();
        var viewer = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Windows), "System32", "vmconnect.exe");
        var start = new ProcessStartInfo(viewer) { UseShellExecute = true, Verb = "runas" };
        start.ArgumentList.Add("localhost"); start.ArgumentList.Add("NEXUS AI Workspace");
        Process.Start(start);
    });
    private async void StopClick(object sender, RoutedEventArgs e) => await Run(async () => { var result = await Api(new { action = "stop" }); Notice.Text = Str(result, "message"); await Refresh(); });
    internal void CapturePages(string directory)
    {
        Directory.CreateDirectory(directory);
        foreach (string page in new[] { "vpn", "space", "settings" })
        {
            ShowPage(page);
            RootLayout.UpdateLayout();
            int width = (int)Math.Ceiling(RootLayout.ActualWidth), height = (int)Math.Ceiling(RootLayout.ActualHeight);
            if (width < 1 || height < 1) throw new InvalidOperationException("No WPF layout");
            var bitmap = new System.Windows.Media.Imaging.RenderTargetBitmap(width, height, 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
            bitmap.Render(RootLayout);
            var encoder = new System.Windows.Media.Imaging.PngBitmapEncoder();
            encoder.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(bitmap));
            using var file = File.Create(Path.Combine(directory, page + ".png"));
            encoder.Save(file);
        }
    }
    private void OnClosing(object? sender, CancelEventArgs e)
    {
        if (busy) { e.Cancel = true; return; }
        controller.Dispose();
        // The SCM-owned controller and its network processes are independent of the window.
    }
}
