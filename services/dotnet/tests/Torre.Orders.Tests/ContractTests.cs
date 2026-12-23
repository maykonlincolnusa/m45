using System.Text;
using System.Text.Json;
using Torre.Messaging;
using Torre.Orders;
using Xunit;

namespace Torre.Orders.Tests;

/// <summary>Every event orders publishes must match contracts/events; what it reads from inventory must parse.</summary>
public class ContractTests
{
    private static readonly Lazy<ContractValidator> Validator = new(() => ContractValidator.Load(ContractsDir()));
    private const string Corr = "7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01";
    private const string OrderId = "2acbe5b5-dda6-5e61-8b6b-8215e36cb9cc";
    private static readonly DateTimeOffset At = new(2026, 12, 23, 13, 5, 31, 400, TimeSpan.Zero);
    private static readonly Actor User = new("user", "8c1f0e7a", "operador.demo");

    private static string ContractsDir()
    {
        var fromEnv = Environment.GetEnvironmentVariable("CONTRACTS_DIR");
        if (!string.IsNullOrEmpty(fromEnv)) return fromEnv;
        for (var dir = new DirectoryInfo(AppContext.BaseDirectory); dir is not null; dir = dir.Parent)
        {
            var candidate = Path.Combine(dir.FullName, "contracts", "events");
            if (File.Exists(Path.Combine(candidate, "catalog.v1.json"))) return candidate;
        }
        throw new DirectoryNotFoundException("contracts/events não encontrado");
    }

    private static IReadOnlyList<string> Check(CloudEvent ev) => Validator.Value.Validate(Encoding.UTF8.GetBytes(ev.ToJson()));

    private static CloudEvent Ev(string type, object data) =>
        CloudEvent.Create(type, OrderEvents.Source, OrderId, Corr, data, At, Guid.NewGuid().ToString());

    private static OrderStatusChangedData Changed(string? from, string to, BlockReason? reason) =>
        new(OrderId, "PED-000101", "DEP-ALFA", from, to, reason, "DOCA-03", CloudEvent.Timestamp(At), User);

    [Fact]
    public void CreatedHasNoPreviousStatus() =>
        Assert.Empty(Check(Ev(OrderEvents.StatusChanged, Changed(null, OrderStatus.Created, null))));

    [Fact]
    public void BlockedByQuarantineCarriesTheReason() =>
        Assert.Empty(Check(Ev(OrderEvents.StatusChanged, Changed(OrderStatus.Ready, OrderStatus.Blocked,
            new BlockReason("QUARANTINE", Corr, [Guid.NewGuid().ToString()])))));

    [Fact]
    public void BlockedWithoutReasonIsRejected() =>
        Assert.NotEmpty(Check(Ev(OrderEvents.StatusChanged, Changed(OrderStatus.Ready, OrderStatus.Blocked, null))));

    [Fact]
    public void BlockedForLackOfStockOmitsTheOptionalFields()
    {
        var ev = Ev(OrderEvents.StatusChanged, Changed(OrderStatus.Created, OrderStatus.Blocked, new BlockReason("INSUFFICIENT_STOCK")));
        Assert.Empty(Check(ev));
        Assert.DoesNotContain("holdIds", ev.ToJson());
    }

    [Fact]
    public void CancelledAndShippedMatch()
    {
        Assert.Empty(Check(Ev(OrderEvents.StatusChanged, Changed(OrderStatus.Blocked, OrderStatus.Cancelled, new BlockReason("CANCELLED_BY_USER")))));
        Assert.Empty(Check(Ev(OrderEvents.StatusChanged, Changed(OrderStatus.Ready, OrderStatus.Shipped, null) with { ChangedBy = Actor.Orders })));
    }

    [Fact]
    public void ReallocatedMatchesTheContract()
    {
        var a = new AllocationData(Guid.NewGuid().ToString(), "CRV-2026-014", "CF-01-A-01-1", 13);
        var b = new AllocationData(Guid.NewGuid().ToString(), "CRV-2026-002", "CF-02-A-01-1", 13);
        Assert.Empty(Check(Ev(OrderEvents.Reallocated, new OrderReallocatedData(OrderId, "PED-000101", "DEP-ALFA", [a], [b],
            CloudEvent.Timestamp(At), User))));
        Assert.NotEmpty(Check(Ev(OrderEvents.Reallocated, new OrderReallocatedData(OrderId, "PED-000101", "DEP-ALFA", [], [b],
            CloudEvent.Timestamp(At), User))));
    }

    [Fact]
    public void ReadsTheInventoryExamples()
    {
        using var doc = JsonDocument.Parse(File.ReadAllBytes(Path.Combine(ContractsDir(), "examples", "inventory.events.v1.json")));
        var seen = 0;
        foreach (var item in doc.RootElement.EnumerateArray())
        {
            var ev = item.Deserialize<CloudEvent>(JsonFormats.Envelope)!;
            if (ev.Type == Blocking.QuarantineApplied)
            {
                var data = ev.Data.Deserialize<QuarantineAppliedIn>(JsonFormats.Data)!;
                Assert.True(Guid.TryParse(data.ExcursionId, out _));
                Assert.NotEmpty(data.Holds);
                Assert.All(data.Holds, h => Assert.True(Guid.TryParse(h.LotId, out _) && h.PositionCode.Length > 0));
                seen++;
            }
            else if (ev.Type == Blocking.QuarantineDecided)
            {
                var data = ev.Data.Deserialize<QuarantineDecidedIn>(JsonFormats.Data)!;
                Assert.Contains(data.Decision, new[] { "RELEASED", "REJECTED" });
                seen++;
            }
        }
        Assert.Equal(2, seen);
    }

    [Fact]
    public void OrderExamplesAreValid()
    {
        using var doc = JsonDocument.Parse(File.ReadAllBytes(Path.Combine(ContractsDir(), "examples", "orders.events.v1.json")));
        foreach (var item in doc.RootElement.EnumerateArray())
            Assert.Empty(Validator.Value.Validate(Encoding.UTF8.GetBytes(item.GetRawText())));
    }
}
