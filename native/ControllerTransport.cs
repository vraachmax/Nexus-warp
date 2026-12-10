using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Net.Http;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Win32.SafeHandles;

namespace Nexus.Desktop;

// The standard-user GUI owns a private, per-session pipe. Only the exact
// process launched through the UAC prompt may use it. No credentials in argv.
internal sealed class ControllerTransport : IDisposable
{
    private const string ServiceName = "NexusNativeController";
    private const string ServicePipe = "NexusNativeController.v1";
    private const string BrokerPrefix = "NexusNativeBroker.";
    private const int MaxRequest = 32768, MaxResponse = 1048576;
    // Match the bounded catalog body in controllerReadResponse and allow the IPC envelope.
    private static int ResponseLimit(string? path) =>
        path == "api/vpn-catalog" ? (8 << 20) + (256 << 10) + 1024 : MaxResponse;

    private NamedPipeServerStream? session;
    private Process? broker;
    private readonly SemaphoreSlim serial = new(1, 1);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool GetNamedPipeServerProcessId(SafePipeHandle pipe, out uint pid);
    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool GetNamedPipeClientProcessId(SafePipeHandle pipe, out uint pid);
    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr OpenSCManager(string? machine, string? database, uint access);
    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr OpenService(IntPtr manager, string name, uint access);
    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool QueryServiceStatusEx(IntPtr service, int level, out ServiceStatus status, int size, out int needed);
    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool CloseServiceHandle(IntPtr handle);

    [StructLayout(LayoutKind.Sequential)]
    private struct ServiceStatus
    {
        public uint ServiceType, CurrentState, ControlsAccepted, Win32ExitCode,
            ServiceSpecificExitCode, CheckPoint, WaitHint, ProcessId, ServiceFlags;
    }

    public static bool ServiceRunning(out uint pid)
    {
        pid = 0;
        var manager = OpenSCManager(null, null, 1); // SC_MANAGER_CONNECT
        if (manager == IntPtr.Zero) return false;
        try
        {
            var service = OpenService(manager, ServiceName, 4); // SERVICE_QUERY_STATUS
            if (service == IntPtr.Zero) return false;
            try
            {
                if (!QueryServiceStatusEx(service, 0, out var state, Marshal.SizeOf<ServiceStatus>(), out _)) return false;
                pid = state.ProcessId;
                return state.CurrentState == 4 && pid != 0;
            }
            finally { CloseServiceHandle(service); }
        }
        finally { CloseServiceHandle(manager); }
    }

    public bool IsAuthorized => session?.IsConnected == true && broker is { HasExited: false };

