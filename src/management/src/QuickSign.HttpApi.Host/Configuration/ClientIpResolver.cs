using System.Net;

namespace QuickSign.HttpApi.Host.Configuration;

/// <summary>
/// Resolves the real client IP address for rate-limiting while honoring forwarding headers
/// strictly when the direct TCP peer belongs to a configured trusted proxy CIDR.
/// </summary>
public sealed class ClientIpResolver
{
    private readonly IReadOnlyList<IPNetwork> _trustedNetworks;

    public ClientIpResolver(IEnumerable<string>? trustedCidrs)
    {
        var networks = new List<IPNetwork>();
        if (trustedCidrs is not null)
        {
            foreach (var raw in trustedCidrs)
            {
                var trimmed = raw?.Trim();
                if (string.IsNullOrEmpty(trimmed)) continue;

                if (trimmed.Contains('/', StringComparison.Ordinal))
                {
                    if (IPNetwork.TryParse(trimmed, out var network))
                    {
                        networks.Add(network);
                    }
                }
                else if (IPAddress.TryParse(trimmed, out var singleIp))
                {
                    var prefixLength = singleIp.AddressFamily == System.Net.Sockets.AddressFamily.InterNetwork ? 32 : 128;
                    networks.Add(new IPNetwork(singleIp, prefixLength));
                }
            }
        }
        _trustedNetworks = networks;
    }

    public string Resolve(HttpContext context)
    {
        var remoteIp = context.Connection.RemoteIpAddress;
        if (remoteIp is null)
        {
            return "unknown";
        }

        var normalizedRemote = remoteIp.IsIPv4MappedToIPv6 ? remoteIp.MapToIPv4() : remoteIp;
        if (!IsTrusted(normalizedRemote))
        {
            return normalizedRemote.ToString();
        }

        if (context.Request.Headers.TryGetValue("CF-Connecting-IP", out var cfValues))
        {
            var cfRaw = cfValues.FirstOrDefault()?.Trim();
            if (!string.IsNullOrEmpty(cfRaw) && IPAddress.TryParse(cfRaw, out var cfIp))
            {
                return (cfIp.IsIPv4MappedToIPv6 ? cfIp.MapToIPv4() : cfIp).ToString();
            }
        }

        if (context.Request.Headers.TryGetValue("X-Forwarded-For", out var xffValues))
        {
            var rawXff = string.Join(",", xffValues.ToArray());
            var parts = rawXff.Split(',', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries);
            // Walk right-to-left to find the first untrusted client IP appended by our proxy chain.
            for (var i = parts.Length - 1; i >= 0; i--)
            {
                if (!IPAddress.TryParse(parts[i], out var candidate)) continue;
                var normalized = candidate.IsIPv4MappedToIPv6 ? candidate.MapToIPv4() : candidate;
                if (!IsTrusted(normalized))
                {
                    return normalized.ToString();
                }
            }
        }

        if (context.Request.Headers.TryGetValue("X-Real-IP", out var xriValues))
        {
            var xriRaw = xriValues.FirstOrDefault()?.Trim();
            if (!string.IsNullOrEmpty(xriRaw) && IPAddress.TryParse(xriRaw, out var xriIp))
            {
                return (xriIp.IsIPv4MappedToIPv6 ? xriIp.MapToIPv4() : xriIp).ToString();
            }
        }

        return normalizedRemote.ToString();
    }

    private bool IsTrusted(IPAddress address)
    {
        if (_trustedNetworks.Count == 0) return false;
        foreach (var network in _trustedNetworks)
        {
            if (network.Contains(address)) return true;
        }
        return false;
    }
}
