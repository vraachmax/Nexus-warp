using System;
using System.IO;

internal static class LocalPackage
{
    private static int Main(string[] args)
    {
        if (args.Length != 0 || Environment.GetEnvironmentVariable("GITHUB_ACTIONS") != "true" ||
            Environment.GetEnvironmentVariable("RUNNER_ENVIRONMENT") != "github-hosted")
            return 2;

        string self = typeof(LocalPackage).Assembly.Location;
        string folder = Path.GetDirectoryName(self);
        string name = Path.GetFileName(self);
        bool installing = name == "NexusFixtureInstaller.exe";
        bool opening = name == "NexusFixtureApp.exe" && Path.GetFileName(folder) == "installed";
        if (!installing && !opening) return 2;
        string root = installing ? folder : Path.GetDirectoryName(folder);
        if (!string.Equals(Path.GetDirectoryName(root), Path.GetTempPath().TrimEnd(Path.DirectorySeparatorChar),
                StringComparison.OrdinalIgnoreCase) ||
            !Path.GetFileName(root).StartsWith("nexus-apps-fixture-", StringComparison.Ordinal) ||
            !File.Exists(Path.Combine(root, "fixture-owner.txt")))
            return 2;

        if (installing)
        {
            string target = Directory.CreateDirectory(Path.Combine(root, "installed")).FullName;
            File.Copy(self, Path.Combine(target, "NexusFixtureApp.exe"));
            File.WriteAllText(Path.Combine(root, "installed.txt"), "fixture installed");
        }
        else
        {
            File.WriteAllText(Path.Combine(root, "launched.txt"), "fixture launched");
        }

        return 0;
    }
}
