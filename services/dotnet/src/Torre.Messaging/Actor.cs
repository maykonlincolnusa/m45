namespace Torre.Messaging;

/// <summary>Who did it: an authenticated person or a service (common.v1 actor).</summary>
public sealed record Actor(string Kind, string Id, string Name)
{
    public static readonly Actor Seed = new("system", "seed", "Carga inicial do galpão fictício");
    public static readonly Actor Inventory = new("system", "inventory", "Serviço de estoque");
    public static readonly Actor Orders = new("system", "orders", "Serviço de pedidos");

    /// <summary>requested_by from gRPC: "user:&lt;id&gt;:&lt;name&gt;" for a person, otherwise a service name.</summary>
    public static Actor FromRequestedBy(string? requestedBy)
    {
        if (string.IsNullOrWhiteSpace(requestedBy)) return new("system", "unknown", "Origem não informada");
        var parts = requestedBy.Split(':', 3);
        if (parts.Length == 3 && parts[0] == "user" && parts[1].Length > 0 && parts[2].Length > 0)
            return new("user", Trim(parts[1], 64), Trim(parts[2], 128));
        return new("system", Trim(requestedBy, 64), Trim(requestedBy, 128));
    }

    private static string Trim(string s, int max) => s.Length <= max ? s : s[..max];
}
