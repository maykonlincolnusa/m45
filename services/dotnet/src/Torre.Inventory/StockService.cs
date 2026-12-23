using Dapper;
using Google.Protobuf;
using Grpc.Core;
using Npgsql;
using Torre.Contracts.Inventory.V1;
using Torre.Messaging;

namespace Torre.Inventory;

public static class StockQueries
{
    private sealed record CandidateRow(Guid LotId, string LotNumber, string PositionCode, DateOnly ExpiresOn,
        string Zone, string Aisle, int Bay, int Level, int Available);

    /// <summary>
    /// Reservable stock of an owner's product: no OPEN or REJECTED hold on the balance. With forUpdate the rows
    /// are locked in the fixed order (zone, aisle, bay, level, lot_id), docs/decisoes/0007.
    /// </summary>
    public static async Task<IReadOnlyList<Candidate>> CandidatesAsync(NpgsqlConnection conn, NpgsqlTransaction? tx,
        string ownerId, string sku, IReadOnlyCollection<Guid> excluded, bool forUpdate, CancellationToken ct)
    {
        var sql = """
            SELECT b.lot_id AS LotId, l.number AS LotNumber, b.position_code AS PositionCode, l.expires_on AS ExpiresOn,
                   p.zone_code AS Zone, p.aisle AS Aisle, p.bay AS Bay, p.level AS Level, b.on_hand - b.reserved AS Available
              FROM stock_balances b
              JOIN lots l ON l.id = b.lot_id
              JOIN positions p ON p.code = b.position_code
             WHERE l.owner_id = @ownerId AND l.product_sku = @sku AND NOT (b.lot_id = ANY(@excluded))
               AND NOT EXISTS (SELECT 1 FROM holds h WHERE h.lot_id = b.lot_id AND h.position_code = b.position_code
                                                       AND h.status IN ('OPEN', 'REJECTED'))
             ORDER BY p.zone_code, p.aisle, p.bay, p.level, b.lot_id
            """ + (forUpdate ? " FOR UPDATE OF b" : "");
        var rows = await conn.QueryAsync<CandidateRow>(new CommandDefinition(sql,
            new { ownerId, sku, excluded = excluded.ToArray() }, tx, cancellationToken: ct));
        return rows.Select(r => new Candidate(r.LotId, r.LotNumber, r.PositionCode, r.ExpiresOn,
            r.Zone, r.Aisle, r.Bay, r.Level, r.Available)).ToList();
    }
}

/// <summary>
/// gRPC stock operations used by orders. Each call is one transaction with row locks in the fixed order, and is
/// idempotent by RequestContext.idempotency_key. If a quarantine and a shipment race, exactly one wins: both lock
/// the same balance rows in the same order, and the shipment re-reads the holds after taking the locks.
/// </summary>
public sealed class StockService : Torre.Contracts.Inventory.V1.StockService.StockServiceBase
{
    private readonly NpgsqlDataSource _db;
    private readonly ILogger<StockService> _log;

    public StockService(NpgsqlDataSource db, ILogger<StockService> log)
    {
        _db = db;
        _log = log;
    }

    private static void Require(bool ok, string message)
    {
        if (!ok) throw new RpcException(new Status(StatusCode.InvalidArgument, message));
    }

    private static void ValidateContext(RequestContext? ctx)
    {
        Require(ctx is not null, "context obrigatório");
        Require(ctx!.IdempotencyKey.Length is >= 8 and <= 128, "idempotency_key de 8 a 128 caracteres");
        Require(Guid.TryParse(ctx.CorrelationId, out _), "correlation_id deve ser um UUID");
        Require(ctx.RequestedBy.Length is > 0 and <= 200, "requested_by obrigatório");
    }

