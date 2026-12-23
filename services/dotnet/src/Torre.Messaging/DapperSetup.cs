using System.Data;
using Dapper;
using Npgsql;
using NpgsqlTypes;

namespace Torre.Messaging;

public static class DapperSetup
{
    private static int _done;

    /// <summary>DateOnly as PostgreSQL date, in both directions.</summary>
    public static void Configure()
    {
        if (Interlocked.Exchange(ref _done, 1) == 1) return;
        SqlMapper.AddTypeHandler(new DateOnlyHandler());
    }

    private sealed class DateOnlyHandler : SqlMapper.TypeHandler<DateOnly>
    {
        public override void SetValue(IDbDataParameter parameter, DateOnly value)
        {
            parameter.Value = value;
            if (parameter is NpgsqlParameter p) p.NpgsqlDbType = NpgsqlDbType.Date;
        }

        public override DateOnly Parse(object value) => value switch
        {
            DateOnly d => d,
            DateTime dt => DateOnly.FromDateTime(dt),
            _ => throw new InvalidCastException($"não converte {value.GetType()} para DateOnly"),
        };
    }
}
