using Microsoft.AspNetCore.Authentication.JwtBearer;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Server.Kestrel.Core;
using Microsoft.IdentityModel.Tokens;
using Npgsql;
using Torre.Inventory;
using Torre.Messaging;

// Configuration comes only from environment variables (same shape locally and in the cloud).
var env = new Env();
var databaseUrl = env.Required("DATABASE_URL");
var kafka = KafkaSettings.FromEnv(env);
var oidcIssuer = env.Required("OIDC_ISSUER");
var oidcMetadata = env.Optional("OIDC_METADATA_URL", oidcIssuer.TrimEnd('/') + "/.well-known/openid-configuration");
var oidcAudience = env.Optional("OIDC_AUDIENCE", "torre-bff");
// Audience and client of the service token that orders sends on the gRPC calls (client credentials).
var stockAudience = env.Optional("OIDC_STOCK_AUDIENCE", "torre-inventory");
var stockClient = env.Optional("OIDC_STOCK_CLIENT", "torre-orders");
var oidcRequireHttps = env.Bool("OIDC_REQUIRE_HTTPS_METADATA", false);
var httpPort = env.Int("HTTP_PORT", 8080, 1, 65535);
var grpcPort = env.Int("GRPC_PORT", 8081, 1, 65535);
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
// Data protection is registered by the authentication stack but holds nothing here (no cookies).
builder.Logging.AddFilter("Microsoft.AspNetCore.DataProtection", LogLevel.Error);

builder.WebHost.ConfigureKestrel(k =>
{
    k.AddServerHeader = false;
    k.ListenAnyIP(httpPort, o => o.Protocols = HttpProtocols.Http1);
    k.ListenAnyIP(grpcPort, o => o.Protocols = HttpProtocols.Http2);
    k.Limits.MaxRequestBodySize = 64 * 1024;
});
// SIGTERM: stop taking work, let the consumer finish the current message and the outbox drain.
builder.Services.Configure<HostOptions>(o => o.ShutdownTimeout = TimeSpan.FromSeconds(12));
// Strict input: a field the API does not know is an error, not silently ignored.
builder.Services.ConfigureHttpJsonOptions(o =>
    o.SerializerOptions.UnmappedMemberHandling = System.Text.Json.Serialization.JsonUnmappedMemberHandling.Disallow);

var db = Database.FromUrl(databaseUrl, "torre-inventory", poolSize);
var contracts = ContractValidator.Load(contractsDir);
builder.Services.AddSingleton(db);
builder.Services.AddSingleton(contracts);
builder.Services.AddGrpc(o => { o.MaxReceiveMessageSize = 64 * 1024; o.EnableDetailedErrors = false; });

builder.Services.AddAuthentication(JwtBearerDefaults.AuthenticationScheme).AddJwtBearer(o =>
{
    // The token is the user's own (issued to the panel); the issuer is the public one the browser sees,
    // the metadata is read through the internal network.
    o.MetadataAddress = oidcMetadata;
    o.RequireHttpsMetadata = oidcRequireHttps;
    o.MapInboundClaims = false;
    o.TokenValidationParameters = new TokenValidationParameters
    {
        ValidIssuer = oidcIssuer,
        ValidAudiences = [oidcAudience, stockAudience],
        ValidAlgorithms = ["RS256"],
        RoleClaimType = "roles",
        NameClaimType = "preferred_username",
        ClockSkew = TimeSpan.FromSeconds(30),
    };
});
// Every route needs a user token issued to the panel, with one of its profiles (defense in depth: the
// backend network is not the only barrier). Health checks are the only anonymous routes. gRPC accepts only
// the orders service token. The TV mode's service account (profile viewer) reads the open holds list and
// nothing else (docs/decisoes/0020-modo-tv.md).
string[] people = ["operator", "quality", "manager"];
builder.Services.AddAuthorizationBuilder()
    .SetFallbackPolicy(new AuthorizationPolicyBuilder().RequireAuthenticatedUser().RequireClaim("aud", oidcAudience).RequireRole(people).Build())
    .AddPolicy("people-or-tv", p => p.RequireAuthenticatedUser().RequireClaim("aud", oidcAudience).RequireRole([.. people, "viewer"]))
    .AddPolicy("quality", p => p.RequireAuthenticatedUser().RequireClaim("aud", oidcAudience).RequireRole("quality"))
    .AddPolicy("stock-client", p => p.RequireAuthenticatedUser().RequireClaim("aud", stockAudience).RequireClaim("azp", stockClient));

builder.Services.AddSingleton(sp => new OutboxPublisher(db, kafka, "torre-inventory-outbox", 0x746F7272_65696E76,
    sp.GetRequiredService<ILogger<OutboxPublisher>>()));
builder.Services.AddHostedService(sp => sp.GetRequiredService<OutboxPublisher>());
builder.Services.AddSingleton(sp => new IdempotentConsumer(
    "torre-inventory", InventoryEvents.Source, ["telemetry.events.v1"],
    new Dictionary<string, EventHandlerAsync>
    {
        ["torre.telemetry.excursion.opened.v1"] = Quarantine.OnExcursionOpened,
        ["torre.telemetry.excursion.closed.v1"] = Quarantine.OnExcursionClosed,
    },
    db, kafka, contracts, sp.GetRequiredService<ILoggerFactory>().CreateLogger("consumer")));
builder.Services.AddHostedService(sp => sp.GetRequiredService<IdempotentConsumer>());

var app = builder.Build();
var log = app.Services.GetRequiredService<ILoggerFactory>().CreateLogger("inventory");

// The seed loads once (guarded by an advisory lock and the seed_loads table). Retries while the
// database is still starting.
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
app.MapGrpcService<StockService>().RequireHost($"*:{grpcPort}").RequireAuthorization("stock-client");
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

log.LogInformation("inventory no ar: HTTP {Http}, gRPC {Grpc}", httpPort, grpcPort);
await app.RunAsync();

/// <summary>Visible to the tests project (WebApplicationFactory is not used; tests are unit and contract).</summary>
public partial class Program;
