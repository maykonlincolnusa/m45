using Torre.Orders;
using Xunit;

namespace Torre.Orders.Tests;

public class OrderFlowTests
{
    [Theory]
    [InlineData("CREATED", "RESERVED")]
    [InlineData("RESERVED", "PICKING")]
    [InlineData("PICKING", "READY")]
    [InlineData("READY", "SHIPPED")]
    [InlineData("READY", "BLOCKED")]
    [InlineData("BLOCKED", "READY")]
    [InlineData("BLOCKED", "RESERVED")]
    [InlineData("PICKING", "CANCELLED")]
    public void AllowedTransitions(string from, string to) => Assert.True(OrderFlow.CanMove(from, to));

    [Theory]
    [InlineData("CREATED", "SHIPPED")]
    [InlineData("RESERVED", "SHIPPED")]
    [InlineData("BLOCKED", "SHIPPED")]
    [InlineData("SHIPPED", "BLOCKED")]
    [InlineData("SHIPPED", "CANCELLED")]
    [InlineData("CANCELLED", "RESERVED")]
    [InlineData("BLOCKED", "CREATED")]
    public void ForbiddenTransitions(string from, string to) => Assert.False(OrderFlow.CanMove(from, to));

    [Fact]
    public void ABlockedOrderCannotBeShipped()
    {
        Assert.Null(OrderFlow.Target("ship", OrderStatus.Blocked));
        Assert.Equal(OrderStatus.Reserved, OrderFlow.Target("reallocate", OrderStatus.Blocked));
    }

    [Fact]
    public void ShippedAndCancelledAreFinal()
    {
        foreach (var action in OrderFlow.Actions)
        {
            Assert.Null(OrderFlow.Target(action, OrderStatus.Shipped));
            Assert.Null(OrderFlow.Target(action, OrderStatus.Cancelled));
        }
    }

    [Fact]
    public void OnlyOrdersHoldingStockCanBeBlockedByQuarantine()
    {
        Assert.False(OrderFlow.HoldsStock(OrderStatus.Created));
        Assert.False(OrderFlow.HoldsStock(OrderStatus.Shipped));
        Assert.False(OrderFlow.HoldsStock(OrderStatus.Cancelled));
        Assert.True(OrderFlow.HoldsStock(OrderStatus.Ready));
    }

    [Fact]
    public void ReallocationOnlyAppliesToBlockedOrders()
    {
        Assert.Null(OrderFlow.Target("reallocate", OrderStatus.Ready));
        Assert.Null(OrderFlow.Target("pick", OrderStatus.Created));
    }
}

public class ValidationTests
{
    private static Api.CreateOrderRequest Valid() => new("DEP-ALFA", "DOCA-01", new Api.DestinationIn("Niterói", "RJ", 3303302),
        [new Api.LineIn("RF-CRIO-10", 3)]);

    [Fact]
    public void AValidOrderPasses() => Assert.Empty(Api.Validate(Valid()));

    [Fact]
    public void RejectsBadFields()
    {
        var problems = Api.Validate(new Api.CreateOrderRequest("alfa", "DOCA-1", new Api.DestinationIn("", "rj", 12),
            [new Api.LineIn("x", 0), new Api.LineIn("x", 100001)]));
        Assert.Contains(problems, p => p.StartsWith("ownerId"));
        Assert.Contains(problems, p => p.StartsWith("dockCode"));
        Assert.Contains(problems, p => p.StartsWith("destination.city"));
        Assert.Contains(problems, p => p.StartsWith("destination.state"));
        Assert.Contains(problems, p => p.StartsWith("destination.ibgeCode"));
        Assert.Contains(problems, p => p.StartsWith("lines[0].quantity"));
        Assert.Contains(problems, p => p.StartsWith("lines[1].quantity"));
        Assert.Contains(problems, p => p.Contains("repetido"));
    }

    [Fact]
    public void RejectsControlCharactersInText() =>
        Assert.Contains(Api.Validate(Valid() with { Destination = new Api.DestinationIn("Niterói\u0000\u001b[2J", "RJ", 3303302) }),
            p => p.StartsWith("destination.city"));

    [Fact]
    public void RejectsMissingBodyAndEmptyLines()
    {
        Assert.NotEmpty(Api.Validate(null));
        Assert.Contains(Api.Validate(Valid() with { Lines = [] }), p => p.StartsWith("lines"));
        Assert.Contains(Api.Validate(Valid() with { Lines = Enumerable.Range(0, 21).Select(i => new Api.LineIn($"SKU-{i:00}", 1)).ToList() }),
            p => p.StartsWith("lines"));
    }
}
