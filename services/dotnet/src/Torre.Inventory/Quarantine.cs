using System.Text.Json;
using Dapper;
using Npgsql;
using Torre.Messaging;

namespace Torre.Inventory;

/// <summary>
/// Reaction to telemetry: an open excursion quarantines the balance of the affected zone (same lot in another
/// zone stays available). The end of the excursion releases nothing: only a person with the quality profile does.
/// </summary>
public static class Quarantine
{
    private sealed record ZoneBalance(Guid LotId, string PositionCode, int OnHand, string Number, string ProductSku, string OwnerId);
    private sealed record Shipped(Guid MovementId, Guid LotId, int Quantity, DateTime RecordedAt, string OrderId, string Number, string OwnerId);

    public static async Task OnExcursionOpened(ConsumedEvent ev, NpgsqlConnection conn, NpgsqlTransaction tx, CancellationToken ct)
    {
        var data = ev.Envelope.Data.Deserialize<ExcursionOpenedData>(JsonFormats.Data)!;
        var excursionId = Guid.Parse(data.ExcursionId);
        var firstOut = DateTimeOffset.Parse(data.FirstOutOfRangeAt);
        var now = DateTimeOffset.UtcNow;

        await conn.ExecuteAsync(new CommandDefinition("SET LOCAL lock_timeout = '3s'", transaction: tx, cancellationToken: ct));
        await conn.ExecuteAsync(new CommandDefinition("""
            INSERT INTO excursions (id, zone_code, first_out_of_range_at, opened_at, peak_c)
            VALUES (@Id, @Zone, @First, @Opened, @Peak) ON CONFLICT (id) DO NOTHING
            """, new { Id = excursionId, Zone = data.ZoneCode, First = firstOut, Opened = DateTimeOffset.Parse(data.OpenedAt), Peak = data.PeakC },
            tx, cancellationToken: ct));

        // Lock the zone's balances in the fixed order (zone, aisle, bay, level, lot_id): docs/decisoes/0007.
        var balances = (await conn.QueryAsync<ZoneBalance>(new CommandDefinition("""
            SELECT b.lot_id AS LotId, b.position_code AS PositionCode, b.on_hand AS OnHand,
                   l.number AS Number, l.product_sku AS ProductSku, l.owner_id AS OwnerId
              FROM stock_balances b
              JOIN positions p ON p.code = b.position_code
              JOIN lots l ON l.id = b.lot_id
             WHERE p.zone_code = @Zone
             ORDER BY p.zone_code, p.aisle, p.bay, p.level, b.lot_id
               FOR UPDATE OF b
            """, new { Zone = data.ZoneCode }, tx, cancellationToken: ct))).ToList();

        var holds = new List<HoldData>();
        foreach (var b in balances.Where(b => b.OnHand > 0))
        {
            var holdId = Guid.NewGuid();
            var inserted = await conn.ExecuteAsync(new CommandDefinition("""
                INSERT INTO holds (id, excursion_id, zone_code, lot_id, position_code, quantity, reason, status, applied_at)
                VALUES (@Id, @Excursion, @Zone, @Lot, @Position, @Qty, 'TEMPERATURE_EXCURSION', 'OPEN', @At)
                ON CONFLICT (excursion_id, lot_id, position_code) DO NOTHING
                """, new { Id = holdId, Excursion = excursionId, Zone = data.ZoneCode, Lot = b.LotId, Position = b.PositionCode, Qty = b.OnHand, At = now },
                tx, cancellationToken: ct));
            if (inserted == 1)
                holds.Add(new HoldData(holdId.ToString(), b.LotId.ToString(), b.Number, b.ProductSku, b.OwnerId, b.PositionCode, b.OnHand));
        }

        await Outbox.EnqueueAsync(conn, tx, InventoryEvents.Topic, CloudEvent.Create(
            InventoryEvents.QuarantineApplied, InventoryEvents.Source, data.ZoneCode, ev.Envelope.CorrelationId,
            new QuarantineAppliedData(data.ExcursionId, data.ZoneCode, "TEMPERATURE_EXCURSION", CloudEvent.Timestamp(now), holds),
            now, ev.Envelope.Id), ct);

        // Lots that left the zone between the first out-of-range reading and this quarantine.
        var shipped = await conn.QueryAsync<Shipped>(new CommandDefinition("""
            SELECT m.id AS MovementId, m.lot_id AS LotId, -m.quantity_delta AS Quantity, m.recorded_at AS RecordedAt,
                   m.reference_id AS OrderId, l.number AS Number, l.owner_id AS OwnerId
              FROM movements m
              JOIN positions p ON p.code = m.position_code
              JOIN lots l ON l.id = m.lot_id
             WHERE p.zone_code = @Zone AND m.type = 'SHIPMENT' AND m.reference_kind = 'ORDER'
               AND m.recorded_at >= @First
             ORDER BY m.recorded_at
            """, new { Zone = data.ZoneCode, First = firstOut }, tx, cancellationToken: ct));
        foreach (var s in shipped)
        {
            var flagged = await conn.ExecuteAsync(new CommandDefinition("""
                INSERT INTO shipment_flags (id, excursion_id, zone_code, movement_id, order_id, lot_id, quantity, shipped_at, first_out_of_range_at)
                VALUES (@Id, @Excursion, @Zone, @Movement, @Order::uuid, @Lot, @Qty, @At, @First)
                ON CONFLICT (excursion_id, movement_id) DO NOTHING
                """, new { Id = Guid.NewGuid(), Excursion = excursionId, Zone = data.ZoneCode, Movement = s.MovementId, Order = s.OrderId,
                           Lot = s.LotId, Qty = s.Quantity, At = s.RecordedAt, First = firstOut }, tx, cancellationToken: ct));
            if (flagged == 0) continue;
            await Outbox.EnqueueAsync(conn, tx, InventoryEvents.Topic, CloudEvent.Create(
                InventoryEvents.ShipmentFlagged, InventoryEvents.Source, data.ZoneCode, ev.Envelope.CorrelationId,
                new ShipmentFlaggedData("SHIPPED_DURING_EXCURSION", data.ExcursionId, data.ZoneCode, s.OrderId, s.LotId.ToString(),
                    s.Number, s.OwnerId, s.Quantity, CloudEvent.Timestamp(new DateTimeOffset(s.RecordedAt, TimeSpan.Zero)), data.FirstOutOfRangeAt),
                now, ev.Envelope.Id), ct);
        }
    }

    /// <summary>Records the end of the excursion for the timeline. Releases nothing.</summary>
    public static Task OnExcursionClosed(ConsumedEvent ev, NpgsqlConnection conn, NpgsqlTransaction tx, CancellationToken ct)
    {
        var data = ev.Envelope.Data.Deserialize<ExcursionClosedData>(JsonFormats.Data)!;
        return conn.ExecuteAsync(new CommandDefinition("""
            UPDATE excursions SET back_in_range_since = @Back, closed_at = @Closed, peak_c = @Peak WHERE id = @Id
            """, new { Id = Guid.Parse(data.ExcursionId), Back = DateTimeOffset.Parse(data.BackInRangeSince),
                       Closed = DateTimeOffset.Parse(data.ClosedAt), Peak = data.PeakC }, tx, cancellationToken: ct));
    }
}
