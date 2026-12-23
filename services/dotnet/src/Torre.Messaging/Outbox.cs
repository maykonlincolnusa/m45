using Confluent.Kafka;
using Dapper;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using Npgsql;

namespace Torre.Messaging;

public static class Outbox
{
    /// <summary>Writes an event in the caller's transaction: same transaction as the data it describes.</summary>
    public static Task EnqueueAsync(NpgsqlConnection conn, NpgsqlTransaction tx, string topic, CloudEvent ev, CancellationToken ct) =>
        conn.ExecuteAsync(new CommandDefinition(
            "INSERT INTO outbox (topic, message_key, payload) VALUES (@topic, @key, @payload::jsonb)",
            new { topic, key = ev.Subject, payload = ev.ToJson() }, tx, cancellationToken: ct));
}

/// <summary>
/// Sends pending outbox rows in sequence order, at least once: a row is marked published only after the
/// broker acknowledged it. An advisory lock keeps a single publisher across replicas (per-key order).
/// </summary>
public sealed class OutboxPublisher : BackgroundService
{
    private readonly NpgsqlDataSource _db;
    private readonly IProducer<string, string> _producer;
    private readonly ILogger<OutboxPublisher> _log;
    private readonly long _lockKey;
    private long _lastOkTicks;

    public OutboxPublisher(NpgsqlDataSource db, KafkaSettings kafka, string clientId, long lockKey, ILogger<OutboxPublisher> log)
    {
        _db = db;
        _log = log;
        _lockKey = lockKey;
        _producer = new ProducerBuilder<string, string>(kafka.Producer(clientId)).Build();
    }

    public bool Healthy(TimeSpan maxAge) =>
        _lastOkTicks != 0 && DateTime.UtcNow.Ticks - Interlocked.Read(ref _lastOkTicks) < maxAge.Ticks;

    protected override async Task ExecuteAsync(CancellationToken stoppingToken)
    {
        var backoff = TimeSpan.FromMilliseconds(250);
        var lastCleanup = DateTime.UtcNow;
        while (!stoppingToken.IsCancellationRequested)
        {
            try
            {
                int sent;
                do { sent = await PublishOnceAsync(stoppingToken); } while (sent == 200);
                backoff = TimeSpan.FromMilliseconds(250);
                if (DateTime.UtcNow - lastCleanup > TimeSpan.FromMinutes(1))
                {
                    await using var conn = await _db.OpenConnectionAsync(stoppingToken);
                    await conn.ExecuteAsync("DELETE FROM outbox WHERE published_at < now() - interval '1 hour'");
                    lastCleanup = DateTime.UtcNow;
                }
                await Task.Delay(TimeSpan.FromMilliseconds(250), stoppingToken);
            }
            catch (OperationCanceledException) when (stoppingToken.IsCancellationRequested)
            {
                break;
            }
            catch (Exception ex)
            {
                _log.LogWarning(ex, "outbox: envio falhou; nova tentativa em {Backoff}", backoff);
                try { await Task.Delay(backoff, stoppingToken); } catch (OperationCanceledException) { break; }
                backoff = TimeSpan.FromTicks(Math.Min(backoff.Ticks * 2, TimeSpan.FromSeconds(10).Ticks));
            }
        }
        // SIGTERM: one last attempt to drain; whatever is left stays in the table for the next start.
        using var drain = new CancellationTokenSource(TimeSpan.FromSeconds(5));
        try
        {
            while (await PublishOnceAsync(drain.Token) > 0) { }
        }
        catch (Exception ex)
        {
            _log.LogWarning("outbox: pendências ficam para a próxima subida ({Error})", ex.Message);
        }
        _producer.Flush(TimeSpan.FromSeconds(2));
        _producer.Dispose();
    }

    private async Task<int> PublishOnceAsync(CancellationToken ct)
    {
        await using var conn = await _db.OpenConnectionAsync(ct);
        await using var tx = await conn.BeginTransactionAsync(ct);
        var locked = await conn.ExecuteScalarAsync<bool>(
            new CommandDefinition("SELECT pg_try_advisory_xact_lock(@k)", new { k = _lockKey }, tx, cancellationToken: ct));
        if (!locked) return 0;
        var rows = (await conn.QueryAsync<(long Seq, string Topic, string Key, string Payload)>(new CommandDefinition(
            "SELECT seq, topic, message_key, payload::text FROM outbox WHERE published_at IS NULL ORDER BY seq LIMIT 200",
            transaction: tx, cancellationToken: ct))).ToList();
        if (rows.Count == 0)
        {
            await PingAsync();
            return 0;
        }
        foreach (var row in rows)
        {
            await _producer.ProduceAsync(row.Topic, new Message<string, string> { Key = row.Key, Value = row.Payload }, ct);
        }
        Interlocked.Exchange(ref _lastOkTicks, DateTime.UtcNow.Ticks);
        await conn.ExecuteAsync(new CommandDefinition(
            "UPDATE outbox SET published_at = now() WHERE seq = ANY(@seqs)",
            new { seqs = rows.Select(r => r.Seq).ToArray() }, tx, cancellationToken: ct));
        await tx.CommitAsync(ct);
        return rows.Count;
    }

    private Task PingAsync()
    {
        if (Healthy(TimeSpan.FromSeconds(5))) return Task.CompletedTask;
        // Metadata request: proves the broker answers when there is nothing to send.
        using var admin = new DependentAdminClientBuilder(_producer.Handle).Build();
        admin.GetMetadata(TimeSpan.FromSeconds(3));
        Interlocked.Exchange(ref _lastOkTicks, DateTime.UtcNow.Ticks);
        return Task.CompletedTask;
    }
}
