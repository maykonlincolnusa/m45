using System.Web;
using Npgsql;

namespace Torre.Messaging;

public static class Database
{
    /// <summary>
    /// Builds a data source from DATABASE_URL (postgres://user:password@host:port/db?sslmode=...).
    /// TLS comes from sslmode, as on Azure (sslmode=verify-full).
    /// </summary>
    public static NpgsqlDataSource FromUrl(string url, string applicationName, int maxPoolSize)
    {
        var uri = new Uri(url);
        if (uri.Scheme is not ("postgres" or "postgresql"))
            throw new InvalidOperationException("DATABASE_URL precisa começar com postgres://");
        var user = uri.UserInfo.Split(':', 2);
        var query = HttpUtility.ParseQueryString(uri.Query);
        var builder = new NpgsqlConnectionStringBuilder
        {
            Host = uri.Host,
            Port = uri.Port > 0 ? uri.Port : 5432,
            Database = uri.AbsolutePath.TrimStart('/'),
            Username = Uri.UnescapeDataString(user[0]),
            Password = user.Length > 1 ? Uri.UnescapeDataString(user[1]) : null,
            ApplicationName = applicationName,
            MaxPoolSize = maxPoolSize,
            Timeout = 5,
            // Kerberos/GSS is not used (and the chiseled image has no libgssapi): do not even try it.
            GssEncryptionMode = GssEncryptionMode.Disable,
            CommandTimeout = 15,
            SslMode = (query["sslmode"] ?? "prefer") switch
            {
                "disable" => SslMode.Disable,
                "allow" => SslMode.Allow,
                "prefer" => SslMode.Prefer,
                "require" => SslMode.Require,
                "verify-ca" => SslMode.VerifyCA,
                "verify-full" => SslMode.VerifyFull,
                var other => throw new InvalidOperationException($"sslmode desconhecido: {other}"),
            },
        };
        return new NpgsqlDataSourceBuilder(builder.ConnectionString).Build();
    }
}
