using System.Text.Json;
using Dapper;
using Npgsql;
using Torre.Messaging;

namespace Torre.Orders;

/// <summary>
/// Reacts to inventory.events.v1. A quarantine blocks every order not yet shipped that uses the affected stock
/// (lot and position). When every quarantine that blocked an order is released, the order goes back to where
/// it was. A rejected lot keeps the order blocked until the operator reallocates or cancels it.
/// Runs inside the consumer transaction: the effect and the idempotency mark commit together.
/// </summary>
public static class Blocking
{
    public const string QuarantineApplied = "torre.inventory.quarantine.applied.v1";
    public const string QuarantineDecided = "torre.inventory.quarantine.decided.v1";

    public static async Task OnQuarantineApplied(ConsumedEvent ev, NpgsqlConnection conn, NpgsqlTransaction tx, CancellationToken ct)
    {
        var data = ev.Envelope.Data.Deserialize<QuarantineAppliedIn>(JsonFormats.Data)
                   ?? throw new InvalidOperationException("QuarantineApplied sem data");
        if (data.Holds.Count == 0) return;
        var lots = data.Holds.Select(h => Guid.Parse(h.LotId)).ToArray();
        var positions = data.Holds.Select(h => h.PositionCode).ToArray();
        var affected = await conn.QueryAsync<Guid>(new CommandDefinition("""
            SELECT DISTINCT a.order_id
              FROM order_allocations a
              JOIN unnest(@lots::uuid[], @positions::text[]) AS s(lot_id, position_code)
                ON s.lot_id = a.lot_id AND s.position_code = a.position_code
            """, new { lots, positions }, tx, cancellationToken: ct));

        foreach (var order in await Store.LockManyAsync(conn, tx, affected, ct))
        {
            if (!OrderFlow.HoldsStock(order.Status)) continue; // shipped or cancelled before the quarantine
            var allocations = await Store.AllocationsAsync(conn, tx, order.Id, ct);
            var hits = data.Holds.Where(h => allocations.Any(a => a.LotId == Guid.Parse(h.LotId) && a.PositionCode == h.PositionCode)).ToList();
            foreach (var h in hits)
                await conn.ExecuteAsync(new CommandDefinition("""
                    INSERT INTO order_blocks (order_id, hold_id, excursion_id, lot_id, position_code, status)
                    VALUES (@OrderId, @HoldId::uuid, @ExcursionId::uuid, @LotId::uuid, @PositionCode, 'OPEN')
                    ON CONFLICT (order_id, hold_id) DO UPDATE
                       SET excursion_id = EXCLUDED.excursion_id, lot_id = EXCLUDED.lot_id, position_code = EXCLUDED.position_code
                    """, new { OrderId = order.Id, h.HoldId, data.ExcursionId, h.LotId, h.PositionCode }, tx, cancellationToken: ct));
            if (order.Status == OrderStatus.Blocked) continue; // already blocked (another quarantine or a refused shipment)
            await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Blocked,
                new BlockReason("QUARANTINE", data.ExcursionId, hits.Select(h => h.HoldId).ToList()),
                Actor.Orders, ev.Envelope.CorrelationId, ev.Envelope.Id, ct);
        }
    }

    public static async Task OnQuarantineDecided(ConsumedEvent ev, NpgsqlConnection conn, NpgsqlTransaction tx, CancellationToken ct)
    {
        var data = ev.Envelope.Data.Deserialize<QuarantineDecidedIn>(JsonFormats.Data)
                   ?? throw new InvalidOperationException("QuarantineDecided sem data");
        var holdId = Guid.Parse(data.HoldId);
        var affected = await conn.QueryAsync<Guid>(new CommandDefinition(
            "SELECT order_id FROM order_blocks WHERE hold_id = @holdId", new { holdId }, tx, cancellationToken: ct));
        foreach (var order in await Store.LockManyAsync(conn, tx, affected, ct))
        {
            await conn.ExecuteAsync(new CommandDefinition(
                "UPDATE order_blocks SET status = @Decision WHERE order_id = @Id AND hold_id = @holdId",
                new { data.Decision, order.Id, holdId }, tx, cancellationToken: ct));
            if (order.Status != OrderStatus.Blocked || order.BlockCode != "QUARANTINE" || order.StatusBeforeBlock is null) continue;
            var pending = await conn.ExecuteScalarAsync<int>(new CommandDefinition(
                "SELECT count(*) FROM order_blocks WHERE order_id = @Id AND status IN ('OPEN', 'REJECTED')",
                new { order.Id }, tx, cancellationToken: ct));
            if (pending > 0) continue;
            await Store.ChangeStatusAsync(conn, tx, order, order.StatusBeforeBlock, null, Actor.Orders,
                ev.Envelope.CorrelationId, ev.Envelope.Id, ct);
        }
    }
}
