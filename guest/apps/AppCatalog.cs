using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;

namespace Nexus.GuestApps
{
    internal sealed class AppCatalog
    {
        private const int Limit = 64;
        private readonly string file;

        internal AppCatalog(string file) { this.file = file; }

        internal string[] Read()
        {
            if (!File.Exists(file)) return new string[0];
            if (new FileInfo(file).Length > 128 * 1024) throw new InvalidDataException();
            var entries = File.ReadAllLines(file);
            if (entries.Length > Limit || entries.Any(path => Normalize(path) != path) ||
                entries.Distinct(StringComparer.OrdinalIgnoreCase).Count() != entries.Length)
                throw new InvalidDataException();
            return entries;
        }

        internal void Add(string path)
        {
            path = Normalize(path);
            if (!Available(path)) throw new ArgumentException();
            var entries = Read();
            if (entries.Contains(path, StringComparer.OrdinalIgnoreCase)) return;
            if (entries.Length == Limit) throw new InvalidOperationException();
            Save(entries.Concat(new[] { path }).ToArray());
        }

        internal void Remove(string path)
        {
            Save(Read().Where(entry => !StringComparer.OrdinalIgnoreCase.Equals(entry, path)).ToArray());
        }

        private void Save(string[] entries)
        {
            var directory = Path.GetDirectoryName(file);
            Directory.CreateDirectory(directory);
            string temp = Path.Combine(directory, Guid.NewGuid().ToString("N") + ".tmp");
            try
            {
                File.WriteAllLines(temp, entries);
                if (File.Exists(file)) File.Replace(temp, file, null);
                else File.Move(temp, file);
            }
            finally { if (File.Exists(temp)) File.Delete(temp); }
        }

        internal static string Normalize(string path, bool allowMsi = false)
        {
            if (string.IsNullOrEmpty(path) || path.Length > 240 || path.Length < 7 ||
                path[1] != ':' || path[2] != '\\' || path.IndexOf(':', 2) >= 0 ||
                path.IndexOfAny(Path.GetInvalidPathChars()) >= 0 || path.Any(char.IsControl) ||
                (!string.Equals(Path.GetExtension(path), ".exe", StringComparison.OrdinalIgnoreCase) &&
                 !(allowMsi && string.Equals(Path.GetExtension(path), ".msi", StringComparison.OrdinalIgnoreCase))))
                throw new ArgumentException();
            return Path.GetFullPath(path);
        }

        internal static bool Available(string path, bool allowMsi = false)
        {
            try
            {
                path = Normalize(path, allowMsi);
                if (new DriveInfo(Path.GetPathRoot(path)).DriveType != DriveType.Fixed) return false;
                for (string part = path; part != null; part = Path.GetDirectoryName(part))
                    if ((File.GetAttributes(part) & FileAttributes.ReparsePoint) != 0) return false;
                return File.Exists(path);
            }
            catch (Exception ex) when (ex is IOException || ex is UnauthorizedAccessException || ex is ArgumentException)
            { return false; }
        }
    }
}
