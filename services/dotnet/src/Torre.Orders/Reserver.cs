using Dapper;
using Grpc.Core;
using Npgsql;
using Torre.Messaging;

namespace Torre.Orders;

/// <summary>
/// Reserves stock for CREATED orders (seed and orders whose inline reservation failed because the inventory was
/// unreachable). Each order is locked while it is reserved, so the API and this loop never reserve twice.
/// </summary>
public sealed class Reserver(NpgsqlDataSource db, Workflow workflow, ILogger<Reserver> log) : BackgroundService
{
    private static readonly TimeSpan Interval = TimeSpan.FromSeconds(3);

    protected override async Task ExecuteAsync(CancellationToken ct)
    {
        while (!ct.IsCancellationRequested)
        {
            try
            {
                await RunOnceAsync(ct);
            }
            catch (OperationCanceledException) when (ct.IsCancellationRequested)
            {
                return;
            }
            catch (RpcException ex) when (Workflow.IsUnavailable(ex))
            {
                log.LogWarning("estoque indisponível para reservar ({Status}); nova tentativa em {Delay}", ex.StatusCode, Interval);
            }
            catch (Exception ex) when (IdempotentConsumer.IsTransient(ex))
            {
                log.LogWarning("banco indisponível para reservar ({Message})", ex.Message);
            }
            catch (Exception ex)
            {
                log.LogError(ex, "falha ao reservar pedidos");
            }
            await Task.Delay(Interval, ct).ContinueWith(_ => { }, CancellationToken.None);
        }
    }

    private async Task RunOnceAsync(CancellationToken ct)
    {
        List<Guid> pending;
        await using (var conn = await db.OpenConnectionAsync(ct))
            pending = (await conn.QueryAsync<Guid>(new CommandDefinition(
                "SELECT id FROM orders WHERE status = 'CREATED' ORDER BY created_at, number LIMIT 50", cancellationToken: ct))).ToList();
        foreach (var id in pending)
        {
            var outcome = await workflow.ReserveAsync(id, Actor.Orders, ct);
            if (outcome.Error is not null && outcome.StatusCode != 409)
                log.LogWarning("reserva do pedido {Id}: {Error}", id, outcome.Error);
        }
    }
}
