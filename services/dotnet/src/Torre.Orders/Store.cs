using System.Text.Json;
using Dapper;
using Npgsql;
using Torre.Messaging;

namespace Torre.Orders;

public sealed record OrderRow(Guid Id, string Number, string OwnerId, string? DockCode, string Status,
    string? StatusBeforeBlock, string? BlockCode, Guid? ReservationId, int Version);

public sealed record AllocationRow(Guid LotId, string LotNumber, string PositionCode, int Quantity, DateOnly ExpiresOn);

public sealed record LineRow(string ProductSku, int Quantity);

/// <summary>Order persistence. Every status change writes the history row and the event in the same transaction.</summary>
public static class Store
{
    private const string OrderSelect = """
        SELECT id AS Id, number AS Number, owner_id AS OwnerId, dock_code AS DockCode, status AS Status,
               status_before_block AS StatusBeforeBlock, block_code AS BlockCode, reservation_id AS ReservationId,
               version AS Version
          FROM orders
        """;

    public static Task<OrderRow?> LockAsync(NpgsqlConnection conn, NpgsqlTransaction tx, Guid id, CancellationToken ct) =>
        conn.QuerySingleOrDefaultAsync<OrderRow>(new CommandDefinition(OrderSelect + " WHERE id = @id FOR UPDATE",
            new { id }, tx, cancellationToken: ct));

    /// <summary>Locks several orders always in id order (no deadlock between two consumers or with the API).</summary>
    public static async Task<List<OrderRow>> LockManyAsync(NpgsqlConnection conn, NpgsqlTransaction tx, IEnumerable<Guid> ids, CancellationToken ct) =>
        (await conn.QueryAsync<OrderRow>(new CommandDefinition(OrderSelect + " WHERE id = ANY(@ids) ORDER BY id FOR UPDATE",
            new { ids = ids.Distinct().ToArray() }, tx, cancellationToken: ct))).ToList();

    public static async Task<List<LineRow>> LinesAsync(NpgsqlConnection conn, NpgsqlTransaction? tx, Guid id, CancellationToken ct) =>
        (await conn.QueryAsync<LineRow>(new CommandDefinition("""
            SELECT product_sku AS ProductSku, quantity AS Quantity FROM order_lines WHERE order_id = @id ORDER BY product_sku
            """, new { id }, tx, cancellationToken: ct))).ToList();

    public static async Task<List<AllocationRow>> AllocationsAsync(NpgsqlConnection conn, NpgsqlTransaction? tx, Guid id, CancellationToken ct) =>
        (await conn.QueryAsync<AllocationRow>(new CommandDefinition("""
            SELECT lot_id AS LotId, lot_number AS LotNumber, position_code AS PositionCode, quantity AS Quantity, expires_on AS ExpiresOn
              FROM order_allocations WHERE order_id = @id ORDER BY lot_number, position_code
            """, new { id }, tx, cancellationToken: ct))).ToList();

    public static async Task ReplaceAllocationsAsync(NpgsqlConnection conn, NpgsqlTransaction tx, Guid id,
        IEnumerable<AllocationRow> allocations, CancellationToken ct)
    {
        await conn.ExecuteAsync(new CommandDefinition("DELETE FROM order_allocations WHERE order_id = @id", new { id }, tx, cancellationToken: ct));
        foreach (var a in allocations)
            await conn.ExecuteAsync(new CommandDefinition("""
                INSERT INTO order_allocations (order_id, lot_id, lot_number, position_code, quantity, expires_on)
                VALUES (@id, @LotId, @LotNumber, @PositionCode, @Quantity, @ExpiresOn)
                """, new { id, a.LotId, a.LotNumber, a.PositionCode, a.Quantity, a.ExpiresOn }, tx, cancellationToken: ct));
    }

    /// <summary>
    /// Moves the order to <paramref name="to"/>, recording history and the OrderStatusChanged event.
    /// The transition must be allowed by <see cref="OrderFlow"/>.
    /// </summary>
    public static async Task<OrderRow> ChangeStatusAsync(NpgsqlConnection conn, NpgsqlTransaction tx, OrderRow order, string to,
        BlockReason? reason, Actor actor, string correlationId, string? causationId, CancellationToken ct,
        Guid? reservationId = null, bool clearReservation = false)
    {
        if (!OrderFlow.CanMove(order.Status, to))
            throw new InvalidOperationException($"transição inválida: {order.Status} -> {to}");
        var now = DateTimeOffset.UtcNow;
        var blocked = to == OrderStatus.Blocked;
        var beforeBlock = blocked
            ? (order.Status is OrderStatus.Reserved or OrderStatus.Picking or OrderStatus.Ready ? order.Status : null)
            : null;
        var newReservation = clearReservation ? null : reservationId ?? order.ReservationId;
        await conn.ExecuteAsync(new CommandDefinition("""
            UPDATE orders SET status = @to, status_before_block = @beforeBlock, block_code = @blockCode,
                              reservation_id = @newReservation, version = version + 1, updated_at = @now,
                              shipped_at = CASE WHEN @to = 'SHIPPED' THEN @now ELSE shipped_at END
             WHERE id = @Id
            """, new { to, beforeBlock, blockCode = blocked ? reason?.Code : null, newReservation, now, order.Id }, tx, cancellationToken: ct));
        await conn.ExecuteAsync(new CommandDefinition("""
            INSERT INTO order_events (order_id, from_status, to_status, reason, actor_kind, actor_id, actor_name, at)
            VALUES (@Id, @from, @to, @reason::jsonb, @Kind, @ActorId, @Name, @now)
            """, new
        {
            order.Id, from = order.Status, to,
            reason = reason is null ? null : JsonSerializer.Serialize(reason, JsonFormats.Data),
            actor.Kind, ActorId = actor.Id, actor.Name, now,
        }, tx, cancellationToken: ct));
        await Outbox.EnqueueAsync(conn, tx, OrderEvents.Topic, CloudEvent.Create(
            OrderEvents.StatusChanged, OrderEvents.Source, order.Id.ToString(), correlationId,
            new OrderStatusChangedData(order.Id.ToString(), order.Number, order.OwnerId, order.Status, to, reason,
                order.DockCode, CloudEvent.Timestamp(now), actor), now, causationId), ct);
        return order with
        {
            Status = to, StatusBeforeBlock = beforeBlock, BlockCode = blocked ? reason?.Code : null,
            ReservationId = newReservation, Version = order.Version + 1,
        };
    }

    /// <summary>The first event of an order (from = null), written when the order is created.</summary>
    public static async Task CreatedEventAsync(NpgsqlConnection conn, NpgsqlTransaction tx, OrderRow order, Actor actor, CancellationToken ct)
    {
        var now = DateTimeOffset.UtcNow;
        await conn.ExecuteAsync(new CommandDefinition("""
            INSERT INTO order_events (order_id, from_status, to_status, actor_kind, actor_id, actor_name, at)
            VALUES (@Id, NULL, 'CREATED', @Kind, @ActorId, @Name, @now)
            """, new { order.Id, actor.Kind, ActorId = actor.Id, actor.Name, now }, tx, cancellationToken: ct));
        await Outbox.EnqueueAsync(conn, tx, OrderEvents.Topic, CloudEvent.Create(
            OrderEvents.StatusChanged, OrderEvents.Source, order.Id.ToString(), Guid.NewGuid().ToString(),
            new OrderStatusChangedData(order.Id.ToString(), order.Number, order.OwnerId, null, OrderStatus.Created, null,
                order.DockCode, CloudEvent.Timestamp(now), actor), now), ct);
    }
}
