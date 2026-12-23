using Torre.Messaging;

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
