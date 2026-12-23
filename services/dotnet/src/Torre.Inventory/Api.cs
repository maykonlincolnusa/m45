using System.Security.Claims;
using Dapper;
using Npgsql;
using Torre.Messaging;

namespace Torre.Inventory;

/// <summary>
/// Internal HTTP API (backend network). Reads are for the BFF; the quality decision also requires the user's
/// own OIDC token with the quality role, checked here: a decision never depends only on the panel.
/// </summary>
public static class Api
{
    public sealed record DecisionRequest(string? Decision, string? Justification);

    private sealed record HoldRow(Guid Id, Guid ExcursionId, string ZoneCode, Guid LotId, string LotNumber, string ProductSku,
        string ProductName, string OwnerId, string OwnerName, string PositionCode, int Quantity, string Status, DateTime AppliedAt,
        string? Justification, string? DecidedById, string? DecidedByName, DateTime? DecidedAt,
        DateTime FirstOutOfRangeAt, DateTime OpenedAt, decimal PeakC, DateTime? BackInRangeSince, DateTime? ClosedAt);

    private const string HoldSelect = """
        SELECT h.id AS Id, h.excursion_id AS ExcursionId, h.zone_code AS ZoneCode, h.lot_id AS LotId, l.number AS LotNumber,
               l.product_sku AS ProductSku, pr.name AS ProductName, l.owner_id AS OwnerId, o.name AS OwnerName,
               h.position_code AS PositionCode, h.quantity AS Quantity, h.status AS Status, h.applied_at AS AppliedAt,
               h.justification AS Justification, h.decided_by_id AS DecidedById, h.decided_by_name AS DecidedByName,
               h.decided_at AS DecidedAt, e.first_out_of_range_at AS FirstOutOfRangeAt, e.opened_at AS OpenedAt,
               e.peak_c AS PeakC, e.back_in_range_since AS BackInRangeSince, e.closed_at AS ClosedAt
          FROM holds h
          JOIN lots l ON l.id = h.lot_id
          JOIN products pr ON pr.sku = l.product_sku
          JOIN owners o ON o.id = l.owner_id
          JOIN excursions e ON e.id = h.excursion_id
        """;

    private static object HoldView(HoldRow h) => new
    {
        holdId = h.Id, excursionId = h.ExcursionId, zoneCode = h.ZoneCode, lotId = h.LotId, lotNumber = h.LotNumber,
        productSku = h.ProductSku, productName = h.ProductName, ownerId = h.OwnerId, ownerName = h.OwnerName,
        positionCode = h.PositionCode, quantity = h.Quantity, status = h.Status, appliedAt = Ts(h.AppliedAt),
        decision = h.Status == "OPEN" ? null : new
        {
            justification = h.Justification, decidedBy = new { id = h.DecidedById, name = h.DecidedByName },
            decidedAt = Ts(h.DecidedAt),
        },
        excursion = new
        {
            firstOutOfRangeAt = Ts(h.FirstOutOfRangeAt), openedAt = Ts(h.OpenedAt), peakC = h.PeakC,
            backInRangeSince = Ts(h.BackInRangeSince), closedAt = Ts(h.ClosedAt),
            // The end of the excursion releases nothing: the decision is human.
            ended = h.ClosedAt is not null,
        },
    };

    private static string? Ts(DateTime? t) =>
        t is null ? null : CloudEvent.Timestamp(new DateTimeOffset(DateTime.SpecifyKind(t.Value, DateTimeKind.Utc)));

