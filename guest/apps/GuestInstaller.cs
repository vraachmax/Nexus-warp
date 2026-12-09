using System;
using System.Diagnostics;
using System.IO;

namespace Nexus.GuestApps
{
    internal static class GuestInstaller
    {
        internal static bool Start(string path, Func<bool> confirm, Action<ProcessStartInfo> launch)
        {
            path = AppCatalog.Normalize(path, allowMsi: true);
            if (!AppCatalog.Available(path, allowMsi: true)) throw new ArgumentException();
            if (!confirm()) return false;
            if (!AppCatalog.Available(path, allowMsi: true)) throw new ArgumentException();
            // The Windows shell handles the normal EXE/MSI interface and consent.
            launch(new ProcessStartInfo(path) { UseShellExecute = true, WorkingDirectory = Path.GetDirectoryName(path) });
            return true;
        }
    }
}