    /// <summary>Runs fn once per idempotency key; a repeated key returns the stored response.</summary>
    private async Task<T> Idempotent<T>(string method, RequestContext ctx, MessageParser<T> parser,
        Func<NpgsqlConnection, NpgsqlTransaction, Task<T>> fn, CancellationToken ct) where T : IMessage<T>
    {
        for (var attempt = 1; ; attempt++)
        {
            try
            {
                await using var conn = await _db.OpenConnectionAsync(ct);
                await using var tx = await conn.BeginTransactionAsync(ct);
                await conn.ExecuteAsync(new CommandDefinition("SET LOCAL lock_timeout = '3s'", transaction: tx, cancellationToken: ct));
                // Serialize calls with the same key (two retries arriving together).
                await conn.ExecuteAsync(new CommandDefinition("SELECT pg_advisory_xact_lock(hashtextextended(@k, 0))",
                    new { k = ctx.IdempotencyKey }, tx, cancellationToken: ct));
                var stored = await conn.QuerySingleOrDefaultAsync<(string Method, byte[] Response)?>(new CommandDefinition(
                    "SELECT method, response FROM grpc_requests WHERE idempotency_key = @k", new { k = ctx.IdempotencyKey }, tx, cancellationToken: ct));
                if (stored is { } s)
                {
                    if (s.Method != method)
                        throw new RpcException(new Status(StatusCode.InvalidArgument, "idempotency_key já usada em outra operação"));
                    return parser.ParseFrom(s.Response);
                }
                var response = await fn(conn, tx);
                await conn.ExecuteAsync(new CommandDefinition(
                    "INSERT INTO grpc_requests (idempotency_key, method, response) VALUES (@k, @m, @r)",
                    new { k = ctx.IdempotencyKey, m = method, r = response.ToByteArray() }, tx, cancellationToken: ct));
                await tx.CommitAsync(ct);
                return response;
            }
            catch (Exception ex) when (IdempotentConsumer.IsTransient(ex) && attempt < 3 && !ct.IsCancellationRequested)
            {
                _log.LogWarning("{Method}: falha temporária ({Error}); tentativa {Attempt}", method, ex.Message, attempt + 1);
                await Task.Delay(100 * attempt, ct);
            }
            catch (Exception ex) when (IdempotentConsumer.IsTransient(ex))
            {
                throw new RpcException(new Status(StatusCode.Unavailable, "estoque ocupado; tente de novo: " + ex.Message));
            }
        }
    }

