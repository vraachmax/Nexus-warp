using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.Net.Sockets;
using System.Text.Json;
using System.Threading.Tasks;
using System.Windows;
using Microsoft.Win32;

namespace Nexus.Desktop;
public partial class MainWindow : Window
{
    private readonly HttpClient http = new(new HttpClientHandler { UseProxy = false }) { Timeout = TimeSpan.FromMinutes(46) };
    private Process? backend;
    private string? token;
    private string previousId = "";
    private bool busy, prepared, hyperv, admin;
    private sealed record Node(string Id, string Label);
    public MainWindow() => InitializeComponent();

    private static string Str(JsonElement e, string key) => e.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() ?? "" : "";
    private static bool Bool(JsonElement e, string key) => e.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.True;
    private async Task<JsonElement> Api(object body)
    {
        if (backend is null || backend.HasExited || token is null) throw new InvalidOperationException("Локальный контроллер не запущен.");
        using var req = new HttpRequestMessage(HttpMethod.Post, "api/desktop-space") { Content = JsonContent.Create(body) };
        req.Headers.Add("X-Nexus-Token", token);
        using var response = await http.SendAsync(req);
        using var doc = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        if (!response.IsSuccessStatusCode) throw new InvalidOperationException(Str(doc.RootElement, "error") is { Length: > 0 } s ? s : "Ошибка контроллера.");
        return doc.RootElement.Clone();
    }
    private async void OnLoaded(object sender, RoutedEventArgs e)
    {
        try
        {
            var core = Path.Combine(AppContext.BaseDirectory, "NEXUS-Connect.exe");
            if (!File.Exists(core)) throw new FileNotFoundException("Рядом с NEXUS-Desktop.exe должен находиться NEXUS-Connect.exe.");
            var lease = new TcpListener(IPAddress.Loopback, 0);
            lease.Start();
            int port = ((IPEndPoint)lease.LocalEndpoint).Port;
            lease.Stop();
            var info = new ProcessStartInfo(core) { UseShellExecute = false, CreateNoWindow = true, WorkingDirectory = AppContext.BaseDirectory };
            info.ArgumentList.Add("-open-browser=false");
            info.ArgumentList.Add("-listen=127.0.0.1:" + port);
            backend = Process.Start(info) ?? throw new InvalidOperationException("Не удалось запустить контроллер.");
            http.BaseAddress = new Uri("http://127.0.0.1:" + port + "/");
            for (int i = 0; i < 50; i++)
            {
                if (backend.HasExited) throw new InvalidOperationException("Контроллер завершился при старте.");
                try
                {
                    using var doc = JsonDocument.Parse(await http.GetStringAsync("api/bootstrap"));
                    token = Str(doc.RootElement, "token");
                    if (!string.IsNullOrEmpty(token)) break;
                }
                catch (HttpRequestException) { }
                await Task.Delay(200);
            }
            if (string.IsNullOrEmpty(token)) throw new InvalidOperationException("Контроллер не ответил.");
            Controls.IsEnabled = true;
            await Run(Refresh);
        }
        catch (Exception ex) { WorkspaceState.Text = ex.Message; HostState.Text = "Контроллер недоступен"; }
    }
    private async Task Run(Func<Task> work)
    {
        if (busy) return;
        busy = true; Controls.IsEnabled = false; Progress.Visibility = Visibility.Visible;
        try { await work(); }
        catch (Exception ex) { Notice.Text = ex.Message; }
        finally { busy = false; Controls.IsEnabled = true; Progress.Visibility = Visibility.Collapsed; }
    }
    private async Task Refresh()
    {
        var host = await Api(new { action = "preflight" });
        hyperv = Bool(host, "hyperv"); admin = Bool(host, "admin");
        HostState.Text = Str(host, "edition") + "\nHyper-V: " + (hyperv ? "доступен" : "требует подготовки") + "\nПрава: " + (admin ? "получены" : "недостаточно");
        var state = await Api(new { action = "state" });
        prepared = Bool(state, "prepared");
        WorkspaceState.Text = (prepared ? "Диск сохранён" : "Первый запуск") + " • " + (Bool(state, "connected") ? "Шлюз запущен (гостевой интернет не проверен)" : "Шлюз остановлен");
        if (Bool(state, "saved") && Nodes.Items.Count == 0) SavedHint.Text = "Есть сохранённая подписка. Нажмите «Загрузить серверы», чтобы восстановить выбор.";
        var notice = Str(state, "notice"); if (notice.Length > 0) Notice.Text = notice;
    }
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
        SavedHint.Text = Nodes.SelectedItem is Node selected ? "Ранее выбранный сервер: " + selected.Label : "Выберите сервер из списка.";
        Notice.Text = "Список загружен. Подключение ещё не проверено.";
    }
    private async void LoadNodesClick(object sender, RoutedEventArgs e) => await Run(LoadNodes);
    private async void RefreshClick(object sender, RoutedEventArgs e) => await Run(Refresh);
    private void PickImageClick(object sender, RoutedEventArgs e)
    {
        var dlg = new OpenFileDialog { Filter = "Windows ISO или VHDX|*.iso;*.vhdx", CheckFileExists = true };
        if (dlg.ShowDialog() == true) ImagePath.Text = dlg.FileName;
    }
    private async void OpenClick(object sender, RoutedEventArgs e) => await Run(async () =>
    {
        await Refresh();
        if (!admin) throw new InvalidOperationException("Требуются права администратора.");
        if (!hyperv)
        {
            if (MessageBox.Show("Для AI-пространства требуется Hyper-V. Включить компоненты Windows? Может потребоваться перезагрузка. На Windows Home Hyper-V недоступен.", "Подготовка Windows", MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes) return;
            Notice.Text = "Включаем Hyper-V. Не закрывайте окно.";
            var ps = new ProcessStartInfo(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Windows), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")) { UseShellExecute = false, CreateNoWindow = true, RedirectStandardOutput = true, RedirectStandardError = true };
            foreach (var arg in new[] { "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V -All -NoRestart | Out-Null" }) ps.ArgumentList.Add(arg);
            using var p = Process.Start(ps) ?? throw new InvalidOperationException("Не удалось запустить подготовку Windows.");
            var stdout = p.StandardOutput.ReadToEndAsync(); var stderr = p.StandardError.ReadToEndAsync();
            await p.WaitForExitAsync(); await stdout;
            if (p.ExitCode != 0) throw new InvalidOperationException("Hyper-V не включён: " + await stderr);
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
    });
    private async void StopClick(object sender, RoutedEventArgs e) => await Run(async () => { var result = await Api(new { action = "stop" }); Notice.Text = Str(result, "message"); await Refresh(); });
    private void OnClosing(object? sender, CancelEventArgs e)
    {
        if (busy) { e.Cancel = true; return; }
        try { if (backend is { HasExited: false }) backend.Kill(); } catch (InvalidOperationException) { }
        backend?.Dispose(); http.Dispose();
    }
}
