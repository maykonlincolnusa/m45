namespace Torre.Inventory;

/// <summary>inventory.events.v1 (contracts/events/inventory.events.v1.schema.json). Subject = zoneCode.</summary>
public static class InventoryEvents
{
    public const string Topic = "inventory.events.v1";
    public const string Source = "/torre/inventory";
    public const string QuarantineApplied = "torre.inventory.quarantine.applied.v1";
    public const string QuarantineDecided = "torre.inventory.quarantine.decided.v1";
    public const string ShipmentFlagged = "torre.inventory.shipment.flagged.v1";
    public const string MovementRecorded = "torre.inventory.movement.recorded.v1";
}

public sealed record Actor(string Kind, string Id, string Name)
{
    public static readonly Actor Seed = new("system", "seed", "Carga inicial do galpão fictício");
    public static readonly Actor Inventory = new("system", "inventory", "Serviço de estoque");

    /// <summary>requested_by from gRPC: "user:&lt;id&gt;:&lt;name&gt;" for a person, otherwise a service name.</summary>
    public static Actor FromRequestedBy(string? requestedBy)
    {
        if (string.IsNullOrWhiteSpace(requestedBy)) return new("system", "unknown", "Origem não informada");
        var parts = requestedBy.Split(':', 3);
        if (parts.Length == 3 && parts[0] == "user" && parts[1].Length > 0 && parts[2].Length > 0)
            return new("user", Trim(parts[1], 64), Trim(parts[2], 128));
        return new("system", Trim(requestedBy, 64), Trim(requestedBy, 128));
    }

    private static string Trim(string s, int max) => s.Length <= max ? s : s[..max];
}

public sealed record HoldData(string HoldId, string LotId, string LotNumber, string ProductSku, string OwnerId,
    string PositionCode, int Quantity);

public sealed record QuarantineAppliedData(string ExcursionId, string ZoneCode, string Reason, string AppliedAt,
    IReadOnlyList<HoldData> Holds);

public sealed record QuarantineDecidedData(string HoldId, string ExcursionId, string ZoneCode, string LotId,
    string LotNumber, string OwnerId, string Decision, string Justification, Actor DecidedBy, string DecidedAt);

public sealed record ShipmentFlaggedData(string Flag, string ExcursionId, string ZoneCode, string OrderId, string LotId,
    string LotNumber, string OwnerId, int Quantity, string ShippedAt, string FirstOutOfRangeAt);

public sealed record MovementReference(string Kind, string Id);

public sealed record MovementRecordedData(string MovementId, string Type, string LotId, string LotNumber,
    string ProductSku, string OwnerId, string PositionCode, string ZoneCode, int QuantityDelta,
    MovementReference Reference, string RecordedAt, Actor RecordedBy);

/// <summary>What the inventory reads from telemetry.events.v1.</summary>
public sealed record ExcursionOpenedData(string ExcursionId, string ZoneCode, string FirstOutOfRangeAt, string OpenedAt, double PeakC);

public sealed record ExcursionClosedData(string ExcursionId, string ZoneCode, string BackInRangeSince, string ClosedAt, double PeakC);
