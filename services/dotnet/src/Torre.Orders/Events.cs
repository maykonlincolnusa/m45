using System.Text.Json.Serialization;
using Torre.Messaging;

namespace Torre.Orders;

/// <summary>orders.events.v1 (contracts/events/orders.events.v1.schema.json). Subject = orderId.</summary>
public static class OrderEvents
{
    public const string Topic = "orders.events.v1";
    public const string Source = "/torre/orders";
    public const string StatusChanged = "torre.orders.order.status.changed.v1";
    public const string Reallocated = "torre.orders.order.reallocated.v1";
}

public sealed record BlockReason(
    string Code,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? ExcursionId = null,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] IReadOnlyList<string>? HoldIds = null);

public sealed record OrderStatusChangedData(string OrderId, string OrderNumber, string OwnerId, string? From, string To,
    BlockReason? Reason, string? DockCode, string ChangedAt, Actor ChangedBy);

public sealed record AllocationData(string LotId, string LotNumber, string PositionCode, int Quantity);

public sealed record OrderReallocatedData(string OrderId, string OrderNumber, string OwnerId,
    IReadOnlyList<AllocationData> Previous, IReadOnlyList<AllocationData> Current, string ReallocatedAt, Actor ReallocatedBy);

/// <summary>What orders reads from inventory.events.v1 (only the fields it needs).</summary>
public sealed record HoldRef(string HoldId, string LotId, string PositionCode);

public sealed record QuarantineAppliedIn(string ExcursionId, string ZoneCode, IReadOnlyList<HoldRef> Holds);

public sealed record QuarantineDecidedIn(string HoldId, string ExcursionId, string Decision);
