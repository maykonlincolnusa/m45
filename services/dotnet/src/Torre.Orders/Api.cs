using System.Security.Claims;
using System.Text.Json;
using System.Text.RegularExpressions;
using Dapper;
using Grpc.Core;
using Npgsql;
using Torre.Messaging;

namespace Torre.Orders;

/// <summary>
/// Internal HTTP API (backend network). Reads are for the BFF. Creating orders and every operator action
/// require the user's own OIDC token with the operator or manager role, checked here.
/// </summary>
public static partial class Api
{
    public sealed record DestinationIn(string? City, string? State, int? IbgeCode);
    public sealed record LineIn(string? ProductSku, int? Quantity);
    public sealed record CreateOrderRequest(string? OwnerId, string? DockCode, DestinationIn? Destination, List<LineIn>? Lines);

    [GeneratedRegex("^DEP-[A-Z0-9]{2,16}$")] private static partial Regex OwnerPattern();
    [GeneratedRegex("^DOCA-[0-9]{2}$")] private static partial Regex DockPattern();
    [GeneratedRegex("^[A-Z0-9-]{3,24}$")] private static partial Regex SkuPattern();
    [GeneratedRegex("^[A-Z]{2}$")] private static partial Regex StatePattern();

    private sealed record ListRow(Guid Id, string Number, string OwnerId, string Status, string? StatusBeforeBlock,
        string? BlockCode, string? DockCode, string Destination, int Version, DateTime CreatedAt, DateTime UpdatedAt,
        DateTime? ShippedAt, int Units, string? Positions);

    private const string ListSelect = """
        SELECT o.id AS Id, o.number AS Number, o.owner_id AS OwnerId, o.status AS Status,
               o.status_before_block AS StatusBeforeBlock, o.block_code AS BlockCode, o.dock_code AS DockCode,
               o.destination::text AS Destination, o.version AS Version, o.created_at AS CreatedAt,
               o.updated_at AS UpdatedAt, o.shipped_at AS ShippedAt,
               (SELECT coalesce(sum(quantity), 0)::int FROM order_lines l WHERE l.order_id = o.id) AS Units,
               (SELECT string_agg(DISTINCT position_code, ',' ORDER BY position_code) FROM order_allocations a WHERE a.order_id = o.id) AS Positions
          FROM orders o
        """;

    private static string? Ts(DateTime? t) =>
        t is null ? null : CloudEvent.Timestamp(new DateTimeOffset(DateTime.SpecifyKind(t.Value, DateTimeKind.Utc)));

    private static object View(ListRow o) => new
    {
        orderId = o.Id, orderNumber = o.Number, ownerId = o.OwnerId, status = o.Status,
        statusBeforeBlock = o.StatusBeforeBlock, blockCode = o.BlockCode, dockCode = o.DockCode,
        destination = JsonDocument.Parse(o.Destination).RootElement, version = o.Version, units = o.Units,
        positions = o.Positions?.Split(',') ?? [],
        createdAt = Ts(o.CreatedAt), updatedAt = Ts(o.UpdatedAt), shippedAt = Ts(o.ShippedAt),
        actions = OrderFlow.Actions.Where(a => OrderFlow.Target(a, o.Status) is not null),
    };

    public static Actor? ActorOf(ClaimsPrincipal user)
    {
        var id = user.FindFirst("sub")?.Value;
        var name = user.FindFirst("preferred_username")?.Value ?? user.FindFirst("name")?.Value;
        if (string.IsNullOrEmpty(id) || string.IsNullOrEmpty(name)) return null;
        return new Actor("user", id.Length <= 64 ? id : id[..64], name.Length <= 128 ? name : name[..128]);
    }

