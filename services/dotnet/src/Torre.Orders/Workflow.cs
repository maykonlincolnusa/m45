using Dapper;
using Grpc.Core;
using Npgsql;
using Torre.Contracts.Inventory.V1;
using Torre.Messaging;

namespace Torre.Orders;

/// <summary>Outcome of an operator action: null error means done.</summary>
public sealed record ActionOutcome(int StatusCode, string? Error)
{
    public static readonly ActionOutcome Done = new(200, null);
    public static ActionOutcome NotFound() => new(404, "pedido não encontrado");
    public static ActionOutcome Conflict(string message) => new(409, message);
}

/// <summary>
/// Order actions. Each one locks the order row, calls the inventory when stock is involved and commits the new
/// status in the same transaction. gRPC calls carry an idempotency key derived from the order version: a retry
/// after a failed commit gets the same answer and never applies twice.
/// </summary>
public sealed class Workflow(NpgsqlDataSource db, StockService.StockServiceClient stock, ServiceToken token, ILogger<Workflow> log)
{
    private static readonly TimeSpan Deadline = TimeSpan.FromSeconds(10);

    private static RequestContext Context(string action, OrderRow order, Actor actor, string correlationId) => new()
    {
        IdempotencyKey = $"{action}:{order.Id}:v{order.Version}",
        CorrelationId = correlationId,
        RequestedBy = actor.Kind == "user" ? $"user:{actor.Id}:{actor.Name}" : actor.Id,
    };

    private static AllocationRow ToRow(Allocation a) =>
        new(Guid.Parse(a.LotId), a.LotNumber, a.PositionCode, a.Quantity, DateOnly.Parse(a.ExpiresOn));

