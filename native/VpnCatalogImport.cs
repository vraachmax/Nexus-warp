using System;
using System.Collections.Generic;
using System.IO;
using System.Text.Json;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;

namespace Nexus.Desktop;

public partial class MainWindow
{
    private readonly TextBlock subscriptionStatus;

    private void SetSubscriptionStatus(string message)
    {
        subscriptionStatus.Text = message;
        subscriptionStatus.Visibility = message.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
    }

    private Task RunVpnCatalogLoad(bool import, Func<Task<JsonElement>> request) => Run(async () =>
    {
        SetSubscriptionStatus(import ? "Загрузка подписки…" : "Чтение сохранённого каталога…");
        JsonElement result;
        try { result = await request(); }
        catch (ControllerRequestException ex)
        {
            SetSubscriptionStatus(ex.Code switch
            {
                "catalog-fetch" => "Не удалось получить подписку. Проверьте её доступность и срок действия у провайдера.",
                "catalog-content" => "В подписке нет поддерживаемых серверов. Проверьте формат у провайдера.",
                "catalog-format" => "Запросите у провайдера совместимую ссылку подписки.",
                "catalog-input" => "Проверьте ссылку и параметры импорта.",
                "catalog-limit" => "Не удалось обновить каталог. Проверьте лимиты числа подписок и серверов.",
                "catalog-store" => "Не удалось прочитать или сохранить каталог. Проверьте состояние службы NEXUS.",
                "catalog-reply" => CatalogReplyFailure,
                _ => CatalogControllerFailure
            });
            return;
        }

        try { ApplyVpnCatalog(result, requireServers: import); }
        catch (InvalidDataException) { SetSubscriptionStatus(CatalogReplyFailure); return; }

        SetSubscriptionStatus("");
        if (import) SubscriptionEntryPanel.Visibility = Visibility.Collapsed;
        Notice.Text = import ? "Подписка сохранена. Подключение ещё не проверено." : "Каталог восстановлен.";
    }, () => SetSubscriptionStatus(CatalogControllerFailure), keepCatalogInteractive: true);

    private const string CatalogControllerFailure =
        "Не удалось завершить запрос к службе NEXUS. Проверьте службу и загрузите сохранённый каталог без ссылки.";
    private const string CatalogReplyFailure =
        "Не удалось показать ответ каталога. Загрузите сохранённый каталог без ссылки.";

    private void ApplyVpnCatalog(JsonElement reply, bool requireServers = false)
    {
        static JsonElement ArrayProperty(JsonElement obj, string name, int maximum)
        {
            if (obj.ValueKind != JsonValueKind.Object || !obj.TryGetProperty(name, out var array) ||
                array.ValueKind != JsonValueKind.Array || array.GetArrayLength() > maximum)
                throw new InvalidDataException(CatalogReplyFailure);
            return array;
        }
        static string RequiredString(JsonElement obj, string name)
        {
            if (obj.ValueKind != JsonValueKind.Object || string.IsNullOrWhiteSpace(Str(obj, name)))
                throw new InvalidDataException(CatalogReplyFailure);
            return Str(obj, name);
        }

        var sources = ArrayProperty(reply, "sources", 32);
        var sourceIds = new HashSet<string>();
        foreach (var source in sources.EnumerateArray())
        {
            if (!sourceIds.Add(RequiredString(source, "id")))
                throw new InvalidDataException(CatalogReplyFailure);
            RequiredString(source, "label");
        }

        var rows = ArrayProperty(reply, "nodes", 2000);
        if (requireServers && rows.GetArrayLength() == 0) throw new InvalidDataException(CatalogReplyFailure);
        var nodes = new List<Node>(rows.GetArrayLength());
        var nodeSources = new Dictionary<string, string>();
        var nodeEngines = new Dictionary<string, string>();
        foreach (var row in rows.EnumerateArray())
        {
            var node = new Node(RequiredString(row, "id"), RequiredString(row, "label"));
            string source = RequiredString(row, "sourceID");
            string engine = RequiredString(row, "engine");
            if (!sourceIds.Contains(source) || !nodeSources.TryAdd(node.Id, source) ||
                engine is not ("xray" or "mihomo" or "auto"))
                throw new InvalidDataException(CatalogReplyFailure);
            nodeEngines.Add(node.Id, engine);
            nodes.Add(node);
        }

        string selected = catalogMode == "vpn" && Nodes.SelectedItem is Node selectedNode
            ? selectedNode.Id : vpnCatalogSelection;
        var sourceSnapshot = sources.Clone();
        applyingCatalog = true;
        try
        {
            catalogMode = "vpn";
            vpnSourcesByNode = nodeSources;
            vpnEnginesByNode = nodeEngines;
            savedVpnSources = sourceSnapshot;
            // Direct items are also used by AI Space and the baseline screenshot fixture.
            if (Nodes.ItemsSource is null) Nodes.Items.Clear();
            ServerSearch.Clear();
            Nodes.ItemsSource = nodes;
            Nodes.SelectedItem = nodes.Find(n => n.Id == selected);
            if (Nodes.SelectedItem is null && VpnProfiles.SelectedItem is null)
                SelectedVpn.Text = "Выберите WireGuard";
            NodeCount.Text = nodes.Count.ToString();
            EmptyNodes.Visibility = nodes.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
            catalogAvailable = nodes.Count > 0;
            UpdatePowerAppearance();
            SavedHint.Text = catalogAvailable
                ? $"Подписок: {sourceIds.Count} · серверов: {nodes.Count} · сохранено локально"
                : "Добавьте подписку провайдера.";
            SetupCatalogMenu();
        }
        finally { applyingCatalog = false; }
    }
}
