using Nexus.Desktop;
using System.Text.Json;

const string selectedNode = "synthetic-node";
var idle = JsonSerializer.SerializeToElement(new { active = false, adapter = false, recoveryPending = false });
var active = JsonSerializer.SerializeToElement(new
{
    active = true, adapter = true, recoveryPending = true, nodeID = selectedNode, engine = "xray"
});

static void Check(bool condition, string name)
{
    if (!condition) throw new InvalidOperationException(name);
}

var flow = new OrdinaryVpnConnection();
int connects = 0;
Task<JsonElement> SendSuccess()
{
    connects++;
    return Task.FromResult(active);
}

Check(!await flow.PreparePowerAction(() => throw new IOException("synthetic transport failure")),
    "unavailable controller blocks the power action");
Check(flow.Phase == VpnConnectionPhase.Unknown && flow.Snapshot is null, "unavailable state is unknown");
Check(!await flow.PreparePowerAction(() => Task.FromResult(idle)), "first reachable click only reconciles");
Check(await flow.PreparePowerAction(() => Task.FromResult(idle)), "later click can connect");

var pending = new TaskCompletionSource<JsonElement>(TaskCreationOptions.RunContinuationsAsynchronously);
var connect = flow.Connect(selectedNode, () => { connects++; return pending.Task; });
Check(flow.Phase == VpnConnectionPhase.Connecting && flow.Snapshot is null, "pending is not connected");
await flow.Connect(selectedNode, SendSuccess);
Check(connects == 1, "pending cannot send another connect");
pending.SetException(new TimeoutException("synthetic lost reply"));
await connect;
Check(flow.Phase == VpnConnectionPhase.Unknown && flow.Snapshot is null, "timeout invalidates confirmation");
await flow.Connect(selectedNode, SendSuccess);
Check(connects == 1, "timeout cannot send another connect without state");
Check(!await flow.PreparePowerAction(() => throw new TimeoutException("synthetic state timeout")),
    "state timeout keeps the previous command unresolved");
Check(flow.Phase == VpnConnectionPhase.Unknown && flow.Snapshot is null, "failed reconciliation stays unknown");
Check(!await flow.PreparePowerAction(() => Task.FromResult(active)), "late success cannot trigger a disconnect");
Check(flow.Phase == VpnConnectionPhase.Connected && flow.Snapshot?.CanDisconnect == true,
    "late success is shown only when confirmed by state");
Check(await flow.PreparePowerAction(() => Task.FromResult(active)), "subsequent explicit click can disconnect");

Check(await flow.Refresh(() => Task.FromResult(idle)), "disconnection can be confirmed");
Check(flow.Phase == VpnConnectionPhase.Disconnected, "clean state displays disconnection");
await flow.Connect(selectedNode, () => throw new IOException("synthetic lost reply"));
Check(!await flow.PreparePowerAction(() => Task.FromResult(idle)), "idle after loss is also reconciliation only");
Check(flow.Phase == VpnConnectionPhase.Failed, "idle after attempt displays failure");
Check(await flow.PreparePowerAction(() => Task.FromResult(idle)), "retry allowed after clean reconciliation");
await flow.Connect(selectedNode, SendSuccess);
Check(connects == 2 && flow.Phase == VpnConnectionPhase.Connected, "retry succeeds with confirmation");
var rejected = new OrdinaryVpnConnection();
Check(await rejected.PreparePowerAction(() => Task.FromResult(idle)), "idle permits the first attempt");
await rejected.Connect(selectedNode, () => Task.FromResult(idle));
Check(rejected.Phase == VpnConnectionPhase.Failed, "inactive controller response never lights the power indicator");

Check(!await flow.Refresh(() => Task.FromResult(JsonSerializer.SerializeToElement(new { active = false }))),
    "incomplete status cannot authorize a retry");
Check(flow.Phase == VpnConnectionPhase.Unknown && flow.Snapshot is null, "incomplete status loses stale green");
var other = JsonSerializer.SerializeToElement(new { active = false, adapter = true, recoveryPending = true, occupied = true });
Check(!await flow.PreparePowerAction(() => Task.FromResult(other)), "occupied result does not trigger a mutation");
await flow.Connect(selectedNode, SendSuccess);
Check(connects == 2 && flow.Snapshot?.CanDisconnect == false, "another owner's session cannot be replaced");
Console.WriteLine("PASS: ordinary VPN pending, lost reply, read-only reconciliation, retry, and confirmed state");


const string importName = "local-preview";
const string inputMarker = "https://synthetic.invalid/private";
int submits = 0;
var imported = await LocalProfileImport.Run(importName, () => Task.FromResult<string?>(inputMarker), config =>
{
    Check(config == inputMarker, "synthetic local file supplied to import");
    submits++;
    return Task.FromResult(JsonSerializer.SerializeToElement(new { name = importName }));
});
Check(imported.ImportedName == importName && submits == 1, "only acknowledged import can select an entry");
var duplicate = await LocalProfileImport.Run(importName, () => Task.FromResult<string?>(inputMarker),
    _ => throw new ControllerRequestException(inputMarker, "profile_exists"));
Check(duplicate.ImportedName is null && duplicate.Message.Contains("переименуйте"), "duplicate keeps selection and advises renaming");
var invalid = await LocalProfileImport.Run(importName, () => Task.FromResult<string?>(inputMarker),
    _ => throw new ControllerRequestException(inputMarker, "profile_invalid"));
Check(invalid.ImportedName is null && invalid.Message.Contains("формат WireGuard"), "invalid input keeps selection and advises validation");
var uncertain = await LocalProfileImport.Run(importName, () => Task.FromResult<string?>(inputMarker),
    _ => Task.FromResult(JsonSerializer.SerializeToElement(new { name = "different-profile" })));
Check(uncertain.ImportedName is null && uncertain.Message == LocalProfileImport.ControllerUnavailable, "unconfirmed reply cannot change the list");
var unreadable = await LocalProfileImport.Run(importName, () => throw new IOException(inputMarker),
    _ => throw new InvalidOperationException("unreadable file must not submit"));
Check(unreadable.ImportedName is null && unreadable.Message.Contains("прочитать"), "unreadable profile keeps selection");
Check(new[] { imported, duplicate, invalid, uncertain, unreadable }.All(x => !x.Message.Contains(inputMarker)),
    "displayed messages omit the input and raw error payload");
Console.WriteLine("PASS: local WireGuard import acknowledgement, duplicate, rejection and safe error text");
