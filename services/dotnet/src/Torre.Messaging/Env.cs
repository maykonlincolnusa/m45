namespace Torre.Messaging;

/// <summary>Configuration only from environment variables (Azure requirement); reports every problem at once.</summary>
public sealed class Env
{
    private readonly List<string> _problems = new();

    public string Required(string key)
    {
        var value = Environment.GetEnvironmentVariable(key)?.Trim();
        if (string.IsNullOrEmpty(value))
        {
            _problems.Add(key);
            return "";
        }
        return value;
    }

    public string Optional(string key, string fallback)
    {
        var value = Environment.GetEnvironmentVariable(key)?.Trim();
        return string.IsNullOrEmpty(value) ? fallback : value;
    }

    public bool Bool(string key, bool fallback)
    {
        var value = Environment.GetEnvironmentVariable(key)?.Trim();
        if (string.IsNullOrEmpty(value)) return fallback;
        if (bool.TryParse(value, out var parsed)) return parsed;
        _problems.Add($"{key} (booleano inválido)");
        return fallback;
    }

    public int Int(string key, int fallback, int min, int max)
    {
        var value = Environment.GetEnvironmentVariable(key)?.Trim();
        if (string.IsNullOrEmpty(value)) return fallback;
        if (int.TryParse(value, out var parsed) && parsed >= min && parsed <= max) return parsed;
        _problems.Add($"{key} (inteiro entre {min} e {max})");
        return fallback;
    }

    public void ThrowIfInvalid()
    {
        if (_problems.Count > 0)
            throw new InvalidOperationException("configuração ausente ou inválida: " + string.Join(", ", _problems));
    }
}
