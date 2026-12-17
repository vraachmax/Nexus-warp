using System;
using System.IO;
using System.Linq;
using System.Text.Json;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Media.Imaging;

namespace Nexus.Desktop;

public partial class MainWindow
{
    // Part of the existing installed --capture-ui smoke. It uses the real controls
    // and import result path with local DTOs, without authorizing or opening a pipe.
    internal async Task CaptureVpnCatalog(string directory)
    {
        const string label = "Германия · тестовый сервер";
        var sources = new[] { new { id = "fixture-source", label = "Синтетическая подписка" } };
        var first = new { id = "fixture-node", label, sourceID = "fixture-source", engine = "xray" };
        JsonElement Reply(int count) => JsonSerializer.SerializeToElement(new
        {
            sources,
            nodes = Enumerable.Range(0, count).Select(i => i == 0 ? first :
                new { id = $"fixture-node-{i}", label = $"Тестовый сервер {i}", first.sourceID, first.engine })
        });

        void Assert(bool condition, string phase)
        {
            if (!condition) throw new InvalidOperationException("Installed VPN catalog capture: " + phase);
        }

        static bool RenderedText(DependencyObject? element, string expected)
        {
            if (element is null) return false;
            if (element is TextBlock text && text.IsVisible && text.Text == expected) return true;
            for (int i = 0; i < VisualTreeHelper.GetChildrenCount(element); i++)
                if (RenderedText(VisualTreeHelper.GetChild(element, i), expected)) return true;
            return false;
        }

        void Capture(string name)
        {
            Notice.Text = "ТЕСТОВЫЕ ДАННЫЕ · подключение не выполнялось";
            DesignSurface.UpdateLayout();
            var bitmap = new RenderTargetBitmap(1536, 960, 96, 96, PixelFormats.Pbgra32);
            bitmap.Render(DesignSurface);
            var encoder = new PngBitmapEncoder();
            encoder.Frames.Add(BitmapFrame.Create(bitmap));
            using var file = File.Create(Path.Combine(directory, name + ".png"));
            encoder.Save(file);
        }

        ShowPage("vpn");
        SubscriptionEntryPanel.Visibility = Visibility.Visible;
        await RunVpnCatalogLoad(true, () => Task.FromResult(Reply(2)));
        Assert(Nodes.Items.Count == 2 && Nodes.SelectedItem is null &&
            SubscriptionEntryPanel.Visibility == Visibility.Collapsed, "successful import keeps connection and selection explicit");
        Nodes.SelectedIndex = 0;
        var selected = Nodes.SelectedItem;
        var oldMenu = Nodes.ContextMenu;
        var oldHint = SavedHint.Text;
        DesignSurface.UpdateLayout();
        var container = Nodes.ItemContainerGenerator.ContainerFromIndex(0);
        Assert(RenderedText(container, label) && RenderedText(container, "Германия") &&
            SelectedVpn.Text == label, "server and region rendered and selectable");

        SubscriptionEntryPanel.Visibility = Visibility.Visible;
        var delayed = new TaskCompletionSource<JsonElement>(TaskCreationOptions.RunContinuationsAsynchronously);
        var load = RunVpnCatalogLoad(true, () => delayed.Task);
        DesignSurface.UpdateLayout();
        Assert(!load.IsCompleted && Nodes.IsEnabled && ServerSearch.IsEnabled && !Link.IsEnabled &&
            subscriptionStatus.IsVisible && subscriptionStatus.Text == "Загрузка подписки…",
            "previous catalog readable while import is pending");
        ServerSearch.Text = "Германия";
        Assert(Nodes.Items.Count == 1 && ReferenceEquals(Nodes.SelectedItem, selected), "pending catalog search and selection");
        ServerSearch.Clear();
        Capture("vpn-subscription-pending");

        // A valid first node plus malformed second node used to clear or partially replace the list.
        delayed.SetResult(JsonSerializer.SerializeToElement(new { sources, nodes = new object[] { first, 17 } }));
        await load;
        Assert(subscriptionStatus.IsVisible && subscriptionStatus.Text == CatalogReplyFailure &&
            Nodes.Items.Count == 2 && ReferenceEquals(Nodes.SelectedItem, selected) &&
            ReferenceEquals(Nodes.ContextMenu, oldMenu) && SavedHint.Text == oldHint && Link.IsEnabled,
            "partial reply rejected with catalog, selection, menu and retry intact");
        Capture("vpn-subscription-failure");

        foreach (var (code, prefix) in new[]
        {
            ("catalog-fetch", "Не удалось получить подписку."),
            ("catalog-content", "В подписке нет поддерживаемых серверов."),
            ("catalog-store", "Не удалось прочитать или сохранить каталог.")
        })
        {
            await RunVpnCatalogLoad(true, () => Task.FromException<JsonElement>(
                new ControllerRequestException("RAW_PRIVATE_PAYLOAD", code)));
            Assert(subscriptionStatus.IsVisible && subscriptionStatus.Text.StartsWith(prefix, StringComparison.Ordinal) &&
                !subscriptionStatus.Text.Contains("RAW_PRIVATE_PAYLOAD", StringComparison.Ordinal) &&
                ReferenceEquals(Nodes.SelectedItem, selected) && Nodes.Items.Count == 2, code);
        }

        var redacted = JsonSerializer.SerializeToElement(new
        {
            format = "share-links", reason = "no-valid-servers", importable = 0, skipped = 6,
            parseSkipped = 1, malformedParameters = 1, unprotectedSecurity = 1, unsupportedSecurity = 1,
            incompatibleCertificateOptions = 1,
            unsupportedTransport = 1, otherRejected = 0, raw = "RAW_PRIVATE_PAYLOAD"
        });
        Task<JsonElement> ContentFailure() => Task.FromException<JsonElement>(
            new ControllerRequestException("RAW_PRIVATE_PAYLOAD", "catalog-content", redacted));
        await RunVpnCatalogLoad(true, ContentFailure);
        string importDiagnostic = subscriptionStatus.Text;
        await RunSubscriptionPreview(ContentFailure);
        Assert(subscriptionStatus.IsVisible && subscriptionStatus.Text == importDiagnostic &&
            importDiagnostic.Contains("Отброшено при разборе: 1.", StringComparison.Ordinal) &&
            importDiagnostic.Contains("Некорректные или отсутствующие параметры: 1.", StringComparison.Ordinal) &&
            importDiagnostic.Contains("Без защиты TLS или REALITY: 1.", StringComparison.Ordinal) &&
            importDiagnostic.Contains("Неподдерживаемый режим безопасности: 1.", StringComparison.Ordinal) &&
            importDiagnostic.Contains("Несовместимые параметры проверки сертификата: 1.", StringComparison.Ordinal) &&
            importDiagnostic.Contains("Неподдерживаемый транспорт или его параметры: 1.", StringComparison.Ordinal) &&
            !importDiagnostic.Contains("RAW_PRIVATE_PAYLOAD", StringComparison.Ordinal) &&
            ReferenceEquals(Nodes.SelectedItem, selected), "shared redacted preview and import diagnostic");
        Capture("vpn-subscription-diagnostic");

        var mixed = JsonSerializer.SerializeToElement(new
        {
            format = "share-links", reason = "no-valid-servers", importable = 0, skipped = 3,
            parseSkipped = 0, malformedParameters = 0, unprotectedSecurity = 0, unsupportedSecurity = 3,
            unsupportedEncryption = 2, incompatibleCertificateOptions = 0, unsupportedTransport = 0,
            otherRejected = 0, raw = "RAW_PRIVATE_PAYLOAD"
        });
        await RunVpnCatalogLoad(true, () => Task.FromException<JsonElement>(
            new ControllerRequestException("RAW_PRIVATE_PAYLOAD", "catalog-content", mixed)));
        Assert(subscriptionStatus.IsVisible &&
            subscriptionStatus.Text.Contains("Пригодны: 0. Пропущено: 3.", StringComparison.Ordinal) &&
            subscriptionStatus.Text.Contains("Неподдерживаемый режим безопасности: 1.", StringComparison.Ordinal) &&
            subscriptionStatus.Text.Contains("Неподдерживаемое шифрование VLESS (encryption): 2.", StringComparison.Ordinal) &&
            !subscriptionStatus.Text.Contains("RAW_PRIVATE_PAYLOAD", StringComparison.Ordinal) &&
            ReferenceEquals(Nodes.SelectedItem, selected), "redacted encryption count is a security subset");

        await RunSubscriptionPreview(() => Task.FromResult(JsonSerializer.SerializeToElement(new
        {
            diagnostic = new { format = "structured-json", importable = 1, skipped = 2, parseSkipped = 2,
                malformedParameters = 0, unprotectedSecurity = 0, unsupportedSecurity = 0,
                incompatibleCertificateOptions = 0, unsupportedTransport = 0, otherRejected = 0 },
            raw = "RAW_PRIVATE_PAYLOAD"
        })));
        Assert(subscriptionStatus.Text.Contains("Пригодны: 1. Пропущено: 2.", StringComparison.Ordinal) &&
            !subscriptionStatus.Text.Contains("RAW_PRIVATE_PAYLOAD", StringComparison.Ordinal), "preview success counts");

        await RunSubscriptionPreview(() => Task.FromResult(JsonSerializer.SerializeToElement(new
        {
            diagnostic = new { format = "RAW_PRIVATE_PAYLOAD", importable = 1001, skipped = 0, unsupportedTransport = 0 }
        })));
        Assert(subscriptionStatus.Text == CatalogReplyFailure && ReferenceEquals(Nodes.SelectedItem, selected),
            "unknown fields and out-of-bounds counts are not rendered");

        await RunVpnCatalogLoad(true, () => Task.FromResult(Reply(2000)));
        DesignSurface.UpdateLayout();
        Assert(NodeCount.Text == "2000" && Nodes.Items.Count == 2000 &&
            Nodes.SelectedItem is Node { Id: "fixture-node" } && SelectedVpn.Text == label &&
            RenderedText(Nodes.ItemContainerGenerator.ContainerFromIndex(0), "Германия") &&
            ordinaryVpn.Snapshot is null && Equals(VpnPower.Tag, "ready"), "large catalog rendered without connecting");
        Capture("vpn-subscription-large");
    }
}
