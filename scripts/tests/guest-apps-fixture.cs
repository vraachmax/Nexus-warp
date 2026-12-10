using System;
using System.IO;
using System.Diagnostics;
using System.Threading;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Media.Imaging;

namespace Nexus.GuestApps
{
    internal static class AppsFixture
    {
        private static void Check(bool success, string stage)
        {
            if (!success) throw new InvalidOperationException(stage);
        }

        private static T Find<T>(DependencyObject root, Predicate<T> match) where T : DependencyObject
        {
            var candidate = root as T;
            if (candidate != null && match(candidate)) return candidate;
            foreach (var child in LogicalTreeHelper.GetChildren(root))
            {
                var node = child as DependencyObject;
                if (node == null) continue;
                candidate = Find(node, match);
                if (candidate != null) return candidate;
            }
            return null;
        }

        private static void VerifyLocalProcessLifecycle(string root, string source)
        {
            string installer = Path.Combine(root, "NexusFixtureInstaller.exe");
            string installed = Path.Combine(root, "installed", "NexusFixtureApp.exe");
            string installMarker = Path.Combine(root, "installed.txt");
            string launchMarker = Path.Combine(root, "launched.txt");
            string store = Path.Combine(root, "integration", "apps.txt");
            var catalog = new AppCatalog(store);
            File.WriteAllText(Path.Combine(root, "fixture-owner.txt"), "local component test");
            File.Copy(source, installer);

            int starts = 0;
            Action<ProcessStartInfo> launch = start =>
            {
                Check(start.FileName == installer && start.Arguments == "" && start.UseShellExecute,
                    "component launches only the fixture installer through the normal shell");
                starts++;
                using (var child = Process.Start(start))
                {
                    Check(child != null, "fixture installer process created");
                    if (!child.WaitForExit(5000))
                    {
                        child.Kill();
                        child.WaitForExit(5000);
                        throw new InvalidOperationException("fixture installer timed out");
                    }
                    Check(child.ExitCode == 0, "fixture installer exit code");
                }
            };
            // Use the same confirmation callback boundary as the guest dialog,
            // with deterministic No/Yes answers in this component harness.
            Check(!GuestInstaller.Start(installer, () => false, launch) && starts == 0 &&
                !File.Exists(installMarker) && !File.Exists(installed), "cancel never executes or writes");
            Console.WriteLine("PASS: declined confirmation prevents real process start and install marker");
            Check(GuestInstaller.Start(installer, () => true, launch) && starts == 1 &&
                File.Exists(installed) && File.ReadAllText(installMarker) == "fixture installed" &&
                catalog.Read().Length == 0, "confirmed installation writes app and marker without registration");
            Console.WriteLine("PASS: confirmed local fixture really ran through Windows shell and installed its test app");

            catalog.Add(installed);
            var view = new AppsWindow(catalog);
            view.Show();
            try
            {
                var list = Find<ListBox>(view, _ => true);
                Check(list != null && list.Items.Count == 1 &&
                    (string)((ListBoxItem)list.Items[0]).Tag == installed && !File.Exists(launchMarker),
                    "registered app visible without automatic launch");
                list.SelectedIndex = 0;
                var button = Find<Button>(view, item => Equals(item.Content, "Запустить"));
                Check(button != null && button.IsEnabled, "real WPF launch action is available");
                button.RaiseEvent(new RoutedEventArgs(Button.ClickEvent));
                var timer = Stopwatch.StartNew();
                while (!File.Exists(launchMarker) && timer.ElapsedMilliseconds < 5000) Thread.Sleep(25);
                Check(File.Exists(launchMarker), "real WPF launch created its process marker");
                // Read only after the writer releases the marker and wait for
                // the known fixture image to be released before cleanup.
                using (var marker = WaitForExclusiveRead(launchMarker))
                using (var reader = new StreamReader(marker))
                    Check(reader.ReadToEnd() == "fixture launched", "only the installed app writes its launch marker");
                using (WaitForExclusiveRead(installed)) { }
            }
            finally { view.Close(); }
            Console.WriteLine("PASS: registered app selected and launched via the real WPF button; separate launch marker observed");

            var reopenedCatalog = new AppCatalog(store);
            var reopened = new AppsWindow(reopenedCatalog);
            reopened.Show();
            try
            {
                var list = Find<ListBox>(reopened, _ => true);
                Check(list != null && list.Items.Count == 1 &&
                    (string)((ListBoxItem)list.Items[0]).Tag == installed, "reopened WPF manager restored the exact app");
            }
            finally { reopened.Close(); }
            reopenedCatalog.Remove(installed);
            Check(new AppCatalog(store).Read().Length == 0 && File.Exists(installed),
                "remove clears the persisted entry and retains the installed app");
            Console.WriteLine("PASS: reopened WPF manager restored the entry; removal preserved the app file");
        }

