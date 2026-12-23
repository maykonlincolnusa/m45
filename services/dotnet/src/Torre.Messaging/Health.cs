using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Routing;

namespace Torre.Messaging;

/// <summary>One readiness condition: returns null when ready, or the reason when not.</summary>
public sealed record ReadinessCheck(string Name, Func<CancellationToken, Task<string?>> Check);

public static class Health
{
    /// <summary>/health/live: the process answers. /health/ready: every dependency is reachable.</summary>
    public static void MapTorreHealth(this IEndpointRouteBuilder app, params ReadinessCheck[] checks)
    {
        app.MapGet("/health/live", () => Results.Json(new { status = "UP" }));
        app.MapGet("/health/ready", async (CancellationToken requestAborted) =>
        {
            using var cts = CancellationTokenSource.CreateLinkedTokenSource(requestAborted);
            cts.CancelAfter(TimeSpan.FromSeconds(2));
            var result = new Dictionary<string, string>();
            var ok = true;
            foreach (var check in checks)
            {
                string? problem;
                try { problem = await check.Check(cts.Token); }
                catch (Exception ex) { problem = ex.Message; }
                result[check.Name] = problem ?? "UP";
                ok &= problem is null;
            }
            return Results.Json(new { status = ok ? "UP" : "DOWN", checks = result },
                statusCode: ok ? StatusCodes.Status200OK : StatusCodes.Status503ServiceUnavailable);
        });
    }

    /// <summary>Container healthcheck (chiseled images have no shell or curl).</summary>
    public static int RunHealthcheck(string url)
    {
        try
        {
            using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(3) };
            using var response = http.GetAsync(url).GetAwaiter().GetResult();
            return response.IsSuccessStatusCode ? 0 : 1;
        }
        catch (Exception ex)
        {
            Console.Error.WriteLine(ex.Message);
            return 1;
        }
    }
}
