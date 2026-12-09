using System;
using System.Diagnostics;
using System.IO;
using System.Management;
using System.Linq;
using System.Security.Principal;
using System.Threading;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Media;
using Microsoft.Win32;

namespace Nexus.GuestApps
{
    internal static class WorkspaceApps
    {
        [STAThread]
        private static void Main()
        {
            if (!IsSetupMedia() || !IsHyperVGuest())
            {
                MessageBox.Show("Откройте программу с диска NEXUS внутри гостевой Windows в AI Space.", "NEXUS · Мои приложения");
                return;
            }
            using (var user = WindowsIdentity.GetCurrent())
            using (var instance = new Mutex(false, "Local\\NexusWorkspaceApps-" + user.User.Value))
            {
                bool acquired;
                try { acquired = instance.WaitOne(0); }
                catch (AbandonedMutexException) { acquired = true; }
                if (!acquired) return;
                try
                {
                    var path = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                        "NexusWorkspace", "apps.txt");
                    new Application().Run(new AppsWindow(new AppCatalog(path)));
                }
                finally { instance.ReleaseMutex(); }
            }
        }

        private static bool IsSetupMedia()
        {
            try
            {
                var drive = new DriveInfo(Path.GetPathRoot(AppDomain.CurrentDomain.BaseDirectory));
                return drive.DriveType == DriveType.CDRom &&
                    string.Equals(drive.VolumeLabel, "NEXUS", StringComparison.OrdinalIgnoreCase);
            }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException || ex is ArgumentException)
            { return false; }
        }

        private static bool IsHyperVGuest()
        {
            try
            {
                using (var query = new ManagementObjectSearcher("SELECT Manufacturer, Model FROM Win32_ComputerSystem"))
                using (var results = query.Get())
                    foreach (ManagementObject item in results)
                        using (item)
                            if (string.Equals(item["Manufacturer"] as string, "Microsoft Corporation", StringComparison.Ordinal) &&
                                string.Equals(item["Model"] as string, "Virtual Machine", StringComparison.Ordinal))
                                return true;
            }
            catch (ManagementException) { }
            catch (UnauthorizedAccessException) { }
            return false;
        }
    }

    internal sealed class AppsWindow : Window
    {
        private static readonly Brush Fore = ColorBrush("#F0F2F7");
        private static readonly Brush Muted = ColorBrush("#B3C2CD");
        private static readonly Brush Canvas = ColorBrush("#0C151E");
        private static readonly Brush Card = ColorBrush("#172D38");
        private static readonly Brush Line = ColorBrush("#38515E");
        private static readonly Brush Accent = ColorBrush("#13D9DE");
        private readonly AppCatalog catalog;
        private readonly ListBox list = new ListBox { MinHeight = 120, MaxHeight = 170 };
        private readonly TextBlock status = new TextBlock { TextWrapping = TextWrapping.Wrap, Foreground = Muted };
        private Button open, remove;

        internal AppsWindow(AppCatalog catalog)
        {
            this.catalog = catalog;
            Title = "NEXUS · Приложения AI Space";
            Width = 700; Height = 580; MinWidth = 540; MinHeight = 410;
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            Background = Canvas; Foreground = Fore; FontFamily = new FontFamily("Segoe UI");
            var body = new StackPanel { Margin = new Thickness(22) };
            Content = new ScrollViewer { Content = body, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
            body.Children.Add(new TextBlock { Text = "Приложения AI Space", FontSize = 29, FontWeight = FontWeights.SemiBold });
            body.Children.Add(new TextBlock { Text = "Список хранится в этом профиле гостевой Windows.", Foreground = Muted,
                Margin = new Thickness(0, 3, 0, 16), TextWrapping = TextWrapping.Wrap });
            var builtIn = new StackPanel();
            builtIn.Children.Add(new TextBlock { Text = "Встроенные", FontWeight = FontWeights.SemiBold, FontSize = 16 });
            var explorer = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Windows), "explorer.exe");
            var explorerButton = MakeButton("Проводник", () => Launch(explorer), false);
            explorerButton.IsEnabled = AppCatalog.Available(explorer);
            builtIn.Children.Add(explorerButton);
            body.Children.Add(WrapCard(builtIn));

            var myApps = new StackPanel();
            myApps.Children.Add(new TextBlock { Text = "Мои приложения", FontWeight = FontWeights.SemiBold, FontSize = 16 });
            myApps.Children.Add(new TextBlock { Text = "Выберите установщик в госте, завершите установку и добавьте EXE приложения.",
                Foreground = Muted, TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 4, 0, 0) });
            var installActions = new WrapPanel();
            var install = MakeButton("Выбрать установщик…", Install, true);
            installActions.Children.Add(install);
            var browser = new[] { Environment.SpecialFolder.ProgramFilesX86, Environment.SpecialFolder.ProgramFiles }
                .Select(folder => Environment.GetFolderPath(folder))
                .Where(folder => !string.IsNullOrEmpty(folder))
                .Select(folder => Path.Combine(folder, "Microsoft", "Edge", "Application", "msedge.exe"))
                .FirstOrDefault(path => AppCatalog.Available(path));
            if (browser != null)
                installActions.Children.Add(MakeButton("Открыть браузер гостя", () => OpenBrowser(browser), false));
            myApps.Children.Add(installActions);
            list.Background = Canvas; list.Foreground = Fore; list.BorderBrush = Line;
            list.Margin = new Thickness(0, 8, 0, 6);
            AutomationProperties.SetName(list, "Мои приложения");
            list.SelectionChanged += (_, __) => UpdateButtons();
            myApps.Children.Add(list);
            var actions = new WrapPanel();
            var add = MakeButton("Добавить приложение", Add, true);
            actions.Children.Add(add);
            open = MakeButton("Запустить", () => { var item = list.SelectedItem as ListBoxItem; if (item != null) Launch((string)item.Tag); }, false);
            remove = MakeButton("Убрать из списка", Remove, false);
            actions.Children.Add(open); actions.Children.Add(remove);
            myApps.Children.Add(actions);
            AutomationProperties.SetLiveSetting(status, AutomationLiveSetting.Polite);
            myApps.Children.Add(status);
            body.Children.Add(WrapCard(myApps));
            Reload(null);
            Loaded += (_, __) => install.Focus();
        }

        private void Reload(string selected)
        {
            list.Items.Clear();
            try
            {
                foreach (var path in catalog.Read())
                {
                    string label = Path.GetFileNameWithoutExtension(path);
                    var item = new ListBoxItem { Tag = path, Content = label + (AppCatalog.Available(path) ? "" : " · файл недоступен") };
                    list.Items.Add(item);
                    if (StringComparer.OrdinalIgnoreCase.Equals(selected, path)) list.SelectedItem = item;
                }
                status.Text = list.Items.Count == 0 ? "Выберите EXE уже установленного приложения в госте." : "";
            }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException || ex is ArgumentException)
            { status.Text = "Не удалось прочитать список приложений."; }
            UpdateButtons();
        }

        private void Install()
        {
            var picker = new OpenFileDialog { Filter = "Установщики Windows (*.exe;*.msi)|*.exe;*.msi",
                CheckFileExists = true, Multiselect = false, DereferenceLinks = false,
                Title = "Выберите установщик на диске гостя" };
            if (picker.ShowDialog(this) != true) return;
            try
            {
                if (GuestInstaller.Start(picker.FileName, () => MessageBox.Show(this,
                    "Открыть установщик «" + Path.GetFileName(picker.FileName) + "» в гостевой Windows? Продолжение установки подтверждается в окне установщика.",
                    Title, MessageBoxButton.YesNo, MessageBoxImage.Question, MessageBoxResult.No) == MessageBoxResult.Yes,
                    start => Process.Start(start)))
                    status.Text = "Установщик открыт. После завершения выберите EXE установленного приложения.";
            }
            catch (ArgumentException) { status.Text = "Выберите файл EXE или MSI на локальном диске гостя."; }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException || ex is System.ComponentModel.Win32Exception)
            { status.Text = "Windows не открыла установщик."; }
        }

        private void OpenBrowser(string path)
        {
            if (!AppCatalog.Available(path)) { status.Text = "Браузер гостя недоступен."; return; }
            try
            {
                Process.Start(new ProcessStartInfo(path, "about:blank") { UseShellExecute = false,
                    WorkingDirectory = Path.GetDirectoryName(path) });
            }
            catch (System.ComponentModel.Win32Exception) { status.Text = "Windows не смогла открыть браузер."; }
        }

        private void Add()
        {
            var picker = new OpenFileDialog { Filter = "Приложения Windows (*.exe)|*.exe", CheckFileExists = true,
                Multiselect = false, DereferenceLinks = false, Title = "Выберите установленное приложение в госте" };
            if (picker.ShowDialog(this) != true) return;
            try
            {
                catalog.Add(picker.FileName);
                Reload(AppCatalog.Normalize(picker.FileName));
            }
            catch (ArgumentException) { status.Text = "Выберите EXE на локальном диске гостя, без ярлыков и перенаправлений."; }
            catch (InvalidOperationException) { status.Text = "В списке уже 64 приложения. Сначала уберите ненужное."; }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException)
            { status.Text = "Не удалось сохранить приложение."; }
        }

        private void Remove()
        {
            var item = list.SelectedItem as ListBoxItem;
            if (item == null || MessageBox.Show(this, "Убрать запись из списка? Приложение останется в Windows.",
                Title, MessageBoxButton.YesNo, MessageBoxImage.Question) != MessageBoxResult.Yes) return;
            try { catalog.Remove((string)item.Tag); Reload(null); }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException || ex is ArgumentException)
            { status.Text = "Не удалось убрать запись из списка."; }
        }

        private void Launch(string path)
        {
            if (!AppCatalog.Available(path)) { status.Text = "Файл приложения недоступен."; UpdateButtons(); return; }
            try { Process.Start(new ProcessStartInfo(path) { UseShellExecute = false, WorkingDirectory = Path.GetDirectoryName(path) }); }
            catch (System.ComponentModel.Win32Exception) { status.Text = "Windows не смогла запустить приложение."; }
        }

        private void UpdateButtons()
        {
            var item = list.SelectedItem as ListBoxItem;
            open.IsEnabled = item != null && AppCatalog.Available((string)item.Tag);
            remove.IsEnabled = item != null;
        }

        private static Brush ColorBrush(string value) => (Brush)new BrushConverter().ConvertFromString(value);
        private static Border WrapCard(UIElement child) => new Border { Background = Card, BorderBrush = Line,
            BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(10), Padding = new Thickness(13),
            Margin = new Thickness(0, 0, 0, 10), Child = child };
        private static Button MakeButton(string title, Action run, bool primary)
        {
            var button = new Button { Content = title, Background = primary ? Accent : Card,
                Foreground = primary ? Canvas : Fore, BorderBrush = Accent, Padding = new Thickness(11, 6, 11, 6),
                Margin = new Thickness(0, 6, 8, 7), HorizontalAlignment = HorizontalAlignment.Left };
            // The system disabled theme uses a pale surface with this custom
            // foreground. Keep actions readable and retain keyboard focus.
            var edge = new FrameworkElementFactory(typeof(Border));
            edge.SetValue(Border.CornerRadiusProperty, new CornerRadius(6));
            edge.SetValue(Border.BorderThicknessProperty, new Thickness(1));
            edge.SetValue(Border.BorderBrushProperty, new TemplateBindingExtension(Button.BorderBrushProperty));
            edge.SetValue(Border.BackgroundProperty, new TemplateBindingExtension(Button.BackgroundProperty));
            edge.SetValue(Border.PaddingProperty, new TemplateBindingExtension(Button.PaddingProperty));
            var content = new FrameworkElementFactory(typeof(ContentPresenter));
            edge.AppendChild(content);
            button.Template = new ControlTemplate(typeof(Button)) { VisualTree = edge };
            button.IsEnabledChanged += (_, __) =>
            {
                button.Background = button.IsEnabled && primary ? Accent : Card;
                button.Foreground = button.IsEnabled ? (primary ? Canvas : Fore) : Muted;
                button.BorderBrush = button.IsEnabled ? Accent : Line;
            };
            button.Click += (_, __) => run();
            return button;
        }
    }
}
