using System.Net.Sockets;
using System.Text.Json;
using Confluent.Kafka;
using Dapper;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using Npgsql;

namespace Torre.Messaging;

public sealed record ConsumedEvent(CloudEvent Envelope, string Topic, int Partition, long Offset, string? Key);

/// <summary>Handles one event inside the consumer's transaction (same transaction as the idempotency mark).</summary>
public delegate Task EventHandlerAsync(ConsumedEvent ev, NpgsqlConnection conn, NpgsqlTransaction tx, CancellationToken ct);

/// <summary>
/// Kafka consumer with: contract validation, idempotency (processed_events, same transaction as the effect),
/// retries with growing backoff, dead letter to dlq.v1 (through the outbox) and offset commit only after
/// the effect is committed. Transient failures (database down, lock timeout) retry without limit: a valid
/// message is never dead-lettered because a dependency was briefly unavailable.
/// </summary>
public sealed class IdempotentConsumer : BackgroundService
{
    private readonly string _group;
    private readonly string _source;
    private readonly IReadOnlyList<string> _topics;
    private readonly IReadOnlyDictionary<string, EventHandlerAsync> _handlers;
    private readonly NpgsqlDataSource _db;
    private readonly KafkaSettings _kafka;
    private readonly ContractValidator _contracts;
    private readonly ILogger _log;
    private readonly int _maxAttempts;
    private readonly TimeSpan _firstBackoff;
    private long _lastPollTicks;

    public IdempotentConsumer(string groupId, string source, IReadOnlyList<string> topics,
        IReadOnlyDictionary<string, EventHandlerAsync> handlers, NpgsqlDataSource db, KafkaSettings kafka,
        ContractValidator contracts, ILogger log, int maxAttempts = 5, TimeSpan? firstBackoff = null)
    {
        _group = groupId;
        _source = source;
        _topics = topics;
        _handlers = handlers;
        _db = db;
        _kafka = kafka;
        _contracts = contracts;
        _log = log;
        _maxAttempts = maxAttempts;
        _firstBackoff = firstBackoff ?? TimeSpan.FromMilliseconds(500);
    }

    public bool Healthy(TimeSpan maxAge) =>
        _lastPollTicks != 0 && DateTime.UtcNow.Ticks - Interlocked.Read(ref _lastPollTicks) < maxAge.Ticks;

    protected override Task ExecuteAsync(CancellationToken stoppingToken) =>
        Task.Factory.StartNew(() => RunAsync(stoppingToken), stoppingToken, TaskCreationOptions.LongRunning,
            TaskScheduler.Default).Unwrap();

    private async Task RunAsync(CancellationToken ct)
    {
        using var consumer = new ConsumerBuilder<string?, byte[]>(_kafka.Consumer(_group, _group))
            .SetKeyDeserializer(Deserializers.Utf8!)
            .SetValueDeserializer(Deserializers.ByteArray)
            .SetErrorHandler((_, e) => _log.LogWarning("kafka: {Reason}", e.Reason))
            .Build();
        consumer.Subscribe(_topics);
        try
        {
            while (!ct.IsCancellationRequested)
            {
                ConsumeResult<string?, byte[]>? cr;
                try
                {
                    cr = consumer.Consume(TimeSpan.FromSeconds(1));
                }
                catch (ConsumeException ex)
                {
                    _log.LogWarning("kafka: falha ao consumir ({Reason})", ex.Error.Reason);
                    await Task.Delay(1000, ct);
                    continue;
                }
                Interlocked.Exchange(ref _lastPollTicks, DateTime.UtcNow.Ticks);
                if (cr is null || cr.IsPartitionEOF) continue;
                await ProcessAsync(cr, ct); // throws on shutdown: the offset is not committed, the message comes back
                try
                {
                    consumer.StoreOffset(cr);
                    consumer.Commit();
                }
                catch (KafkaException ex)
                {
                    // After a pause (broker unreachable, group rebalanced) the commit can be refused, e.g. "Unknown
                    // member". The message may come back, and processing is idempotent, so the consumer goes on
                    // instead of stopping the whole service.
                    _log.LogWarning("kafka: offset não confirmado ({Reason}); a mensagem pode voltar e será ignorada como repetida",
                        ex.Error.Reason);
                }
            }
        }
        catch (OperationCanceledException) when (ct.IsCancellationRequested)
        {
        }
        finally
        {
            consumer.Close(); // leaves the group cleanly: partitions move without waiting for the session timeout
        }
    }

