using Confluent.Kafka;

namespace Torre.Messaging;

/// <summary>
/// Kafka client settings from environment variables. SASL and TLS are optional locally and required
/// on Azure Event Hubs (SASL PLAIN over TLS). No Kafka transactions, no idempotent producer
/// (Event Hubs compatibility): consumers deduplicate by event id.
/// </summary>
public sealed record KafkaSettings(string Brokers, string SaslMechanism, string SaslUsername, string SaslPassword, bool Tls)
{
    public static KafkaSettings FromEnv(Env env) => new(
        env.Required("KAFKA_BROKERS"),
        env.Optional("KAFKA_SASL_MECHANISM", "").ToUpperInvariant(),
        env.Optional("KAFKA_SASL_USERNAME", ""),
        env.Optional("KAFKA_SASL_PASSWORD", ""),
        env.Bool("KAFKA_TLS", false));

    private T Apply<T>(T config) where T : ClientConfig
    {
        config.BootstrapServers = Brokers;
        var sasl = SaslMechanism.Length > 0;
        config.SecurityProtocol = (Tls, sasl) switch
        {
            (false, false) => SecurityProtocol.Plaintext,
            (true, false) => SecurityProtocol.Ssl,
            (false, true) => SecurityProtocol.SaslPlaintext,
            (true, true) => SecurityProtocol.SaslSsl,
        };
        if (sasl)
        {
            config.SaslMechanism = SaslMechanism switch
            {
                "PLAIN" => Confluent.Kafka.SaslMechanism.Plain,
                "SCRAM-SHA-256" => Confluent.Kafka.SaslMechanism.ScramSha256,
                "SCRAM-SHA-512" => Confluent.Kafka.SaslMechanism.ScramSha512,
                _ => throw new InvalidOperationException($"KAFKA_SASL_MECHANISM desconhecido: {SaslMechanism}"),
            };
            config.SaslUsername = SaslUsername;
            config.SaslPassword = SaslPassword;
        }
        return config;
    }

    public ProducerConfig Producer(string clientId) => Apply(new ProducerConfig
    {
        ClientId = clientId,
        Acks = Acks.All,
        EnableIdempotence = false,
        MaxInFlight = 1,               // keeps per-partition order without the idempotent producer
        LingerMs = 5,
        MessageTimeoutMs = 15000,
        QueueBufferingMaxKbytes = 4096, // memory budget (docs/decisoes/0002)
        QueueBufferingMaxMessages = 10000,
    });

    public ConsumerConfig Consumer(string groupId, string clientId) => Apply(new ConsumerConfig
    {
        GroupId = groupId,
        ClientId = clientId,
        EnableAutoCommit = false,
        EnableAutoOffsetStore = false,
        AutoOffsetReset = AutoOffsetReset.Earliest,
        SessionTimeoutMs = 10000,
        MaxPollIntervalMs = 300000,
        FetchMaxBytes = 1048576,
        MaxPartitionFetchBytes = 262144,
        QueuedMaxMessagesKbytes = 2048, // memory budget
    });
}
