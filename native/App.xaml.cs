using System;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;

namespace Nexus.Desktop;
public partial class App : Application
{
    protected override async void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        if (e.Args.Length == 3 && e.Args[0] == "--controller-broker" && int.TryParse(e.Args[2], out int parent))
        {
            ShutdownMode = ShutdownMode.OnExplicitShutdown;
            try { await ControllerTransport.RunBroker(e.Args[1], parent); Shutdown(0); }
            catch { Shutdown(1); }
            return;
        }
        if (e.Args.Length == 2 && e.Args[0] == "--capture-ui")
        {
            ShutdownMode = ShutdownMode.OnExplicitShutdown;
            try
            {
                var capture = new MainWindow();
                capture.Show();
                await Dispatcher.InvokeAsync(() => capture.CapturePages(e.Args[1]), System.Windows.Threading.DispatcherPriority.ApplicationIdle);
                await capture.CaptureVpnCatalog(e.Args[1]);
                capture.Close();
                Shutdown(0);
            }
            catch { Shutdown(1); }
            return;
        }
        if (e.Args.Length != 0) { Shutdown(2); return; }
        var window = new MainWindow();
        MainWindow = window;
        window.Show();
    }
}