    public override Task<ReserveStockResponse> ReserveStock(ReserveStockRequest request, ServerCallContext context)
    {
        ValidateContext(request.Context);
        Require(Guid.TryParse(request.OrderId, out var orderId), "order_id deve ser um UUID");
        Require(request.OwnerId.Length is > 0 and <= 32, "owner_id obrigatório");
        Require(request.Lines.Count is > 0 and <= 100, "de 1 a 100 linhas");
        Require(request.Lines.All(l => l.Quantity is > 0 and <= 100000 && l.ProductSku.Length is > 0 and <= 24), "linha inválida");
        Require(request.Lines.Select(l => l.ProductSku).Distinct().Count() == request.Lines.Count, "SKU repetido no pedido");
        var excluded = new List<Guid>();
        foreach (var e in request.ExcludedLotIds)
        {
            Require(Guid.TryParse(e, out var g), "excluded_lot_ids deve conter UUIDs");
            excluded.Add(g);
        }

        return Idempotent("ReserveStock", request.Context, ReserveStockResponse.Parser, async (conn, tx) =>
        {
            var ct = context.CancellationToken;
            var existing = await conn.QuerySingleOrDefaultAsync<Guid?>(new CommandDefinition(
                "SELECT id FROM reservations WHERE order_id = @orderId AND status = 'ACTIVE' FOR UPDATE",
                new { orderId }, tx, cancellationToken: ct));
            if (existing is { } existingId)
            {
                var r = new ReserveStockResponse
                {
                    Result = ReserveResult.AlreadyReserved, ReservationId = existingId.ToString(), Message = "pedido já tem reserva ativa",
                };
                r.Allocations.AddRange(await LinesAsync(conn, tx, existingId, ct));
                return r;
            }

            var today = DateOnly.FromDateTime(DateTime.UtcNow);
            var plan = new List<Allocation>();
            foreach (var line in request.Lines.OrderBy(l => l.ProductSku, StringComparer.Ordinal))
            {
                var candidates = await StockQueries.CandidatesAsync(conn, tx, request.OwnerId, line.ProductSku, excluded, forUpdate: true, ct);
                var allocation = Fefo.Allocate(candidates, line.Quantity, today);
                if (allocation is null)
                {
                    var available = candidates.Where(c => c.ExpiresOn >= today).Sum(c => c.Available);
                    return new ReserveStockResponse
                    {
                        Result = ReserveResult.InsufficientStock,
                        Message = $"saldo insuficiente de {line.ProductSku}: pedido {line.Quantity}, disponível {available}",
                    };
                }
                plan.AddRange(allocation);
            }

            var reservationId = Guid.NewGuid();
            await conn.ExecuteAsync(new CommandDefinition(
                "INSERT INTO reservations (id, order_id, owner_id, status) VALUES (@reservationId, @orderId, @OwnerId, 'ACTIVE')",
                new { reservationId, orderId, request.OwnerId }, tx, cancellationToken: ct));
            foreach (var a in plan)
            {
                await conn.ExecuteAsync(new CommandDefinition(
                    "UPDATE stock_balances SET reserved = reserved + @Quantity WHERE lot_id = @LotId AND position_code = @PositionCode",
                    a, tx, cancellationToken: ct));
                await conn.ExecuteAsync(new CommandDefinition("""
                    INSERT INTO reservation_lines (reservation_id, lot_id, position_code, quantity)
                    VALUES (@reservationId, @LotId, @PositionCode, @Quantity)
                    """, new { reservationId, a.LotId, a.PositionCode, a.Quantity }, tx, cancellationToken: ct));
            }
            var response = new ReserveStockResponse { Result = ReserveResult.Reserved, ReservationId = reservationId.ToString(), Message = "reservado por FEFO" };
            response.Allocations.AddRange(plan.Select(ToProto));
            return response;
        }, context.CancellationToken);
    }

    public override Task<ReleaseReservationResponse> ReleaseReservation(ReleaseReservationRequest request, ServerCallContext context)
    {
        ValidateContext(request.Context);
        Require(Guid.TryParse(request.ReservationId, out var reservationId), "reservation_id deve ser um UUID");
        return Idempotent("ReleaseReservation", request.Context, ReleaseReservationResponse.Parser, async (conn, tx) =>
        {
            var ct = context.CancellationToken;
            var status = await conn.QuerySingleOrDefaultAsync<string?>(new CommandDefinition(
                "SELECT status FROM reservations WHERE id = @reservationId FOR UPDATE", new { reservationId }, tx, cancellationToken: ct));
            if (status != "ACTIVE") return new ReleaseReservationResponse { Released = false };
            var lines = await LockedLinesAsync(conn, tx, reservationId, ct);
            foreach (var l in lines)
                await conn.ExecuteAsync(new CommandDefinition(
                    "UPDATE stock_balances SET reserved = reserved - @Quantity WHERE lot_id = @LotId AND position_code = @PositionCode",
                    l, tx, cancellationToken: ct));
            await conn.ExecuteAsync(new CommandDefinition(
                "UPDATE reservations SET status = 'RELEASED', updated_at = now() WHERE id = @reservationId",
                new { reservationId }, tx, cancellationToken: ct));
            return new ReleaseReservationResponse { Released = true };
        }, context.CancellationToken);
    }