    public async Task Authorize()
    {
        if (IsAuthorized) return;
        DisposeSession();
        string name = BrokerPrefix + Guid.NewGuid().ToString("N");
        session = new NamedPipeServerStream(name, PipeDirection.InOut, 1, PipeTransmissionMode.Byte, PipeOptions.Asynchronous);
        try
        {
            string executable = Environment.ProcessPath ?? throw new InvalidOperationException("Не найден EXE NEXUS.");
            var launch = new ProcessStartInfo(executable) { UseShellExecute = true, Verb = "runas", WindowStyle = ProcessWindowStyle.Hidden };
            launch.ArgumentList.Add("--controller-broker");
            launch.ArgumentList.Add(name);
            launch.ArgumentList.Add(Environment.ProcessId.ToString());
            broker = Process.Start(launch) ?? throw new InvalidOperationException("Не удалось открыть сеанс управления.");
            using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(20));
            await session.WaitForConnectionAsync(timeout.Token);
            if (!GetNamedPipeClientProcessId(session.SafePipeHandle, out uint pid) || pid != (uint)broker.Id)
                throw new InvalidOperationException("Неизвестный клиент IPC. Доступ заблокирован.");
        }
        catch { DisposeSession(); throw; }
    }

    private static async Task<byte[]> ReadFrame(Stream stream, int limit, CancellationToken ct)
    {
        using var buffer = new MemoryStream();
        var data = new byte[4096];
        for (;;)
        {
            int n = await stream.ReadAsync(data.AsMemory(), ct);
            if (n == 0) throw new EndOfStreamException("Канал управления закрыт.");
            int end = Array.IndexOf(data, (byte)10, 0, n);
            int count = end >= 0 ? end : n;
            if (buffer.Length + count > limit) throw new InvalidDataException("Слишком большой ответ IPC.");
            buffer.Write(data, 0, count);
            if (end >= 0)
            {
                if (end != n - 1) throw new InvalidDataException("Неверный кадр IPC.");
                return buffer.ToArray();
            }
        }
    }
    private static async Task WriteFrame(Stream stream, byte[] bytes, CancellationToken ct)
    {
        var data = new byte[bytes.Length + 1];
        bytes.CopyTo(data, 0);
        data[^1] = 10;
        await stream.WriteAsync(data.AsMemory(), ct);
        await stream.FlushAsync(ct);
        Array.Clear(data);
    }

    private static async Task<byte[]> SendService(byte[] payload, int responseLimit, CancellationToken ct)
    {
        using var pipe = new NamedPipeClientStream(".", ServicePipe, PipeDirection.InOut, PipeOptions.Asynchronous, TokenImpersonationLevel.Identification);
        await pipe.ConnectAsync(5000, ct);
        if (!GetNamedPipeServerProcessId(pipe.SafePipeHandle, out uint pid) || !ServiceRunning(out uint expected) || pid != expected)
            throw new InvalidOperationException("Канал не принадлежит зарегистрированной службе NEXUS.");
        using var process = Process.GetProcessById(checked((int)pid));
        string expectedPath = Path.Combine(AppContext.BaseDirectory, "NEXUS-Connect.exe");
        if (!string.Equals(process.MainModule?.FileName, expectedPath, StringComparison.OrdinalIgnoreCase))
            throw new InvalidOperationException("Неверный исполняемый файл службы NEXUS.");
        await WriteFrame(pipe, payload, ct);
        return await ReadFrame(pipe, responseLimit, ct);
    }

    public static async Task RunBroker(string name, int parent)
    {
        using var identity = WindowsIdentity.GetCurrent();
        if (!new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator)) throw new UnauthorizedAccessException();
        if (!name.StartsWith(BrokerPrefix, StringComparison.Ordinal) || !Guid.TryParseExact(name.Substring(BrokerPrefix.Length), "N", out _))
            throw new InvalidDataException("Неверный сеанс.");
        using var gui = Process.GetProcessById(parent);
        if (!string.Equals(gui.MainModule?.FileName, Environment.ProcessPath, StringComparison.OrdinalIgnoreCase) || gui.SessionId != Process.GetCurrentProcess().SessionId)
            throw new UnauthorizedAccessException("Неизвестный процесс интерфейса.");
        using var pipe = new NamedPipeClientStream(".", name, PipeDirection.InOut, PipeOptions.Asynchronous, TokenImpersonationLevel.Identification);
        using var startup = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        await pipe.ConnectAsync(10000, startup.Token);
        if (!GetNamedPipeServerProcessId(pipe.SafePipeHandle, out uint pid) || pid != (uint)parent)
            throw new UnauthorizedAccessException("Неверный владелец канала.");
        using var lifetime = new CancellationTokenSource();
        gui.EnableRaisingEvents = true;
        gui.Exited += (_, _) => lifetime.Cancel();
        if (gui.HasExited) lifetime.Cancel();
        while (!lifetime.IsCancellationRequested)
        {
            byte[] request;
            try { request = await ReadFrame(pipe, MaxRequest, lifetime.Token); }
            catch (EndOfStreamException) { return; }
            byte[] response;
            try
            {
                using var operation = CancellationTokenSource.CreateLinkedTokenSource(lifetime.Token);
                operation.CancelAfter(TimeSpan.FromMinutes(46));
                using var requestBody = JsonDocument.Parse(request);
                string? path = requestBody.RootElement.GetProperty("path").GetString();
                response = await SendService(request, ResponseLimit(path), operation.Token);
            }
            catch (Exception) when (!lifetime.IsCancellationRequested)
            {
                response = JsonSerializer.SerializeToUtf8Bytes(new { status = 503, body = new { error = "Служба NEXUS недоступна или операция не завершилась. Проверьте состояние службы." } });
            }
            finally { Array.Clear(request); }
            await WriteFrame(pipe, response, lifetime.Token);
        }
    }

    public async Task<JsonElement> Request(string path, HttpMethod method, object? body = null, TimeSpan? wait = null)
    {
        if (!IsAuthorized) throw new InvalidOperationException("Разрешите управление системной службой.");
        using var timeout = new CancellationTokenSource(wait ?? TimeSpan.FromMinutes(47));
        await serial.WaitAsync(timeout.Token);
        try
        {
            var payload = JsonSerializer.SerializeToUtf8Bytes(new { path, method = method.Method, body });
            if (payload.Length > MaxRequest - 1) throw new InvalidOperationException("Запрос слишком велик.");
            byte[] response;
            try
            {
                await WriteFrame(session!, payload, timeout.Token);
                response = await ReadFrame(session!, ResponseLimit(path), timeout.Token);
            }
            catch { DisposeSession(); throw; }
            finally { Array.Clear(payload); }
            using var doc = JsonDocument.Parse(response);
            var result = doc.RootElement.GetProperty("body");
            if (doc.RootElement.GetProperty("status").GetInt32() >= 400)
                throw new ControllerRequestException(
                    result.TryGetProperty("error", out var msg) ? msg.GetString() : "Ошибка контроллера.",
                    result.TryGetProperty("code", out var code) && code.ValueKind == JsonValueKind.String ? code.GetString() : null,
                    result.TryGetProperty("diagnostic", out var diagnostic) ? diagnostic.Clone() : default);
            return result.Clone();
        }
        finally { serial.Release(); }
    }
    private void DisposeSession()
    {
        session?.Dispose(); session = null;
        broker?.Dispose(); broker = null;
    }
    public void Dispose() => DisposeSession();
}
