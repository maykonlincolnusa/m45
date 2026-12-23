using System.Globalization;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace Torre.Messaging;

/// <summary>CloudEvents 1.0 structured-mode JSON (contracts/events/envelope.v1.schema.json).</summary>
public sealed record CloudEvent
{
    [JsonPropertyName("specversion")] public string SpecVersion { get; init; } = "1.0";
    [JsonPropertyName("id")] public required string Id { get; init; }
    [JsonPropertyName("type")] public required string Type { get; init; }
    [JsonPropertyName("source")] public required string Source { get; init; }
    [JsonPropertyName("time")] public required string Time { get; init; }
    [JsonPropertyName("subject")] public required string Subject { get; init; }
    [JsonPropertyName("correlationid")] public required string CorrelationId { get; init; }

    [JsonPropertyName("causationid")]
    [JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)]
    public string? CausationId { get; init; }

    [JsonPropertyName("datacontenttype")] public string DataContentType { get; init; } = "application/json";
    [JsonPropertyName("data")] public required JsonElement Data { get; init; }

    public static CloudEvent Create(string type, string source, string subject, string correlationId, object data,
        DateTimeOffset at, string? causationId = null) => new()
    {
        Id = Guid.NewGuid().ToString(),
        Type = type,
        Source = source,
        Time = Timestamp(at),
        Subject = subject,
        CorrelationId = correlationId,
        CausationId = causationId,
        Data = JsonSerializer.SerializeToElement(data, JsonFormats.Data),
    };

    public string ToJson() => JsonSerializer.Serialize(this, JsonFormats.Envelope);

    /// <summary>UTC, millisecond precision, Z suffix (common.v1 timestamp).</summary>
    public static string Timestamp(DateTimeOffset at) =>
        at.UtcDateTime.ToString("yyyy-MM-dd'T'HH:mm:ss.fff'Z'", CultureInfo.InvariantCulture);
}

public static class JsonFormats
{
    /// <summary>Event data: camelCase, nulls written (the contracts require some nullable fields).</summary>
    public static readonly JsonSerializerOptions Data = new(JsonSerializerDefaults.Web)
    {
        DefaultIgnoreCondition = JsonIgnoreCondition.Never,
        Converters = { new JsonStringEnumConverter() },
    };

    public static readonly JsonSerializerOptions Envelope = new(JsonSerializerDefaults.Web);
}
