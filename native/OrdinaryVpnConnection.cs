using System.Text.Json;

namespace Nexus.Desktop;

internal enum VpnConnectionPhase
{
    Unchecked, Connecting, Connected, Disconnected, Failed, Unknown, NeedsRecovery, Occupied
}

internal sealed record VpnControllerSnapshot(bool Active, string NodeId, string Engine,
    bool Adapter, bool RecoveryPending, bool Occupied, bool Reconnecting)
{
    internal bool IsIdle => !Active && !Adapter && !RecoveryPending && !Occupied && !Reconnecting && NodeId.Length == 0;
    internal bool CanDisconnect => !Occupied && (Active || NodeId.Length > 0 || RecoveryPending);

    internal static VpnControllerSnapshot Read(JsonElement state) => new(
        state.GetProperty("active").GetBoolean(), String(state, "nodeID"), String(state, "engine"),
        state.GetProperty("adapter").GetBoolean(), state.GetProperty("recoveryPending").GetBoolean(),
        Flag(state, "occupied"), Flag(state, "reconnecting"));

    private static bool Flag(JsonElement state, string key) =>
        state.TryGetProperty(key, out var value) && value.GetBoolean();

    private static string String(JsonElement state, string key) =>
        state.TryGetProperty(key, out var value) ? value.GetString() ?? "" : "";
}

internal sealed class OrdinaryVpnConnection
{
    private bool awaitingReconciliation;
    private bool unconfirmedConnect;

    internal VpnConnectionPhase Phase { get; private set; }
    internal VpnControllerSnapshot? Snapshot { get; private set; }
    internal event Action? Changed;

    internal async Task<bool> PreparePowerAction(Func<Task<JsonElement>> readState)
    {
        bool checkOnly = awaitingReconciliation;
        return await Refresh(readState) && !checkOnly;
    }

    internal async Task<bool> Refresh(Func<Task<JsonElement>> readState)
    {
        try { Apply(await readState()); }
        catch (Exception) { LoseContact(); return false; }
        return true;
    }

    internal async Task Connect(string nodeId, Func<Task<JsonElement>> send)
    {
        if (awaitingReconciliation || Snapshot?.IsIdle != true) return;
        unconfirmedConnect = true;
        Set(VpnConnectionPhase.Connecting, null);
        try
        {
            var state = VpnControllerSnapshot.Read(await send());
            if (state.Active && state.NodeId != nodeId) { LoseContact(); return; }
            Apply(state);
        }
        catch (Exception) { LoseContact(); }
    }

    internal void Apply(JsonElement state) => Apply(VpnControllerSnapshot.Read(state));

    internal void LoseContact()
    {
        awaitingReconciliation = true;
        Set(VpnConnectionPhase.Unknown, null);
    }

    private void Apply(VpnControllerSnapshot state)
    {
        bool failed = unconfirmedConnect && state.IsIdle
            || Phase == VpnConnectionPhase.Failed && state.IsIdle;
        awaitingReconciliation = false;
        unconfirmedConnect = false;
        Set(state.Occupied ? VpnConnectionPhase.Occupied
            : state.Active ? VpnConnectionPhase.Connected
            : !state.IsIdle ? VpnConnectionPhase.NeedsRecovery
            : failed ? VpnConnectionPhase.Failed : VpnConnectionPhase.Disconnected, state);
    }

    private void Set(VpnConnectionPhase phase, VpnControllerSnapshot? state)
    {
        Phase = phase;
        Snapshot = state;
        Changed?.Invoke();
    }
}
