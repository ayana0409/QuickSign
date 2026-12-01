namespace QuickSign.HttpApi.Host.Configuration;

/// <summary>
/// Configuration options for in-memory IP-partitioned rate limiting.
/// </summary>
public sealed class RateLimitingOptions
{
    public const string SectionName = "RateLimiting";

    public bool Enabled { get; set; } = true;
    public int AuthRequestsPerMinute { get; set; } = 15;
    public int AuthBurst { get; set; } = 5;
    public int ApiRequestsPerMinute { get; set; } = 120;
    public int ApiBurst { get; set; } = 30;
    public string[] TrustedProxyCidrs { get; set; } = ["127.0.0.1/8", "::1/128"];
}
