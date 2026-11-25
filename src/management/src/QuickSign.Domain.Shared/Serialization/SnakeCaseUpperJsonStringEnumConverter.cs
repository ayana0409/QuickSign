using System.Text.Json;
using System.Text.Json.Serialization;

namespace QuickSign.Domain.Shared.Serialization;

/// <summary>
/// Serializes and deserializes enum values as SCREAMING_SNAKE_CASE strings (e.g. A4_PORTRAIT, ALL_PAGES)
/// so .NET APIs, PostgreSQL JSONB, Go Crypto Engine, and Next.js share one canonical representation.
/// </summary>
public sealed class SnakeCaseUpperJsonStringEnumConverter<TEnum> : JsonStringEnumConverter<TEnum>
    where TEnum : struct, Enum
{
    public SnakeCaseUpperJsonStringEnumConverter()
        : base(JsonNamingPolicy.SnakeCaseUpper, allowIntegerValues: false)
    {
    }
}