    public static void Map(WebApplication app, NpgsqlDataSource db)
    {
        app.MapGet("/holds", async (string? status, string? zone, string? excursionId, CancellationToken ct) =>
        {
            if (status is not (null or "OPEN" or "RELEASED" or "REJECTED"))
                return Results.BadRequest(new { error = "status deve ser OPEN, RELEASED ou REJECTED" });
            if (excursionId is not null && !Guid.TryParse(excursionId, out _))
                return Results.BadRequest(new { error = "excursionId inválido" });
            await using var conn = await db.OpenConnectionAsync(ct);
            var rows = await conn.QueryAsync<HoldRow>(new CommandDefinition(HoldSelect + """
                 WHERE (@Status::text IS NULL OR h.status = @Status)
                   AND (@Zone::text IS NULL OR h.zone_code = @Zone)
                   AND (@Excursion::uuid IS NULL OR h.excursion_id = @Excursion::uuid)
                 ORDER BY h.applied_at DESC, h.position_code LIMIT 500
                """, new { Status = status, Zone = zone, Excursion = excursionId }, cancellationToken: ct));
            return Results.Json(new { holds = rows.Select(HoldView) });
        }).RequireAuthorization("people-or-tv");

        app.MapGet("/holds/{id:guid}", async (Guid id, CancellationToken ct) =>
        {
            await using var conn = await db.OpenConnectionAsync(ct);
            var row = await conn.QuerySingleOrDefaultAsync<HoldRow>(new CommandDefinition(
                HoldSelect + " WHERE h.id = @id", new { id }, cancellationToken: ct));
            return row is null ? Results.NotFound(new { error = "quarentena não encontrada" }) : Results.Json(HoldView(row));
        });

        app.MapPost("/holds/{id:guid}/decision", async (Guid id, DecisionRequest body, ClaimsPrincipal user, CancellationToken ct) =>
        {
            if (body.Decision is not ("RELEASED" or "REJECTED"))
                return Results.BadRequest(new { error = "decision deve ser RELEASED (liberar) ou REJECTED (reprovar)" });
            var justification = body.Justification?.Trim() ?? "";
            if (justification.Length < 10 || justification.Length > 2000 || justification.Any(c => char.IsControl(c) && c is not ('\n' or '\r' or '\t')))
                return Results.BadRequest(new { error = "justificativa obrigatória, entre 10 e 2000 caracteres" });
            var actorId = user.FindFirst("sub")?.Value;
            var actorName = user.FindFirst("preferred_username")?.Value ?? user.FindFirst("name")?.Value;
            if (string.IsNullOrEmpty(actorId) || string.IsNullOrEmpty(actorName))
                return Results.Unauthorized();
            var actor = new Actor("user", actorId.Length <= 64 ? actorId : actorId[..64], actorName.Length <= 128 ? actorName : actorName[..128]);

            await using var conn = await db.OpenConnectionAsync(ct);
            await using var tx = await conn.BeginTransactionAsync(ct);
            var now = DateTimeOffset.UtcNow;
            var updated = await conn.ExecuteAsync(new CommandDefinition("""
                UPDATE holds SET status = @Decision, justification = @Justification, decided_by_id = @ActorId,
                                 decided_by_name = @ActorName, decided_at = @Now
                 WHERE id = @id AND status = 'OPEN'
                """, new { id, body.Decision, Justification = justification, ActorId = actor.Id, ActorName = actor.Name, Now = now },
                tx, cancellationToken: ct));
            var row = await conn.QuerySingleOrDefaultAsync<HoldRow>(new CommandDefinition(
                HoldSelect + " WHERE h.id = @id", new { id }, tx, cancellationToken: ct));
            if (row is null) return Results.NotFound(new { error = "quarentena não encontrada" });
            if (updated == 0) return Results.Conflict(new { error = $"esta quarentena já foi decidida ({row.Status})" });
            await Outbox.EnqueueAsync(conn, tx, InventoryEvents.Topic, CloudEvent.Create(
                InventoryEvents.QuarantineDecided, InventoryEvents.Source, row.ZoneCode, row.ExcursionId.ToString(),
                new QuarantineDecidedData(row.Id.ToString(), row.ExcursionId.ToString(), row.ZoneCode, row.LotId.ToString(),
                    row.LotNumber, row.OwnerId, body.Decision, justification, actor, CloudEvent.Timestamp(now)), now), ct);
            await tx.CommitAsync(ct);
            return Results.Json(HoldView(row));
        }).RequireAuthorization("quality");

        app.MapGet("/lots", async (string? q, string? zone, string? status, CancellationToken ct) =>
        {
            if (status is not (null or "AVAILABLE" or "QUARANTINE" or "REJECTED" or "EXPIRED"))
                return Results.BadRequest(new { error = "status deve ser AVAILABLE, QUARANTINE, REJECTED ou EXPIRED" });
            if (q is { Length: > 64 }) return Results.BadRequest(new { error = "busca de até 64 caracteres" });
            await using var conn = await db.OpenConnectionAsync(ct);
            var rows = await conn.QueryAsync<BalanceRow>(new CommandDefinition(BalanceSelect + """
                 WHERE (@Q::text IS NULL OR l.number ILIKE '%' || @Q || '%' OR pr.name ILIKE '%' || @Q || '%' OR l.product_sku ILIKE '%' || @Q || '%')
                   AND (@Zone::text IS NULL OR p.zone_code = @Zone)
                 ORDER BY l.expires_on, l.number, p.zone_code, p.aisle, p.bay, p.level
                """, new { Q = string.IsNullOrWhiteSpace(q) ? null : q.Trim(), Zone = zone }, cancellationToken: ct));
            var views = rows.Select(BalanceView).Where(v => status is null || v.status == status).ToList();
            return Results.Json(new { balances = views });
        });

        app.MapGet("/lots/{id:guid}", async (Guid id, CancellationToken ct) =>
        {
            await using var conn = await db.OpenConnectionAsync(ct);
            var balances = (await conn.QueryAsync<BalanceRow>(new CommandDefinition(BalanceSelect + """
                 WHERE l.id = @id ORDER BY p.zone_code, p.aisle, p.bay, p.level
                """, new { id }, cancellationToken: ct))).Select(BalanceView).ToList();
            if (balances.Count == 0) return Results.NotFound(new { error = "lote não encontrado ou sem saldo" });
            var movements = await conn.QueryAsync(new CommandDefinition("""
                SELECT id, type, position_code AS "positionCode", quantity_delta AS "quantityDelta", reference_kind AS "referenceKind",
                       reference_id AS "referenceId", to_char(recorded_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "recordedAt",
                       recorded_by_name AS "recordedBy"
                  FROM movements WHERE lot_id = @id ORDER BY recorded_at, id
                """, new { id }, cancellationToken: ct));
            return Results.Json(new { lotId = id, balances, movements });
        });

        // FEFO preview: what a reservation would take now, without reserving (operator's reallocation screen).
        app.MapGet("/availability", async (string? ownerId, string? sku, int? quantity, CancellationToken ct) =>
        {
            if (string.IsNullOrEmpty(ownerId) || string.IsNullOrEmpty(sku) || quantity is null or < 1 or > 100000)
                return Results.BadRequest(new { error = "ownerId, sku e quantity (1 a 100000) são obrigatórios" });
            await using var conn = await db.OpenConnectionAsync(ct);
            var candidates = await StockQueries.CandidatesAsync(conn, null, ownerId, sku, Array.Empty<Guid>(), forUpdate: false, ct);
            var allocation = Fefo.Allocate(candidates, quantity.Value, DateOnly.FromDateTime(DateTime.UtcNow));
            return Results.Json(new
            {
                ownerId, sku, quantity, enough = allocation is not null,
                available = candidates.Where(c => c.ExpiresOn >= DateOnly.FromDateTime(DateTime.UtcNow)).Sum(c => c.Available),
                allocations = allocation?.Select(a => new
                {
                    lotId = a.LotId, lotNumber = a.LotNumber, positionCode = a.PositionCode,
                    expiresOn = a.ExpiresOn.ToString("yyyy-MM-dd"), quantity = a.Quantity,
                }),
            });
        });

        app.MapGet("/flags", async (CancellationToken ct) =>
        {
            await using var conn = await db.OpenConnectionAsync(ct);
            var rows = await conn.QueryAsync(new CommandDefinition("""
                SELECT f.id, f.excursion_id AS "excursionId", f.zone_code AS "zoneCode", f.order_id AS "orderId",
                       f.lot_id AS "lotId", l.number AS "lotNumber", f.quantity,
                       to_char(f.shipped_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "shippedAt",
                       to_char(f.first_out_of_range_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "firstOutOfRangeAt",
                       'SHIPPED_DURING_EXCURSION' AS flag
                  FROM shipment_flags f JOIN lots l ON l.id = f.lot_id ORDER BY f.shipped_at DESC LIMIT 500
                """, cancellationToken: ct));
            return Results.Json(new { flags = rows });
        });
    }

