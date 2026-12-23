using Grpc.Net.Client;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Authentication.JwtBearer;
using Microsoft.AspNetCore.Server.Kestrel.Core;
using Microsoft.IdentityModel.Tokens;
using Npgsql;
using Torre.Contracts.Inventory.V1;
using Torre.Messaging;
using Torre.Orders;

// Configuration comes only from environment variables (same shape locally and in the cloud).
var env = new Env();
var databaseUrl = env.Required("DATABASE_URL");
var kafka = KafkaSettings.FromEnv(env);
var oidcIssuer = env.Required("OIDC_ISSUER");
var oidcMetadata = env.Optional("OIDC_METADATA_URL", oidcIssuer.TrimEnd('/') + "/.well-known/openid-configuration");
var oidcAudience = env.Optional("OIDC_AUDIENCE", "torre-bff");
var tokenUrl = env.Optional("OIDC_TOKEN_URL", oidcIssuer.TrimEnd('/') + "/protocol/openid-connect/token");
var clientId = env.Optional("OIDC_CLIENT_ID", "torre-orders");
var clientSecret = env.Required("OIDC_CLIENT_SECRET");
var oidcRequireHttps = env.Bool("OIDC_REQUIRE_HTTPS_METADATA", false);
var httpPort = env.Int("HTTP_PORT", 8080, 1, 65535);
var inventoryGrpc = env.Optional("INVENTORY_GRPC_URL", "http://inventory:8081");
var seedPath = env.Optional("SEED_PATH", "/seed/warehouse.json");
var contractsDir = env.Optional("CONTRACTS_DIR", "/contracts/events");
var poolSize = env.Int("DB_POOL_SIZE", 8, 2, 50);
env.ThrowIfInvalid();

DapperSetup.Configure();
var builder = WebApplication.CreateSlimBuilder(args);
builder.Logging.ClearProviders();
builder.Logging.AddSimpleConsole(o => { o.SingleLine = true; o.TimestampFormat = "HH:mm:ss "; o.UseUtcTimestamp = true; });
builder.Logging.AddFilter("Microsoft.AspNetCore", LogLevel.Warning);
builder.Logging.AddFilter("Grpc", LogLevel.Warning);
builder.Logging.AddFilter("System.Net.Http", LogLevel.Warning);
builder.Logging.AddFilter("Microsoft.AspNetCore.DataProtection", LogLevel.Error);

builder.WebHost.ConfigureKestrel(k =>
{
    k.AddServerHeader = false;
    k.ListenAnyIP(httpPort, o => o.Protocols = HttpProtocols.Http1);
    k.Limits.MaxRequestBodySize = 64 * 1024;
});
builder.Services.Configure<HostOptions>(o => o.ShutdownTimeout = TimeSpan.FromSeconds(12));
// Strict input: a field the API does not know is an error, not silently ignored.
builder.Services.ConfigureHttpJsonOptions(o =>
    o.SerializerOptions.UnmappedMemberHandling = System.Text.Json.Serialization.JsonUnmappedMemberHandling.Disallow);

var db = Database.FromUrl(databaseUrl, "torre-orders", poolSize);
var contracts = ContractValidator.Load(contractsDir);
builder.Services.AddSingleton(db);
builder.Services.AddSingleton(contracts);
// The orders service authenticates to the inventory with its own token (client credentials), sent in the
// headers of every call (Workflow). Plain HTTP/2 inside the backend network (h2c); in the cloud the URL is
// https and the token travels inside TLS.
builder.Services.AddSingleton(sp => new ServiceToken(tokenUrl, clientId, clientSecret, sp.GetRequiredService<ILogger<ServiceToken>>()));
builder.Services.AddSingleton(_ => GrpcChannel.ForAddress(inventoryGrpc, new GrpcChannelOptions
{
    MaxReceiveMessageSize = 1024 * 1024,
    HttpHandler = new SocketsHttpHandler
    {
        EnableMultipleHttp2Connections = true,
        PooledConnectionIdleTimeout = TimeSpan.FromMinutes(2),
        KeepAlivePingDelay = TimeSpan.FromSeconds(30),
        KeepAlivePingTimeout = TimeSpan.FromSeconds(10),
    },
}));
builder.Services.AddSingleton(sp => new StockService.StockServiceClient(sp.GetRequiredService<GrpcChannel>()));
builder.Services.AddSingleton<Workflow>();

