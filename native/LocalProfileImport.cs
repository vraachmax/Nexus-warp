using System.Text.Json;

namespace Nexus.Desktop;

internal sealed class ControllerRequestException(string? message, string? code, JsonElement diagnostic = default) : InvalidOperationException(message)
{
    internal string? Code { get; } = code;
    internal JsonElement Diagnostic { get; } = diagnostic;
}

internal sealed record LocalProfileImportResult(string? ImportedName, string Message);

internal static class LocalProfileImport
{
    internal const int MaxBytes = 16000;
    internal const string ControllerUnavailable = "Импорт не подтверждён. Проверьте службу и обновите список профилей.";

    internal static async Task<LocalProfileImportResult> Run(string name,
        Func<Task<string?>> readFile, Func<string, Task<JsonElement>> submit)
    {
        string? config;
        try { config = await readFile(); }
        catch (Exception) { return new(null, "Не удалось прочитать файл. Проверьте доступ и выберите файл снова."); }
        if (config is null) return new(null, "Файл слишком большой. Выберите профиль до 16 КБ.");

        try
        {
            var response = await submit(config);
            if (response.TryGetProperty("name", out var savedName) &&
                savedName.ValueKind == JsonValueKind.String && savedName.GetString() == name)
                return new(name, "Профиль импортирован и выбран. Подключение можно запустить вручную.");
        }
        catch (ControllerRequestException ex)
        {
            return new(null, ex.Code switch
            {
                "profile_exists" => "Профиль с таким именем уже есть. Выберите его или переименуйте файл.",
                "profile_invalid" => "Проверьте формат WireGuard и имя файла (1–15 латинских букв, цифр, _ или -).",
                "profile_store_failed" => "Профиль не сохранён. Проверьте доступность хранилища и повторите импорт.",
                _ => ControllerUnavailable
            });
        }
        catch (Exception) { return new(null, ControllerUnavailable); }

        return new(null, ControllerUnavailable);
    }
}
