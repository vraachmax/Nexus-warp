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
                "catalog-content" => FormatSubscriptionDiagnostic(ex.Diagnostic) ??
                    "В подписке нет поддерживаемых серверов. Проверьте формат у провайдера.",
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
        if (import && result.TryGetProperty("diagnostic", out var diagnostic) &&
            diagnostic.ValueKind == JsonValueKind.Object &&
            diagnostic.TryGetProperty("skipped", out var skipped) && skipped.ValueKind == JsonValueKind.Number &&
            skipped.TryGetInt32(out int count) && count > 0 &&
            FormatSubscriptionDiagnostic(diagnostic) is string details)
            Notice.Text += " " + details;
    }, () => SetSubscriptionStatus(CatalogControllerFailure), keepCatalogInteractive: true);

    private Task RunSubscriptionPreview(Func<Task<JsonElement>> request) => Run(async () =>
    {
        string message;
        try
        {
            var result = await request();
            message = result.ValueKind == JsonValueKind.Object && result.TryGetProperty("diagnostic", out var diagnostic)
                ? FormatSubscriptionDiagnostic(diagnostic) ?? CatalogReplyFailure : CatalogReplyFailure;
        }
        catch (ControllerRequestException ex)
        {
            message = ex.Code switch
            {
                "catalog-content" => FormatSubscriptionDiagnostic(ex.Diagnostic) ?? CatalogReplyFailure,
                "catalog-fetch" => "Не удалось получить ответ подписки.",
                "catalog-format" => "Запросите у провайдера совместимую ссылку подписки.",
                "catalog-input" => "Проверьте ссылку и параметры проверки формата.",
                _ => CatalogControllerFailure
            };
        }
        ShowSubscriptionPreview(message);
    }, () => ShowSubscriptionPreview(CatalogControllerFailure), keepCatalogInteractive: currentPage == "vpn");

    private void ShowSubscriptionPreview(string message)
    {
        if (currentPage == "vpn")
        {
            SubscriptionEntryPanel.Visibility = Visibility.Visible;
            SetSubscriptionStatus(message);
        }
        else Notice.Text = message;
    }

    private static string? FormatSubscriptionDiagnostic(JsonElement value)
    {
        if (value.ValueKind != JsonValueKind.Object) return null;
        static int Count(JsonElement value, string key, int maximum) =>
            value.TryGetProperty(key, out var count) && count.ValueKind == JsonValueKind.Number &&
            count.TryGetInt32(out int n) && n >= 0 && n <= maximum ? n : -1;
        string? format = Str(value, "format") switch
        {
            "unknown" => null,
            "html" => "HTML",
            "share-links" => "список ссылок",
            "structured-json" => "JSON",
            "clash-yaml" => "Clash/Mihomo",
            _ => ""
        };
        int importable = Count(value, "importable", 1000);
        int skipped = Count(value, "skipped", 2000);
        // New controllers report encryption as a subset, not an extra skipped row.
        int security = Count(value, "unsupportedSecurity", 1000);
        int encryption = value.TryGetProperty("unsupportedEncryption", out _)
            ? Count(value, "unsupportedEncryption", security) : 0;
        if (security < 0 || encryption < 0) return null;
        var categories = new (int Count, string Label)[]
        {
            (Count(value, "parseSkipped", 2000), "Отброшено при разборе"),
            (Count(value, "malformedParameters", 1000), "Некорректные или отсутствующие параметры"),
            (Count(value, "unprotectedSecurity", 1000), "Без защиты TLS или REALITY"),
            (security - encryption, "Неподдерживаемый режим безопасности"),
            (encryption, "Неподдерживаемое шифрование VLESS (encryption)"),
            (Count(value, "incompatibleCertificateOptions", 1000), "Несовместимые параметры проверки сертификата"),
            (Count(value, "unsupportedTransport", 1000), "Неподдерживаемый транспорт или его параметры"),
            (Count(value, "otherRejected", 1000), "Другие отклонённые записи")
        };
        int total = 0;
        var descriptions = new List<string>();
        foreach (var category in categories)
        {
            if (category.Count < 0) return null;
            total += category.Count;
            if (category.Count > 0) descriptions.Add($"{category.Label}: {category.Count}.");
        }
        if (format == "" || importable < 0 || skipped < 0 || total != skipped) return null;

        string? reason = Str(value, "reason") switch
        {
            "" when importable > 0 => "Формат проверен. Подключение не проверялось.",
            "empty" => "Получен пустой ответ.",
            "html" => "Получена HTML-страница вместо подписки.",
            "unrecognized-encoding" => "Не удалось распознать кодировку ответа.",
            "unrecognized-content" => "Не удалось распознать формат ответа.",
            "malformed-json" => "Получен некорректный JSON.",
            "invalid-clash" => "Не удалось разобрать структуру Clash/Mihomo.",
            "no-valid-servers" => "В ответе нет пригодных для импорта серверов.",
            "body-limit" => "Ответ превышает допустимый размер.",
            "row-limit" => "В ответе больше 1000 записей.",
            _ => null
        };
        if (reason is null) return null;
        string prefix = format is null ? reason : $"{reason} Формат: {format}.";
        return $"{prefix} Пригодны: {importable}. Пропущено: {skipped}." +
            (descriptions.Count > 0 ? " " + string.Join(" ", descriptions) : "");
    }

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