builder.Services.AddAuthentication(JwtBearerDefaults.AuthenticationScheme).AddJwtBearer(o =>
{
    o.MetadataAddress = oidcMetadata;
    o.RequireHttpsMetadata = oidcRequireHttps;
    o.MapInboundClaims = false;
    o.TokenValidationParameters = new TokenValidationParameters
    {
        ValidIssuer = oidcIssuer,
        ValidAudience = oidcAudience,
        ValidAlgorithms = ["RS256"],
        RoleClaimType = "roles",
        NameClaimType = "preferred_username",
        ClockSkew = TimeSpan.FromSeconds(30),
    };
});
// Every route needs a user token issued to the panel, with one of its profiles; health checks are the only
// anonymous routes. The TV mode's service account (profile viewer) reads the orders list and nothing else
// (docs/decisoes/0020-modo-tv.md).
string[] people = ["operator", "quality", "manager"];
builder.Services.AddAuthorizationBuilder()
    .SetFallbackPolicy(new AuthorizationPolicyBuilder().RequireAuthenticatedUser().RequireClaim("aud", oidcAudience).RequireRole(people).Build())
    .AddPolicy("people-or-tv", p => p.RequireAuthenticatedUser().RequireClaim("aud", oidcAudience).RequireRole([.. people, "viewer"]))
    .AddPolicy("operations", p => p.RequireAuthenticatedUser().RequireClaim("aud", oidcAudience).RequireRole("operator", "manager"));

builder.Services.AddSingleton(sp => new OutboxPublisher(db, kafka, "torre-orders-outbox", 0x746F7272_6F726472,
    sp.GetRequiredService<ILogger<OutboxPublisher>>()));
builder.Services.AddHostedService(sp => sp.GetRequiredService<OutboxPublisher>());
builder.Services.AddSingleton(sp => new IdempotentConsumer(
    "torre-orders", OrderEvents.Source, ["inventory.events.v1"],
    new Dictionary<string, EventHandlerAsync>
    {
        [Blocking.QuarantineApplied] = Blocking.OnQuarantineApplied,
        [Blocking.QuarantineDecided] = Blocking.OnQuarantineDecided,
    },
    db, kafka, contracts, sp.GetRequiredService<ILoggerFactory>().CreateLogger("consumer")));
builder.Services.AddHostedService(sp => sp.GetRequiredService<IdempotentConsumer>());
builder.Services.AddHostedService<Reserver>();

var app = builder.Build();
var log = app.Services.GetRequiredService<ILoggerFactory>().CreateLogger("orders");

for (var attempt = 1; ; attempt++)
{
    try
    {
        await Seed.LoadAsync(db, seedPath, log, app.Lifetime.ApplicationStopping);
        break;
    }
    catch (Exception ex) when (attempt < 30 && IdempotentConsumer.IsTransient(ex))
    {
        log.LogWarning("banco indisponível ({Message}); nova tentativa em 2 s", ex.Message);
        await Task.Delay(TimeSpan.FromSeconds(2));
    }
}

app.UseAuthentication();
app.UseAuthorization();
var publisher = app.Services.GetRequiredService<OutboxPublisher>();
var consumer = app.Services.GetRequiredService<IdempotentConsumer>();
app.MapTorreHealth(
    new ReadinessCheck("database", async ct =>
    {
        await using var conn = await db.OpenConnectionAsync(ct);
        await using var cmd = new NpgsqlCommand("SELECT 1", conn);
        await cmd.ExecuteScalarAsync(ct);
        return null;
    }),
    new ReadinessCheck("kafka", _ => Task.FromResult(publisher.Healthy(TimeSpan.FromSeconds(30)) ? null : "sem confirmação do broker nos últimos 30 s")),
    new ReadinessCheck("consumer", _ => Task.FromResult(consumer.Healthy(TimeSpan.FromSeconds(30)) ? null : "consumidor parado")));
Api.Map(app, db);
app.MapFallback(() => Results.NotFound(new { error = "rota inexistente" }));

log.LogInformation("orders no ar: HTTP {Http}, estoque em {Inventory}", httpPort, inventoryGrpc);
await app.RunAsync();

public partial class Program;
