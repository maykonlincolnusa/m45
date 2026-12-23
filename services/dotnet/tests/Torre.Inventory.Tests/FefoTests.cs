using Torre.Inventory;
using Xunit;

namespace Torre.Inventory.Tests;

public class FefoTests
{
    private static readonly DateOnly Today = new(2026, 12, 23);

    private static Candidate C(string lot, int expiresInDays, int available, string zone = "CF-01", string aisle = "A",
        int bay = 1, int level = 1) =>
        new(Guid.NewGuid(), lot, $"{zone}-{aisle}-{bay:00}-{level}", Today.AddDays(expiresInDays), zone, aisle, bay, level, available);

    [Fact]
    public void FirstExpiryGoesFirst()
    {
        var result = Fefo.Allocate([C("L-LATE", 90, 50), C("L-SOON", 10, 50)], 30, Today)!;
        Assert.Single(result);
        Assert.Equal("L-SOON", result[0].LotNumber);
        Assert.Equal(30, result[0].Quantity);
    }

    [Fact]
    public void SplitsAcrossLotsInExpiryOrder()
    {
        var result = Fefo.Allocate([C("L-B", 20, 10), C("L-A", 5, 10), C("L-C", 40, 100)], 25, Today)!;
        Assert.Equal(["L-A", "L-B", "L-C"], result.Select(a => a.LotNumber));
        Assert.Equal([10, 10, 5], result.Select(a => a.Quantity));
    }

    [Fact]
    public void ExpiredStockIsNeverAllocated()
    {
        Assert.Null(Fefo.Allocate([C("L-OLD", -1, 100)], 1, Today));
        var result = Fefo.Allocate([C("L-OLD", -1, 100), C("L-TODAY", 0, 5)], 5, Today)!;
        Assert.Equal("L-TODAY", Assert.Single(result).LotNumber);
    }

    [Fact]
    public void NotEnoughStockReturnsNull()
    {
        Assert.Null(Fefo.Allocate([C("L-A", 10, 3), C("L-B", 20, 3)], 7, Today));
    }

    [Fact]
    public void TiesFollowLotNumberThenPositionOrder()
    {
        var result = Fefo.Allocate([
            C("L-2", 30, 5, aisle: "A", bay: 1),
            C("L-1", 30, 5, aisle: "B", bay: 3, level: 2),
            C("L-1", 30, 5, aisle: "A", bay: 2, level: 1),
        ], 12, Today)!;
        Assert.Equal(["CF-01-A-02-1", "CF-01-B-03-2", "CF-01-A-01-1"], result.Select(a => a.PositionCode));
    }

    [Fact]
    public void ZeroOrNegativeQuantityIsRejected()
    {
        Assert.Throws<ArgumentOutOfRangeException>(() => Fefo.Allocate([C("L-A", 10, 3)], 0, Today));
    }
}