    private sealed record BalanceRow(Guid LotId, string LotNumber, string ProductSku, string ProductName, string OwnerId,
        string OwnerName, DateOnly ManufacturedOn, DateOnly ExpiresOn, string PositionCode, string ZoneCode, int OnHand,
        int Reserved, string? HoldStatus, Guid? HoldId, Guid? ExcursionId);

    private const string BalanceSelect = """
        SELECT l.id AS LotId, l.number AS LotNumber, l.product_sku AS ProductSku, pr.name AS ProductName, l.owner_id AS OwnerId,
               o.name AS OwnerName, l.manufactured_on AS ManufacturedOn, l.expires_on AS ExpiresOn, b.position_code AS PositionCode,
               p.zone_code AS ZoneCode, b.on_hand AS OnHand, b.reserved AS Reserved,
               h.status AS HoldStatus, h.id AS HoldId, h.excursion_id AS ExcursionId
          FROM stock_balances b
          JOIN lots l ON l.id = b.lot_id
          JOIN products pr ON pr.sku = l.product_sku
          JOIN owners o ON o.id = l.owner_id
          JOIN positions p ON p.code = b.position_code
          LEFT JOIN LATERAL (
                SELECT hh.status, hh.id, hh.excursion_id FROM holds hh
                 WHERE hh.lot_id = b.lot_id AND hh.position_code = b.position_code AND hh.status IN ('OPEN', 'REJECTED')
                 ORDER BY (hh.status = 'REJECTED') DESC, hh.applied_at DESC LIMIT 1) h ON true
        """;

    private sealed record BalanceViewModel(Guid lotId, string lotNumber, string productSku, string productName, string ownerId,
        string ownerName, string manufacturedOn, string expiresOn, string positionCode, string zoneCode, int onHand,
        int reserved, int available, string status, Guid? holdId, Guid? excursionId);

    private static BalanceViewModel BalanceView(BalanceRow r)
    {
        var expired = r.ExpiresOn < DateOnly.FromDateTime(DateTime.UtcNow);
        var status = r.HoldStatus switch
        {
            "REJECTED" => "REJECTED",
            "OPEN" => "QUARANTINE",
            _ => expired ? "EXPIRED" : "AVAILABLE",
        };
        return new BalanceViewModel(r.LotId, r.LotNumber, r.ProductSku, r.ProductName, r.OwnerId, r.OwnerName,
            r.ManufacturedOn.ToString("yyyy-MM-dd"), r.ExpiresOn.ToString("yyyy-MM-dd"), r.PositionCode, r.ZoneCode,
            r.OnHand, r.Reserved, status == "AVAILABLE" ? r.OnHand - r.Reserved : 0, status, r.HoldId, r.ExcursionId);
    }
}