    /// <summary>Validates a new order; returns the problems (empty when valid).</summary>
    public static List<string> Validate(CreateOrderRequest? body)
    {
        var problems = new List<string>();
        if (body is null) return ["corpo da requisição ausente"];
        if (body.OwnerId is null || !OwnerPattern().IsMatch(body.OwnerId)) problems.Add("ownerId inválido (DEP-XXXX)");
        if (body.DockCode is null || !DockPattern().IsMatch(body.DockCode)) problems.Add("dockCode inválido (DOCA-01)");
        var d = body.Destination;
        if (d is null) problems.Add("destination obrigatório");
        else
        {
            if (string.IsNullOrWhiteSpace(d.City) || d.City.Trim().Length > 80 || d.City.Any(char.IsControl))
                problems.Add("destination.city de 1 a 80 caracteres, sem caractere de controle");
            if (d.State is null || !StatePattern().IsMatch(d.State)) problems.Add("destination.state com 2 letras maiúsculas");
            if (d.IbgeCode is null or < 1000000 or > 9999999) problems.Add("destination.ibgeCode com 7 dígitos");
        }
        if (body.Lines is null || body.Lines.Count is 0 or > 20) problems.Add("lines com 1 a 20 itens");
        else
        {
            foreach (var (l, i) in body.Lines.Select((l, i) => (l, i)))
            {
                if (l.ProductSku is null || !SkuPattern().IsMatch(l.ProductSku)) problems.Add($"lines[{i}].productSku inválido");
                if (l.Quantity is null or < 1 or > 100000) problems.Add($"lines[{i}].quantity de 1 a 100000");
            }
            if (body.Lines.Select(l => l.ProductSku).Distinct().Count() != body.Lines.Count) problems.Add("lines com productSku repetido");
        }
        return problems;
    }

    private static IResult FromRpc(RpcException ex) => ex.StatusCode switch
    {
        StatusCode.InvalidArgument => Results.BadRequest(new { error = "o estoque recusou a requisição: " + ex.Status.Detail }),
        _ when Workflow.IsUnavailable(ex) => Results.Json(new { error = "estoque indisponível; tente de novo" }, statusCode: 503),
        _ => Results.Json(new { error = "falha na chamada ao estoque" }, statusCode: 502),
    };

    private static IResult FromOutcome(ActionOutcome outcome, object? body = null) =>
        outcome.Error is null ? Results.Json(body ?? new { ok = true }) : Results.Json(new { error = outcome.Error }, statusCode: outcome.StatusCode);