        private static FileStream WaitForExclusiveRead(string path)
        {
            var timer = Stopwatch.StartNew();
            for (;;)
            {
                try { return File.Open(path, FileMode.Open, FileAccess.Read, FileShare.None); }
                catch (IOException) when (timer.ElapsedMilliseconds < 5000) { Thread.Sleep(25); }
            }
        }

        [STAThread]
        private static void Main(string[] args)
        {
            var root = Path.Combine(Path.GetTempPath(), "nexus-apps-fixture-" + Guid.NewGuid().ToString("N"));
            Directory.CreateDirectory(root);
            try
            {
                var store = Path.Combine(root, "prefs", "apps.txt");
                var catalog = new AppCatalog(store);
                Check(catalog.Read().Length == 0, "fresh catalog");
                foreach (var invalid in new[] { "host.exe", @"\\host\share\app.exe", @"C:\Program Files\app.msi", @"C:\app.exe:stream" })
                {
                    bool rejected = false;
                    try { catalog.Add(invalid); }
                    catch (ArgumentException) { rejected = true; }
                    Check(rejected, "invalid path rejected");
                }
                foreach (var extension in new[] { ".exe", ".msi" })
                {
                    var installer = Path.Combine(root, "Inert installer" + extension);
                    File.WriteAllBytes(installer, new byte[0]);
                    ProcessStartInfo observed = null;
                    Check(!GuestInstaller.Start(installer, () => false, start => observed = start) && observed == null,
                        "cancelled installation never opens the file");
                    Check(GuestInstaller.Start(installer, () => true, start => observed = start)
                        && observed != null && observed.FileName == installer && observed.UseShellExecute
                        && observed.Arguments == "" && observed.Verb == "" && observed.WorkingDirectory == root,
                        "confirmed local installer uses ordinary shell UI, exact file and no arguments");
                    Check(catalog.Read().Length == 0, "opening installer never registers an app");
                }
                bool declinedInvalid = false;
                try { GuestInstaller.Start(Path.Combine(root, "missing.msi"), () => true, _ => { throw new Exception(); }); }
                catch (ArgumentException) { declinedInvalid = true; }
                Check(declinedInvalid, "missing installer rejected");
                Console.WriteLine("PASS: inert EXE/MSI selection, separate confirmation, cancel and missing file; launcher recorded settings only");

                var app = Path.Combine(root, "Учебное приложение.exe");
                File.WriteAllBytes(app, new byte[0]); // Existence fixture only. Never executed.
                catalog.Add(app);
                catalog.Add(app);
                Check(new AppCatalog(store).Read().Length == 1, "saved once across catalog instances");

                var application = new Application { ShutdownMode = ShutdownMode.OnExplicitShutdown };
                var window = new AppsWindow(catalog);
                window.Show();
                window.UpdateLayout();
                var list = Find<ListBox>(window, _ => true);
                Check(list != null && list.Items.Count == 1 && ((ListBoxItem)list.Items[0]).Content.ToString() == "Учебное приложение"
                    && window.ActualWidth >= 540, "native guest apps window rendered the saved entry");
                var bitmap = new RenderTargetBitmap((int)window.ActualWidth, (int)window.ActualHeight, 96, 96, PixelFormats.Pbgra32);
                bitmap.Render(window);
                var encoder = new PngBitmapEncoder();
                encoder.Frames.Add(BitmapFrame.Create(bitmap));
                using (var image = File.Create(args[0])) encoder.Save(image);
                window.Close();

                catalog.Remove(app);
                Check(new AppCatalog(store).Read().Length == 0 && File.Exists(app), "remove preference only");
                Check(!AppCatalog.Available(Path.Combine(root, "absent.exe")), "missing app unavailable");
                Console.WriteLine("PASS: inert catalog input, persistence, duplicate, removal and WPF rendering");
                VerifyLocalProcessLifecycle(root, args[1]);
                application.Shutdown();
                Console.WriteLine("PASS: Windows component integration with CI-owned processes; no Hyper-V guest");
            }
            finally { Directory.Delete(root, true); }
        }
    }
}
