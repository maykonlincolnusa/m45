using System.Text;
using System.Text.Json;
using Torre.Inventory;
using Torre.Messaging;
using Xunit;

namespace Torre.Inventory.Tests;

/// <summary>Every event the inventory publishes must match contracts/events, and the contract must reject
/// what it promises to reject. These tests run inside the image build.</summary>
public class ContractTests
{
    private static readonly Lazy<ContractValidator> Validator = new(() => ContractValidator.Load(ContractsDir()));
    private const string Corr = "7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01";
    private static readonly DateTimeOffset At = new(2026, 12, 23, 13, 5, 31, 400, TimeSpan.Zero);

    internal static string ContractsDir()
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
        CloudEvent.Create(type, InventoryEvents.Source, "CF-01", Corr, data, At, Guid.NewGuid().ToString());

    [Fact]
    public void ExamplesInTheRepositoryAreValid()
    {
        foreach (var file in Directory.GetFiles(Path.Combine(ContractsDir(), "examples"), "*.json"))
        {
            using var doc = JsonDocument.Parse(File.ReadAllBytes(file));
            foreach (var item in doc.RootElement.EnumerateArray())
            {
                var problems = Validator.Value.Validate(Encoding.UTF8.GetBytes(item.GetRawText()));
                Assert.True(problems.Count == 0, $"{Path.GetFileName(file)} {item.GetProperty("type")}: {string.Join("; ", problems)}");
            }
        }
    }

    [Fact]
    public void QuarantineAppliedMatchesTheContract()
    {
        var ev = Ev(InventoryEvents.QuarantineApplied, new QuarantineAppliedData(Corr, "CF-01", "TEMPERATURE_EXCURSION",
            CloudEvent.Timestamp(At), [new HoldData(Guid.NewGuid().ToString(), Guid.NewGuid().ToString(), "CRV-2026-014",
                "RF-CRIO-10", "DEP-ALFA", "CF-01-A-01-1", 120)]));
        Assert.Empty(Check(ev));
    }

    [Fact]
    public void QuarantineDecidedMatchesTheContract()
    {
        var ev = Ev(InventoryEvents.QuarantineDecided, new QuarantineDecidedData(Guid.NewGuid().ToString(), Corr, "CF-01",
            Guid.NewGuid().ToString(), "CRV-2026-014", "DEP-ALFA", "RELEASED", "Leituras revisadas; produto estável na faixa.",
            new Actor("user", Guid.NewGuid().ToString(), "qualidade.demo"), CloudEvent.Timestamp(At)));
        Assert.Empty(Check(ev));
    }

    [Fact]
    public void ShipmentFlaggedMatchesTheContract()
    {
        var ev = Ev(InventoryEvents.ShipmentFlagged, new ShipmentFlaggedData("SHIPPED_DURING_EXCURSION", Corr, "CF-01",
            Guid.NewGuid().ToString(), Guid.NewGuid().ToString(), "CRV-2026-014", "DEP-ALFA", 4, CloudEvent.Timestamp(At),
            CloudEvent.Timestamp(At.AddSeconds(-40))));
        Assert.Empty(Check(ev));
    }

    [Fact]
    public void MovementRecordedMatchesTheContract()
    {
        foreach (var actor in new[] { Actor.Seed, Actor.Inventory, Actor.FromRequestedBy($"user:{Guid.NewGuid()}:operador.demo") })
        {
            var ev = Ev(InventoryEvents.MovementRecorded, new MovementRecordedData(Guid.NewGuid().ToString(), "SHIPMENT",
                Guid.NewGuid().ToString(), "CRV-2026-014", "RF-CRIO-10", "DEP-ALFA", "CF-01-A-01-1", "CF-01", -4,
                new MovementReference("ORDER", "PED-0001"), CloudEvent.Timestamp(At), actor));
            Assert.Empty(Check(ev));
        }
    }

    [Fact]
    public void RejectsUnknownFieldsWrongTypesAndUnknownEventTypes()
    {
        var good = Ev(InventoryEvents.QuarantineApplied, new QuarantineAppliedData(Corr, "CF-01", "TEMPERATURE_EXCURSION",
            CloudEvent.Timestamp(At), []));
        var json = JsonSerializer.SerializeToNode(good, JsonFormats.Envelope)!.AsObject();
        json["data"]!.AsObject()["extra"] = 1;
        Assert.NotEmpty(Validator.Value.Validate(Encoding.UTF8.GetBytes(json.ToJsonString())));

        var badTime = good with { Time = "2026-12-23 13:05:31" };
        Assert.NotEmpty(Check(badTime));

        var unknown = good with { Type = "torre.inventory.something.else.v1" };
        Assert.NotEmpty(Check(unknown));

        Assert.NotEmpty(Validator.Value.Validate("[1,2]"u8.ToArray()));
    }
}