    public static void Map(WebApplication app, NpgsqlDataSource db)
    {
        async Task<object?> DetailAsync(Guid id, CancellationToken ct)
        {
            await using var conn = await db.OpenConnectionAsync(ct);
            var row = await conn.QuerySingleOrDefaultAsync<ListRow>(new CommandDefinition(ListSelect + " WHERE o.id = @id", new { id }, cancellationToken: ct));
            if (row is null) return null;
            var lines = await Store.LinesAsync(conn, null, id, ct);
            var allocations = await Store.AllocationsAsync(conn, null, id, ct);
            var blocks = await conn.QueryAsync(new CommandDefinition("""
                SELECT hold_id AS "holdId", excursion_id AS "excursionId", lot_id AS "lotId", position_code AS "positionCode", status
                  FROM order_blocks WHERE order_id = @id ORDER BY created_at, hold_id
                """, new { id }, cancellationToken: ct));
            var history = await conn.QueryAsync(new CommandDefinition("""
                SELECT from_status AS "from", to_status AS "to", reason::text AS "reason", actor_kind AS "actorKind",
                       actor_name AS "actorName", to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "at"
                  FROM order_events WHERE order_id = @id ORDER BY id
                """, new { id }, cancellationToken: ct));
            return new
            {
                order = View(row),
                lines = lines.Select(l => new { productSku = l.ProductSku, quantity = l.Quantity }),
                allocations = allocations.Select(a => new
                {
                    lotId = a.LotId, lotNumber = a.LotNumber, positionCode = a.PositionCode, quantity = a.Quantity,
                    expiresOn = a.ExpiresOn.ToString("yyyy-MM-dd"),
                }),
                blocks,
                history,
            };
        }

        // status=OPEN is every order that is still in the warehouse, whatever its step.
        app.MapGet("/orders", async (string? status, string? lotId, CancellationToken ct) =>
        {
            if (status is not null && status is not (OrderStatus.Created or OrderStatus.Reserved or OrderStatus.Picking or OrderStatus.Ready
                    or OrderStatus.Shipped or OrderStatus.Blocked or OrderStatus.Cancelled or "OPEN"))
                return Results.BadRequest(new { error = "status inválido" });
            if (lotId is not null && !Guid.TryParse(lotId, out _)) return Results.BadRequest(new { error = "lotId inválido" });
            await using var conn = await db.OpenConnectionAsync(ct);
            var rows = await conn.QueryAsync<ListRow>(new CommandDefinition(ListSelect + """
                 WHERE (@Status::text IS NULL OR o.status = @Status OR (@Status = 'OPEN' AND o.status NOT IN ('SHIPPED', 'CANCELLED')))
                   AND (@Lot::uuid IS NULL OR EXISTS (SELECT 1 FROM order_allocations a WHERE a.order_id = o.id AND a.lot_id = @Lot::uuid))
                 ORDER BY o.updated_at DESC, o.number LIMIT 500
                """, new { Status = status, Lot = lotId }, cancellationToken: ct));
            return Results.Json(new { orders = rows.Select(View) });
        }).RequireAuthorization("people-or-tv");

        app.MapGet("/orders/{id:guid}", async (Guid id, CancellationToken ct) =>
            await DetailAsync(id, ct) is { } detail ? Results.Json(detail) : Results.NotFound(new { error = "pedido não encontrado" }));

        app.MapPost("/orders", async (CreateOrderRequest? body, ClaimsPrincipal user, Workflow workflow, CancellationToken ct) =>
        {
            var problems = Validate(body);
            if (problems.Count > 0) return Results.BadRequest(new { error = "pedido inválido", problems });
            var actor = ActorOf(user);
            if (actor is null) return Results.Unauthorized();
            var id = Guid.NewGuid();
            await using (var conn = await db.OpenConnectionAsync(ct))
            await using (var tx = await conn.BeginTransactionAsync(ct))
            {
                var number = "PED-" + await conn.ExecuteScalarAsync<long>(new CommandDefinition("SELECT nextval('order_number_seq')", transaction: tx, cancellationToken: ct));
                var destination = JsonSerializer.Serialize(new { city = body!.Destination!.City!.Trim(), state = body.Destination.State, ibgeCode = body.Destination.IbgeCode });
                await conn.ExecuteAsync(new CommandDefinition("""
                    INSERT INTO orders (id, number, owner_id, destination, dock_code, status)
                    VALUES (@id, @number, @OwnerId, @destination::jsonb, @DockCode, 'CREATED')
                    """, new { id, number, body.OwnerId, destination, body.DockCode }, tx, cancellationToken: ct));
                foreach (var l in body.Lines!)
                    await conn.ExecuteAsync(new CommandDefinition(
                        "INSERT INTO order_lines (order_id, product_sku, quantity) VALUES (@id, @ProductSku, @Quantity)",
                        new { id, l.ProductSku, l.Quantity }, tx, cancellationToken: ct));
                await Store.CreatedEventAsync(conn, tx, new OrderRow(id, number, body.OwnerId!, body.DockCode, OrderStatus.Created, null, null, null, 1), actor, ct);
                await tx.CommitAsync(ct);
            }
            // The order exists from here on. If the inventory is unreachable, the reserver retries later.
            try
            {
                await workflow.ReserveAsync(id, actor, ct);
            }
            catch (RpcException ex) when (Workflow.IsUnavailable(ex))
            {
            }
            return Results.Json(await DetailAsync(id, ct), statusCode: 201);
        }).RequireAuthorization("operations");

        app.MapPost("/orders/{id:guid}/{action}", async (Guid id, string action, ClaimsPrincipal user, Workflow workflow, CancellationToken ct) =>
        {
            if (!OrderFlow.Actions.Contains(action)) return Results.NotFound(new { error = "ação inexistente" });
            var actor = ActorOf(user);
            if (actor is null) return Results.Unauthorized();
            try
            {
                var outcome = await workflow.ActAsync(id, action, actor, ct);
                return FromOutcome(outcome, outcome.Error is null ? await DetailAsync(id, ct) : null);
            }
            catch (RpcException ex)
            {
                return FromRpc(ex);
            }
        }).RequireAuthorization("operations");
    }
}
