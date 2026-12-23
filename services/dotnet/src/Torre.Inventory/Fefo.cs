namespace Torre.Inventory;

/// <summary>Stock that can be reserved: no quarantine or rejection hold, not expired, of the owner.</summary>
public sealed record Candidate(Guid LotId, string LotNumber, string PositionCode, DateOnly ExpiresOn,
    string Zone, string Aisle, int Bay, int Level, int Available);

public sealed record Allocation(Guid LotId, string LotNumber, string PositionCode, DateOnly ExpiresOn, int Quantity);

public static class Fefo
{
    /// <summary>
    /// First expiry, first out. Ties: lower lot number, then position order (zone, aisle, bay, level).
    /// Expired lots (expiry before today) are never allocated. Returns null when there is not enough.
    /// </summary>
    public static IReadOnlyList<Allocation>? Allocate(IEnumerable<Candidate> candidates, int quantity, DateOnly today)
    {
        if (quantity <= 0) throw new ArgumentOutOfRangeException(nameof(quantity));
        var result = new List<Allocation>();
        var missing = quantity;
        foreach (var c in candidates
                     .Where(c => c.Available > 0 && c.ExpiresOn >= today)
                     .OrderBy(c => c.ExpiresOn).ThenBy(c => c.LotNumber, StringComparer.Ordinal)
                     .ThenBy(c => c.Zone, StringComparer.Ordinal).ThenBy(c => c.Aisle, StringComparer.Ordinal)
                     .ThenBy(c => c.Bay).ThenBy(c => c.Level))
        {
            var take = Math.Min(missing, c.Available);
            result.Add(new Allocation(c.LotId, c.LotNumber, c.PositionCode, c.ExpiresOn, take));
            missing -= take;
            if (missing == 0) return result;
        }
        return null;
    }
}