    public override Task<ConfirmShipmentResponse> ConfirmShipment(ConfirmShipmentRequest request, ServerCallContext context)
    {
        ValidateContext(request.Context);
        Require(Guid.TryParse(request.OrderId, out var orderId), "order_id deve ser um UUID");
        Require(Guid.TryParse(request.ReservationId, out var reservationId), "reservation_id deve ser um UUID");
        Require(System.Text.RegularExpressions.Regex.IsMatch(request.DockCode, "^DOCA-[0-9]{2}$"), "dock_code inválido");
        var actor = Actor.FromRequestedBy(request.Context.RequestedBy);

        return Idempotent("ConfirmShipment", request.Context, ConfirmShipmentResponse.Parser, async (conn, tx) =>
        {
            var ct = context.CancellationToken;
            var reservation = await conn.QuerySingleOrDefaultAsync<(Guid OrderId, string Status)?>(new CommandDefinition(
                "SELECT order_id, status FROM reservations WHERE id = @reservationId FOR UPDATE", new { reservationId }, tx, cancellationToken: ct));
            if (reservation is null || reservation.Value.OrderId != orderId)
                return new ConfirmShipmentResponse { Result = ShipmentResult.RejectedNotFound, Message = "reserva não encontrada para este pedido" };
            if (reservation.Value.Status == "SHIPPED")
                return new ConfirmShipmentResponse { Result = ShipmentResult.AlreadyConfirmed, Message = "saída já confirmada" };
            if (reservation.Value.Status != "ACTIVE")
                return new ConfirmShipmentResponse { Result = ShipmentResult.RejectedNotFound, Message = "reserva liberada" };

            // Locks first (fixed order), then the holds are read: a quarantine committed before we got the lock is seen.
            var lines = await LockedLinesAsync(conn, tx, reservationId, ct);
            var blocking = (await conn.QueryAsync<Guid>(new CommandDefinition("""
                SELECT h.id FROM holds h JOIN reservation_lines rl ON rl.lot_id = h.lot_id AND rl.position_code = h.position_code
                 WHERE rl.reservation_id = @reservationId AND h.status IN ('OPEN', 'REJECTED') ORDER BY h.id
                """, new { reservationId }, tx, cancellationToken: ct))).ToList();
            if (blocking.Count > 0)
            {
                var rejected = new ConfirmShipmentResponse
                {
                    Result = ShipmentResult.RejectedQuarantine, Message = "parte do saldo reservado está em quarentena: nada foi baixado",
                };
                rejected.HoldIds.AddRange(blocking.Select(b => b.ToString()));
                return rejected;
            }
            if (lines.Any(l => l.OnHand < l.Quantity || l.Reserved < l.Quantity))
                return new ConfirmShipmentResponse { Result = ShipmentResult.RejectedInsufficient, Message = "saldo insuficiente na posição" };

            var now = DateTimeOffset.UtcNow;
            var response = new ConfirmShipmentResponse { Result = ShipmentResult.Confirmed, Message = "saída confirmada" };
            foreach (var l in lines)
            {
                await conn.ExecuteAsync(new CommandDefinition(
                    "UPDATE stock_balances SET reserved = reserved - @Quantity WHERE lot_id = @LotId AND position_code = @PositionCode",
                    l, tx, cancellationToken: ct));
                var movementId = Guid.NewGuid();
                // The ledger trigger deducts on_hand; the CHECK keeps it from ever going negative.
                await conn.ExecuteAsync(new CommandDefinition("""
                    INSERT INTO movements (id, type, lot_id, position_code, quantity_delta, reference_kind, reference_id,
                                           recorded_at, recorded_by_kind, recorded_by_id, recorded_by_name, correlation_id)
                    VALUES (@movementId, 'SHIPMENT', @LotId, @PositionCode, @Delta, 'ORDER', @Order, @now, @Kind, @ActorId, @ActorName, @Correlation::uuid)
                    """, new { movementId, l.LotId, l.PositionCode, Delta = -l.Quantity, Order = orderId.ToString(), now,
                               Kind = actor.Kind, ActorId = actor.Id, ActorName = actor.Name, Correlation = request.Context.CorrelationId },
                    tx, cancellationToken: ct));
                await Outbox.EnqueueAsync(conn, tx, InventoryEvents.Topic, CloudEvent.Create(
                    InventoryEvents.MovementRecorded, InventoryEvents.Source, l.Zone, request.Context.CorrelationId,
                    new MovementRecordedData(movementId.ToString(), "SHIPMENT", l.LotId.ToString(), l.LotNumber, l.ProductSku, l.OwnerId,
                        l.PositionCode, l.Zone, -l.Quantity, new MovementReference("ORDER", orderId.ToString()),
                        CloudEvent.Timestamp(now), actor), now), ct);
                response.MovementIds.Add(movementId.ToString());
                response.Shipped.Add(new Torre.Contracts.Inventory.V1.Allocation
                {
                    LotId = l.LotId.ToString(), LotNumber = l.LotNumber, PositionCode = l.PositionCode, Quantity = l.Quantity,
                    ExpiresOn = l.ExpiresOn.ToString("yyyy-MM-dd"),
                });
            }
            await conn.ExecuteAsync(new CommandDefinition(
                "UPDATE reservations SET status = 'SHIPPED', dock_code = @DockCode, updated_at = now() WHERE id = @reservationId",
                new { reservationId, request.DockCode }, tx, cancellationToken: ct));
            _log.LogInformation("saída confirmada: pedido {Order}, {Lines} linhas", orderId, lines.Count);
            return response;
        }, context.CancellationToken);
    }

