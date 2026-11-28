namespace QuickSign.Domain.Shared.ApiKeys;

/// <summary>
/// Shared Redis cache key conventions for API Key metadata synchronized between .NET and Go services.
/// </summary>
public static class ApiKeyCacheConsts
{
    public const string KeyPrefix = "qs_key:";
    public static readonly TimeSpan DefaultTtl = TimeSpan.FromMinutes(15);

    public static string BuildKey(string secretHash) => $"{KeyPrefix}{secretHash}";
}
