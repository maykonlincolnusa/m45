using System.Text.Json;
using Dapper;
using Npgsql;
using Torre.Messaging;

namespace Torre.Orders;

/// <summary>
/// Loads the fictitious orders of seed/warehouse.json once, as CREATED. The reserver then asks the inventory
/// for stock, the same way as for an order created through the API.
/// </summary>
public static class Seed
{
    private const int Version = 1;

    private sealed record SeedFile(SeedOrder[] Orders);
    private sealed record SeedOrder(Guid Id, string Number, string OwnerId, JsonElement Destination, string DockCode, SeedLine[] Lines);
    private sealed record SeedLine(string ProductSku, int Quantity);

    public static async Task LoadAsync(NpgsqlDataSource db, string path, ILogger log, CancellationToken ct)
    {
        await using var conn = await db.OpenConnectionAsync(ct);
        await using var tx = await conn.BeginTransactionAsync(ct);
        await conn.ExecuteAsync(new CommandDefinition("SELECT pg_advisory_xact_lock(7367)", transaction: tx, cancellationToken: ct));
        if (await conn.ExecuteScalarAsync<bool>(new CommandDefinition(
                "SELECT EXISTS (SELECT 1 FROM seed_loads WHERE version = @Version)", new { Version }, tx, cancellationToken: ct)))
        {
            log.LogInformation("pedidos fictícios já carregados");
            return;
        }
        var seed = JsonSerializer.Deserialize<SeedFile>(await File.ReadAllTextAsync(path, ct), JsonFormats.Data)
                   ?? throw new InvalidOperationException("seed vazio");
        foreach (var o in seed.Orders)
        {
            await conn.ExecuteAsync(new CommandDefinition("""
                INSERT INTO orders (id, number, owner_id, destination, dock_code, status)
                VALUES (@Id, @Number, @OwnerId, @Destination::jsonb, @DockCode, 'CREATED')
                """, new { o.Id, o.Number, o.OwnerId, Destination = o.Destination.GetRawText(), o.DockCode }, tx, cancellationToken: ct));
            foreach (var l in o.Lines)
                await conn.ExecuteAsync(new CommandDefinition(
                    "INSERT INTO order_lines (order_id, product_sku, quantity) VALUES (@Id, @ProductSku, @Quantity)",
                    new { o.Id, l.ProductSku, l.Quantity }, tx, cancellationToken: ct));
            await Store.CreatedEventAsync(conn, tx,
                new OrderRow(o.Id, o.Number, o.OwnerId, o.DockCode, OrderStatus.Created, null, null, null, 1), Actor.Seed, ct);
        }
        await conn.ExecuteAsync(new CommandDefinition("INSERT INTO seed_loads (version) VALUES (@Version)", new { Version }, tx, cancellationToken: ct));
        await tx.CommitAsync(ct);
        log.LogInformation("pedidos fictícios carregados: {Orders}", seed.Orders.Length);
    }
}
