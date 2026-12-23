using System.Text.Json;
using Dapper;
using Npgsql;
using Torre.Messaging;

namespace Torre.Inventory;

/// <summary>
/// Loads the fictitious warehouse (seed/warehouse.json) once. Dates in the seed are day offsets relative to
/// the load day. Stock enters through RECEIPT movements, so the balance comes from the ledger.
/// </summary>
public static class Seed
{
    private const int Version = 1;

    private sealed record SeedFile(SeedOwner[] Owners, SeedCondition[] StorageConditions, SeedZone[] Zones,
        SeedPosition[] Positions, SeedProduct[] Products, SeedLot[] Lots, SeedStock[] Stock);
    private sealed record SeedOwner(string Id, string Name, string Size);
    private sealed record SeedCondition(string Code, string Name, decimal MinC, decimal MaxC);
    private sealed record SeedZone(string Code, string Name, string StorageCondition);
    private sealed record SeedPosition(string Code, string ZoneCode, string Aisle, int Bay, int Level);
    private sealed record SeedProduct(string Sku, string Name, string Presentation, string Unit, string StorageCondition);
    private sealed record SeedLot(Guid Id, string Number, string ProductSku, string OwnerId, int ManufacturedDaysAgo, int ExpiresInDays);
    private sealed record SeedStock(string LotNumber, string PositionCode, int Quantity);

    public static async Task LoadAsync(NpgsqlDataSource db, string path, ILogger log, CancellationToken ct)
    {
        await using var conn = await db.OpenConnectionAsync(ct);
        await using var tx = await conn.BeginTransactionAsync(ct);
        // Two replicas starting together: only one loads.
        await conn.ExecuteAsync(new CommandDefinition("SELECT pg_advisory_xact_lock(7366)", transaction: tx, cancellationToken: ct));
        if (await conn.ExecuteScalarAsync<bool>(new CommandDefinition(
                "SELECT EXISTS (SELECT 1 FROM seed_loads WHERE version = @Version)", new { Version }, tx, cancellationToken: ct)))
        {
            log.LogInformation("galpão fictício já carregado");
            return;
        }
        var seed = JsonSerializer.Deserialize<SeedFile>(await File.ReadAllTextAsync(path, ct), JsonFormats.Data)
                   ?? throw new InvalidOperationException("seed vazio");
        var today = DateOnly.FromDateTime(DateTime.UtcNow);

        Task Exec(string sql, object args) => conn.ExecuteAsync(new CommandDefinition(sql, args, tx, cancellationToken: ct));
        foreach (var o in seed.Owners) await Exec("INSERT INTO owners (id, name, size) VALUES (@Id, @Name, @Size)", o);
        foreach (var c in seed.StorageConditions)
            await Exec("INSERT INTO storage_conditions (code, name, min_c, max_c) VALUES (@Code, @Name, @MinC, @MaxC)", c);
        foreach (var z in seed.Zones)
            await Exec("INSERT INTO zones (code, name, storage_condition) VALUES (@Code, @Name, @StorageCondition)", z);
        foreach (var p in seed.Positions)
            await Exec("INSERT INTO positions (code, zone_code, aisle, bay, level) VALUES (@Code, @ZoneCode, @Aisle, @Bay, @Level)", p);
        foreach (var p in seed.Products)
            await Exec("""
                INSERT INTO products (sku, name, presentation, unit, storage_condition)
                VALUES (@Sku, @Name, @Presentation, @Unit, @StorageCondition)
                """, p);
        var lots = seed.Lots.ToDictionary(l => l.Number);
        foreach (var l in seed.Lots)
            await Exec("""
                INSERT INTO lots (id, number, product_sku, owner_id, manufactured_on, expires_on)
                VALUES (@Id, @Number, @ProductSku, @OwnerId, @Made, @Expires)
                """,
                new { l.Id, l.Number, l.ProductSku, l.OwnerId, Made = today.AddDays(-l.ManufacturedDaysAgo), Expires = today.AddDays(l.ExpiresInDays) });

        var correlation = Guid.NewGuid().ToString();
        var now = DateTimeOffset.UtcNow;
        var zoneOf = seed.Positions.ToDictionary(p => p.Code, p => p.ZoneCode);
        foreach (var s in seed.Stock)
        {
            var lot = lots[s.LotNumber];
            var movementId = Guid.NewGuid();
            await Exec("""
                INSERT INTO movements (id, type, lot_id, position_code, quantity_delta, reference_kind, reference_id,
                                       recorded_at, recorded_by_kind, recorded_by_id, recorded_by_name, correlation_id)
                VALUES (@Id, 'RECEIPT', @LotId, @Position, @Qty, 'SEED', 'warehouse.json', @At, @Kind, @ActorId, @ActorName, @Correlation::uuid)
                """,
                new { Id = movementId, LotId = lot.Id, Position = s.PositionCode, Qty = s.Quantity, At = now,
                      Kind = Actor.Seed.Kind, ActorId = Actor.Seed.Id, ActorName = Actor.Seed.Name, Correlation = correlation });
            var ev = CloudEvent.Create(InventoryEvents.MovementRecorded, InventoryEvents.Source, zoneOf[s.PositionCode], correlation,
                new MovementRecordedData(movementId.ToString(), "RECEIPT", lot.Id.ToString(), lot.Number, lot.ProductSku, lot.OwnerId,
                    s.PositionCode, zoneOf[s.PositionCode], s.Quantity, new MovementReference("SEED", "warehouse.json"),
                    CloudEvent.Timestamp(now), Actor.Seed), now);
            await Outbox.EnqueueAsync(conn, tx, InventoryEvents.Topic, ev, ct);
        }
        await Exec("INSERT INTO seed_loads (version) VALUES (@Version)", new { Version });
        await tx.CommitAsync(ct);
        log.LogInformation("galpão fictício carregado: {Lots} lotes, {Stock} saldos", seed.Lots.Length, seed.Stock.Length);
    }
}