    private sealed record LockedLine(Guid LotId, string PositionCode, int Quantity, int OnHand, int Reserved, string Zone,
        string LotNumber, string ProductSku, string OwnerId, DateOnly ExpiresOn);

    /// <summary>The reservation's balance rows, locked in the fixed order.</summary>
    private static async Task<List<LockedLine>> LockedLinesAsync(NpgsqlConnection conn, NpgsqlTransaction tx, Guid reservationId, CancellationToken ct) =>
        (await conn.QueryAsync<LockedLine>(new CommandDefinition("""
            SELECT rl.lot_id AS LotId, rl.position_code AS PositionCode, rl.quantity AS Quantity, b.on_hand AS OnHand,
                   b.reserved AS Reserved, p.zone_code AS Zone, l.number AS LotNumber, l.product_sku AS ProductSku,
                   l.owner_id AS OwnerId, l.expires_on AS ExpiresOn
              FROM reservation_lines rl
              JOIN stock_balances b ON b.lot_id = rl.lot_id AND b.position_code = rl.position_code
              JOIN positions p ON p.code = rl.position_code
              JOIN lots l ON l.id = rl.lot_id
             WHERE rl.reservation_id = @reservationId
             ORDER BY p.zone_code, p.aisle, p.bay, p.level, rl.lot_id
               FOR UPDATE OF b
            """, new { reservationId }, tx, cancellationToken: ct))).ToList();

    private static async Task<IEnumerable<Torre.Contracts.Inventory.V1.Allocation>> LinesAsync(NpgsqlConnection conn, NpgsqlTransaction tx, Guid reservationId, CancellationToken ct) =>
        (await conn.QueryAsync<(Guid LotId, string LotNumber, string PositionCode, int Quantity, DateOnly ExpiresOn)>(new CommandDefinition("""
            SELECT rl.lot_id, l.number, rl.position_code, rl.quantity, l.expires_on
              FROM reservation_lines rl JOIN lots l ON l.id = rl.lot_id WHERE rl.reservation_id = @reservationId
             ORDER BY rl.position_code
            """, new { reservationId }, tx, cancellationToken: ct)))
        .Select(r => new Torre.Contracts.Inventory.V1.Allocation
        {
            LotId = r.LotId.ToString(), LotNumber = r.LotNumber, PositionCode = r.PositionCode, Quantity = r.Quantity,
            ExpiresOn = r.ExpiresOn.ToString("yyyy-MM-dd"),
        });

    private static Torre.Contracts.Inventory.V1.Allocation ToProto(Allocation a) => new()
    {
        LotId = a.LotId.ToString(), LotNumber = a.LotNumber, PositionCode = a.PositionCode, Quantity = a.Quantity,
        ExpiresOn = a.ExpiresOn.ToString("yyyy-MM-dd"),
    };
}