    private async Task ProcessAsync(ConsumeResult<string?, byte[]> cr, CancellationToken ct)
    {
        var payload = cr.Message.Value ?? Array.Empty<byte>();
        string? type;
        try
        {
            using var doc = JsonDocument.Parse(payload);
            type = doc.RootElement.ValueKind == JsonValueKind.Object &&
                   doc.RootElement.TryGetProperty("type", out var t) && t.ValueKind == JsonValueKind.String
                ? t.GetString()
                : null;
        }
        catch (JsonException ex)
        {
            await DeadLetterAsync(cr, "POISON", "JSON inválido: " + ex.Message, 1, DateTimeOffset.UtcNow, null, ct);
            return;
        }
        if (type is null || !_handlers.TryGetValue(type, out var handler)) return; // not for this service

        var problems = _contracts.Validate(payload);
        if (problems.Count > 0)
        {
            await DeadLetterAsync(cr, "SCHEMA_INVALID", string.Join("; ", problems), 1, DateTimeOffset.UtcNow, null, ct);
            return;
        }
        var ev = JsonSerializer.Deserialize<CloudEvent>(payload, JsonFormats.Envelope)!;
        var consumed = new ConsumedEvent(ev, cr.Topic, cr.Partition.Value, cr.Offset.Value, cr.Message.Key);
        var firstFailedAt = DateTimeOffset.UtcNow;
        var attempts = 0;
        var transientBackoff = _firstBackoff;
        while (true)
        {
            try
            {
                await using var conn = await _db.OpenConnectionAsync(ct);
                await using var tx = await conn.BeginTransactionAsync(ct);
                var fresh = await conn.ExecuteAsync(new CommandDefinition(
                    """
                    INSERT INTO processed_events (consumer, event_id, event_type, topic, kafka_partition, kafka_offset)
                    VALUES (@consumer, @id::uuid, @type, @topic, @partition, @offset) ON CONFLICT DO NOTHING
                    """,
                    new { consumer = _group, id = ev.Id, type = ev.Type, topic = cr.Topic, partition = cr.Partition.Value, offset = cr.Offset.Value },
                    tx, cancellationToken: ct));
                if (fresh == 1)
                    await handler(consumed, conn, tx, ct);
                else
                    _log.LogInformation("evento repetido ignorado: {Type} {Id}", ev.Type, ev.Id);
                await tx.CommitAsync(ct);
                return;
            }
            catch (OperationCanceledException) when (ct.IsCancellationRequested)
            {
                throw;
            }
            catch (Exception ex) when (IsTransient(ex))
            {
                _log.LogWarning("falha temporária ao tratar {Type} {Id}: {Error}; nova tentativa em {Delay}",
                    ev.Type, ev.Id, ex.Message, transientBackoff);
                await Task.Delay(transientBackoff, ct);
                transientBackoff = TimeSpan.FromTicks(Math.Min(transientBackoff.Ticks * 2, TimeSpan.FromSeconds(15).Ticks));
            }
            catch (Exception ex)
            {
                attempts++;
                if (attempts >= _maxAttempts)
                {
                    _log.LogError(ex, "{Type} {Id} falhou {Attempts} vezes: vai para a DLQ", ev.Type, ev.Id, attempts);
                    await DeadLetterAsync(cr, "PROCESSING_FAILED", ex.Message, attempts, firstFailedAt, ev.CorrelationId, ct);
                    return;
                }
                var delay = TimeSpan.FromTicks(_firstBackoff.Ticks * (1L << (attempts - 1)));
                _log.LogWarning("{Type} {Id} falhou (tentativa {Attempt}): {Error}; nova tentativa em {Delay}",
                    ev.Type, ev.Id, attempts, ex.Message, delay);
                await Task.Delay(delay, ct);
            }
        }
    }

    private async Task DeadLetterAsync(ConsumeResult<string?, byte[]> cr, string kind, string message, int attempts,
        DateTimeOffset firstFailedAt, string? correlationId, CancellationToken ct)
    {
        var data = new
        {
            originalTopic = cr.Topic,
            partition = cr.Partition.Value,
            offset = cr.Offset.Value,
            key = cr.Message.Key is { Length: <= 256 } k ? k : null,
            consumerGroup = _group,
            attempts,
            firstFailedAt = CloudEvent.Timestamp(firstFailedAt),
            failedAt = CloudEvent.Timestamp(DateTimeOffset.UtcNow),
            error = new { kind, message = message.Length > 2000 ? message[..2000] : message },
            payloadBase64 = Convert.ToBase64String(cr.Message.Value ?? Array.Empty<byte>()),
        };
        var ev = CloudEvent.Create("torre.dlq.message.v1", _source, cr.Topic,
            Guid.TryParse(correlationId, out _) ? correlationId! : Guid.NewGuid().ToString(), data, DateTimeOffset.UtcNow);
        var backoff = TimeSpan.FromSeconds(1);
        while (true)
        {
            try
            {
                await using var conn = await _db.OpenConnectionAsync(ct);
                await using var tx = await conn.BeginTransactionAsync(ct);
                await Outbox.EnqueueAsync(conn, tx, "dlq.v1", ev, ct);
                await tx.CommitAsync(ct);
                _log.LogWarning("mensagem enviada para dlq.v1: {Kind} {Topic}/{Partition}@{Offset}: {Message}",
                    kind, cr.Topic, cr.Partition.Value, cr.Offset.Value, data.error.message);
                return;
            }
            catch (Exception ex) when (!ct.IsCancellationRequested)
            {
                _log.LogWarning("DLQ: banco indisponível ({Error}); nova tentativa", ex.Message);
                await Task.Delay(backoff, ct);
                backoff = TimeSpan.FromTicks(Math.Min(backoff.Ticks * 2, TimeSpan.FromSeconds(15).Ticks));
            }
        }
    }

    /// <summary>Failures that go away by themselves: database unreachable, lock timeout, deadlock, serialization.</summary>
    public static bool IsTransient(Exception ex) => ex switch
    {
        PostgresException pg => pg.SqlState is "40001" or "40P01" or "55P03" or "57P01" or "57P03" or "53300",
        NpgsqlException npg => npg.IsTransient,
        TimeoutException or SocketException => true,
        _ => ex.InnerException is not null && IsTransient(ex.InnerException),
    };
}
