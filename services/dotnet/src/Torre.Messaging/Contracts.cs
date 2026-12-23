using System.Text.Json;
using Json.Schema;

namespace Torre.Messaging;

/// <summary>
/// Validates a CloudEvent against contracts/events: the envelope schema, then the data schema the
/// catalog assigns to the event type. Unknown types are invalid. Returns the problems (empty = valid).
/// </summary>
public sealed class ContractValidator
{
    private const string BaseUri = "https://torre.example/contracts/events/";
    private readonly JsonSchema _envelope;
    private readonly IReadOnlyDictionary<string, JsonSchema> _dataByType;
    private readonly EvaluationOptions _options;

    private ContractValidator(JsonSchema envelope, IReadOnlyDictionary<string, JsonSchema> dataByType, EvaluationOptions options)
    {
        _envelope = envelope;
        _dataByType = dataByType;
        _options = options;
    }

    public IReadOnlyCollection<string> KnownTypes => _dataByType.Keys.ToList();

    public static ContractValidator Load(string directory)
    {
        var registry = new SchemaRegistry();
        var build = new BuildOptions { SchemaRegistry = registry };
        foreach (var file in Directory.GetFiles(directory, "*.schema.json"))
            registry.Register(JsonSchema.FromText(File.ReadAllText(file), build));

        var envelope = JsonSchema.FromText($$"""{ "$ref": "{{BaseUri}}envelope.v1.schema.json" }""", build);
        using var catalog = JsonDocument.Parse(File.ReadAllText(Path.Combine(directory, "catalog.v1.json")));
        var byType = new Dictionary<string, JsonSchema>(StringComparer.Ordinal);
        foreach (var entry in catalog.RootElement.GetProperty("types").EnumerateArray())
        {
            var type = entry.GetProperty("type").GetString()!;
            var schemaRef = entry.GetProperty("schema").GetString()!;
            byType[type] = JsonSchema.FromText($$"""{ "$ref": "{{BaseUri}}{{schemaRef}}" }""", build);
        }
        if (byType.Count == 0) throw new InvalidOperationException("catálogo de eventos vazio");
        var options = new EvaluationOptions { OutputFormat = OutputFormat.List };
        return new ContractValidator(envelope, byType, options);
    }

    public IReadOnlyList<string> Validate(ReadOnlySpan<byte> payload)
    {
        JsonElement root;
        try
        {
            using var doc = JsonDocument.Parse(payload.ToArray());
            root = doc.RootElement.Clone();
        }
        catch (JsonException ex)
        {
            return ["JSON inválido: " + ex.Message];
        }
        if (root.ValueKind != JsonValueKind.Object) return ["o evento precisa ser um objeto JSON"];

        var problems = new List<string>();
        Collect(_envelope.Evaluate(root, _options), "envelope", problems);
        var type = root.TryGetProperty("type", out var t) && t.ValueKind == JsonValueKind.String ? t.GetString()! : "";
        if (!_dataByType.TryGetValue(type, out var dataSchema))
        {
            problems.Add($"tipo de evento desconhecido: '{type}'");
            return problems;
        }
        if (!root.TryGetProperty("data", out var data)) return problems; // the envelope already reported it
        Collect(dataSchema.Evaluate(data, _options), "data", problems);
        return problems;
    }

    private static void Collect(EvaluationResults results, string part, List<string> problems)
    {
        if (results.IsValid) return;
        var before = problems.Count;
        foreach (var detail in results.Details ?? [])
        {
            if (detail.Errors is null) continue;
            foreach (var (keyword, message) in detail.Errors)
                problems.Add($"{part}{detail.InstanceLocation}: {keyword}: {message}");
        }
        if (problems.Count == before) problems.Add($"{part}: inválido");
    }
}
