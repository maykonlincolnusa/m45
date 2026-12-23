namespace Torre.Orders;

public static class OrderStatus
{
    public const string Created = "CREATED";
    public const string Reserved = "RESERVED";
    public const string Picking = "PICKING";
    public const string Ready = "READY";
    public const string Shipped = "SHIPPED";
    public const string Blocked = "BLOCKED";
    public const string Cancelled = "CANCELLED";
}

/// <summary>
/// Order life cycle: CREATED → RESERVED → PICKING → READY → SHIPPED, plus BLOCKED and CANCELLED.
/// A quarantine blocks any order not yet shipped that uses the affected stock. A blocked order goes back to
/// where it was when every quarantine that blocked it is released, or the operator reallocates it to other
/// available stock (back to RESERVED).
/// </summary>
public static class OrderFlow
{
    private static readonly Dictionary<string, string[]> Next = new()
    {
        [OrderStatus.Created] = [OrderStatus.Reserved, OrderStatus.Blocked, OrderStatus.Cancelled],
        [OrderStatus.Reserved] = [OrderStatus.Picking, OrderStatus.Blocked, OrderStatus.Cancelled],
        [OrderStatus.Picking] = [OrderStatus.Ready, OrderStatus.Blocked, OrderStatus.Cancelled],
        [OrderStatus.Ready] = [OrderStatus.Shipped, OrderStatus.Blocked, OrderStatus.Cancelled],
        [OrderStatus.Blocked] = [OrderStatus.Reserved, OrderStatus.Picking, OrderStatus.Ready, OrderStatus.Cancelled],
        [OrderStatus.Shipped] = [],
        [OrderStatus.Cancelled] = [],
    };

    public static bool CanMove(string from, string to) => Next.TryGetValue(from, out var next) && next.Contains(to);

    /// <summary>Orders holding stock that a quarantine can block.</summary>
    public static bool HoldsStock(string status) =>
        status is OrderStatus.Reserved or OrderStatus.Picking or OrderStatus.Ready or OrderStatus.Blocked;

    /// <summary>Operator actions: target status, or null when the action does not apply to the current status.</summary>
    public static string? Target(string action, string from) => (action, from) switch
    {
        ("pick", OrderStatus.Reserved) => OrderStatus.Picking,
        ("ready", OrderStatus.Picking) => OrderStatus.Ready,
        ("ship", OrderStatus.Ready) => OrderStatus.Shipped,
        ("reallocate", OrderStatus.Blocked) => OrderStatus.Reserved,
        ("cancel", _) when CanMove(from, OrderStatus.Cancelled) => OrderStatus.Cancelled,
        _ => null,
    };

    public static readonly string[] Actions = ["pick", "ready", "ship", "reallocate", "cancel"];
}
