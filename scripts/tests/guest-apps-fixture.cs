using System;
using System.IO;
using System.Diagnostics;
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

        private static ListBox FindList(DependencyObject root)
        {
            var list = root as ListBox;
            if (list != null) return list;
            foreach (var child in LogicalTreeHelper.GetChildren(root))
            {
                var node = child as DependencyObject;
                if (node == null) continue;
                list = FindList(node);
                if (list != null) return list;
            }
            return null;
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
                var list = FindList(window);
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
                application.Shutdown();
                Console.WriteLine("PASS: synthetic guest catalog input, persistence, duplicate, removal and WPF rendering; no guest boot or app launch");
            }
            finally { Directory.Delete(root, true); }
        }
    }
}
