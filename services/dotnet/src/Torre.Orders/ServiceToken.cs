using System.Net.Http.Json;
using System.Text.Json.Serialization;
using Grpc.Core;

namespace Torre.Orders;

/// <summary>
/// Access token of the orders service itself (OAuth 2.0 client credentials), sent on every gRPC call to the
/// inventory. Cached until 30 s before it expires; one refresh at a time.
/// </summary>
public sealed class ServiceToken(string tokenUrl, string clientId, string clientSecret, ILogger<ServiceToken> log)
{
    private readonly HttpClient _http = new() { Timeout = TimeSpan.FromSeconds(5) };
    private readonly SemaphoreSlim _gate = new(1, 1);
    private string? _token;
    private DateTimeOffset _expiresAt;

    private sealed record TokenResponse(
        [property: JsonPropertyName("access_token")] string AccessToken,
        [property: JsonPropertyName("expires_in")] int ExpiresIn);

    public async Task<string> GetAsync(CancellationToken ct)
    {
        if (_token is not null && DateTimeOffset.UtcNow < _expiresAt) return _token;
        await _gate.WaitAsync(ct);
        try
        {
            if (_token is not null && DateTimeOffset.UtcNow < _expiresAt) return _token;
            using var response = await _http.PostAsync(tokenUrl, new FormUrlEncodedContent(new Dictionary<string, string>
            {
                ["grant_type"] = "client_credentials", ["client_id"] = clientId, ["client_secret"] = clientSecret,
            }), ct);
            if (!response.IsSuccessStatusCode)
                throw new RpcException(new Status(StatusCode.Unavailable, $"provedor OIDC respondeu {(int)response.StatusCode}"));
            var body = await response.Content.ReadFromJsonAsync<TokenResponse>(ct)
                       ?? throw new RpcException(new Status(StatusCode.Unavailable, "resposta vazia do provedor OIDC"));
            _token = body.AccessToken;
            _expiresAt = DateTimeOffset.UtcNow.AddSeconds(Math.Max(body.ExpiresIn - 30, 5));
            log.LogInformation("token de serviço obtido; vale por {Seconds} s", body.ExpiresIn);
            return _token;
        }
        catch (HttpRequestException ex)
        {
            throw new RpcException(new Status(StatusCode.Unavailable, "provedor OIDC indisponível: " + ex.Message));
        }
        finally
        {
            _gate.Release();
        }
    }

    /// <summary>Headers of a gRPC call to the inventory.</summary>
    public async Task<Metadata> HeadersAsync(CancellationToken ct) => new() { { "Authorization", "Bearer " + await GetAsync(ct) } };
}