    /// <summary>CREATED → RESERVED (FEFO in the inventory) or BLOCKED (INSUFFICIENT_STOCK).</summary>
    public async Task<ActionOutcome> ReserveAsync(Guid id, Actor actor, CancellationToken ct)
    {
        await using var conn = await db.OpenConnectionAsync(ct);
        await using var tx = await conn.BeginTransactionAsync(ct);
        var order = await Store.LockAsync(conn, tx, id, ct);
        if (order is null) return ActionOutcome.NotFound();
        if (order.Status != OrderStatus.Created) return ActionOutcome.Conflict($"pedido em {order.Status}, não em CREATED");
        var correlation = Guid.NewGuid().ToString();
        var request = new ReserveStockRequest { Context = Context("reserve", order, actor, correlation), OrderId = id.ToString(), OwnerId = order.OwnerId };
        foreach (var line in await Store.LinesAsync(conn, tx, id, ct))
            request.Lines.Add(new ReserveLine { ProductSku = line.ProductSku, Quantity = line.Quantity });
        var response = await stock.ReserveStockAsync(request, headers: await token.HeadersAsync(ct), deadline: DateTime.UtcNow.Add(Deadline), cancellationToken: ct);
        switch (response.Result)
        {
            case ReserveResult.Reserved or ReserveResult.AlreadyReserved:
                await Store.ReplaceAllocationsAsync(conn, tx, id, response.Allocations.Select(ToRow), ct);
                await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Reserved, null, actor, correlation, null, ct,
                    reservationId: Guid.Parse(response.ReservationId));
                break;
            case ReserveResult.InsufficientStock:
                await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Blocked, new BlockReason("INSUFFICIENT_STOCK"), actor, correlation, null, ct);
                break;
            default:
                log.LogWarning("reserva do pedido {Number}: {Result} {Message}", order.Number, response.Result, response.Message);
                return ActionOutcome.Conflict($"o estoque respondeu {response.Result}: {response.Message}");
        }
        await tx.CommitAsync(ct);
        return ActionOutcome.Done;
    }

    /// <summary>Operator actions on an existing order.</summary>
    public async Task<ActionOutcome> ActAsync(Guid id, string action, Actor actor, CancellationToken ct)
    {
        await using var conn = await db.OpenConnectionAsync(ct);
        await using var tx = await conn.BeginTransactionAsync(ct);
        var order = await Store.LockAsync(conn, tx, id, ct);
        if (order is null) return ActionOutcome.NotFound();
        var target = OrderFlow.Target(action, order.Status);
        if (target is null) return ActionOutcome.Conflict($"a ação '{action}' não vale para um pedido em {order.Status}");
        var correlation = Guid.NewGuid().ToString();

        ActionOutcome outcome;
        switch (action)
        {
            case "pick" or "ready":
                await Store.ChangeStatusAsync(conn, tx, order, target, null, actor, correlation, null, ct);
                outcome = ActionOutcome.Done;
                break;
            case "ship":
                outcome = await ShipAsync(conn, tx, order, actor, correlation, ct);
                break;
            case "cancel":
                if (order.ReservationId is { } reservation)
                    await stock.ReleaseReservationAsync(new ReleaseReservationRequest
                    {
                        Context = Context("release", order, actor, correlation), ReservationId = reservation.ToString(),
                    }, headers: await token.HeadersAsync(ct), deadline: DateTime.UtcNow.Add(Deadline), cancellationToken: ct);
                await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Cancelled, new BlockReason("CANCELLED_BY_USER"),
                    actor, correlation, null, ct, clearReservation: true);
                outcome = ActionOutcome.Done;
                break;
            case "reallocate":
                outcome = await ReallocateAsync(conn, tx, order, actor, correlation, ct);
                break;
            default:
                return ActionOutcome.Conflict($"ação desconhecida: {action}");
        }
        if (outcome.Error is null || outcome.StatusCode == 409 && action == "ship")
            await tx.CommitAsync(ct);
        return outcome;
    }

    /// <summary>
    /// READY → SHIPPED. The inventory checks holds and deducts the stock in one transaction with row locks:
    /// if a quarantine got there first, nothing is deducted and the order is BLOCKED.
    /// </summary>
    private async Task<ActionOutcome> ShipAsync(NpgsqlConnection conn, NpgsqlTransaction tx, OrderRow order, Actor actor,
        string correlation, CancellationToken ct)
    {
        if (order.ReservationId is null) return ActionOutcome.Conflict("pedido sem reserva");
        var response = await stock.ConfirmShipmentAsync(new ConfirmShipmentRequest
        {
            Context = Context("ship", order, actor, correlation), OrderId = order.Id.ToString(),
            ReservationId = order.ReservationId.Value.ToString(), DockCode = order.DockCode ?? "",
        }, headers: await token.HeadersAsync(ct), deadline: DateTime.UtcNow.Add(Deadline), cancellationToken: ct);
        switch (response.Result)
        {
            case ShipmentResult.Confirmed or ShipmentResult.AlreadyConfirmed:
                await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Shipped, null, actor, correlation, null, ct);
                return ActionOutcome.Done;
            case ShipmentResult.RejectedQuarantine:
                foreach (var holdId in response.HoldIds)
                    await conn.ExecuteAsync(new CommandDefinition("""
                        INSERT INTO order_blocks (order_id, hold_id, status) VALUES (@Id, @hold, 'OPEN')
                        ON CONFLICT (order_id, hold_id) DO NOTHING
                        """, new { order.Id, hold = Guid.Parse(holdId) }, tx, cancellationToken: ct));
                await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Blocked,
                    new BlockReason("QUARANTINE", HoldIds: response.HoldIds.ToList()), actor, correlation, null, ct);
                return ActionOutcome.Conflict("saída recusada: há saldo do pedido em quarentena; o pedido foi bloqueado");
            default:
                return ActionOutcome.Conflict($"saída recusada pelo estoque: {response.Result} {response.Message}");
        }
    }

    /// <summary>BLOCKED → RESERVED with other available stock, never the lots that blocked the order.</summary>
    private async Task<ActionOutcome> ReallocateAsync(NpgsqlConnection conn, NpgsqlTransaction tx, OrderRow order, Actor actor,
        string correlation, CancellationToken ct)
    {
        var previous = await Store.AllocationsAsync(conn, tx, order.Id, ct);
        // Blocks that know their lot exclude that lot; a block that came from a refused shipment excludes every
        // allocated lot (conservative).
        var blocks = (await conn.QueryAsync<(Guid? LotId, string Status)>(new CommandDefinition("""
            SELECT lot_id, status FROM order_blocks WHERE order_id = @Id AND status IN ('OPEN', 'REJECTED')
            """, new { order.Id }, tx, cancellationToken: ct))).ToList();
        var excluded = blocks.Any(b => b.LotId is null)
            ? previous.Select(p => p.LotId).ToHashSet()
            : blocks.Select(b => b.LotId!.Value).ToHashSet();

        if (order.ReservationId is { } reservation)
            await stock.ReleaseReservationAsync(new ReleaseReservationRequest
            {
                Context = Context("release", order, actor, correlation), ReservationId = reservation.ToString(),
            }, headers: await token.HeadersAsync(ct), deadline: DateTime.UtcNow.Add(Deadline), cancellationToken: ct);

        var request = new ReserveStockRequest { Context = Context("reserve", order, actor, correlation), OrderId = order.Id.ToString(), OwnerId = order.OwnerId };
        foreach (var line in await Store.LinesAsync(conn, tx, order.Id, ct))
            request.Lines.Add(new ReserveLine { ProductSku = line.ProductSku, Quantity = line.Quantity });
        request.ExcludedLotIds.AddRange(excluded.Select(l => l.ToString()));
        var response = await stock.ReserveStockAsync(request, headers: await token.HeadersAsync(ct), deadline: DateTime.UtcNow.Add(Deadline), cancellationToken: ct);
        if (response.Result is not (ReserveResult.Reserved or ReserveResult.AlreadyReserved))
        {
            // The old reservation is gone: the order stays blocked, now for lack of stock, without allocation.
            await Store.ReplaceAllocationsAsync(conn, tx, order.Id, [], ct);
            await conn.ExecuteAsync(new CommandDefinition("""
                UPDATE orders SET block_code = 'INSUFFICIENT_STOCK', status_before_block = NULL, reservation_id = NULL,
                                  version = version + 1, updated_at = now()
                 WHERE id = @Id
                """, new { order.Id }, tx, cancellationToken: ct));
            await tx.CommitAsync(ct);
            return ActionOutcome.Conflict("sem outro saldo disponível para reatender o pedido; ele continua bloqueado");
        }
        var current = response.Allocations.Select(ToRow).ToList();
        await Store.ReplaceAllocationsAsync(conn, tx, order.Id, current, ct);
        await conn.ExecuteAsync(new CommandDefinition("DELETE FROM order_blocks WHERE order_id = @Id", new { order.Id }, tx, cancellationToken: ct));
        var now = DateTimeOffset.UtcNow;
        static AllocationData Data(AllocationRow a) => new(a.LotId.ToString(), a.LotNumber, a.PositionCode, a.Quantity);
        if (previous.Count > 0)
            await Outbox.EnqueueAsync(conn, tx, OrderEvents.Topic, CloudEvent.Create(
                OrderEvents.Reallocated, OrderEvents.Source, order.Id.ToString(), correlation,
                new OrderReallocatedData(order.Id.ToString(), order.Number, order.OwnerId, previous.Select(Data).ToList(),
                    current.Select(Data).ToList(), CloudEvent.Timestamp(now), actor), now), ct);
        await Store.ChangeStatusAsync(conn, tx, order, OrderStatus.Reserved, null, actor, correlation, null, ct,
            reservationId: Guid.Parse(response.ReservationId));
        return ActionOutcome.Done;
    }

    public static bool IsUnavailable(RpcException ex) =>
        ex.StatusCode is StatusCode.Unavailable or StatusCode.DeadlineExceeded or StatusCode.ResourceExhausted;
}
