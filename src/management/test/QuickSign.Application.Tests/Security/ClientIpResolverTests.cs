using System.Net;
using FluentAssertions;
using Microsoft.AspNetCore.Http;
using QuickSign.HttpApi.Host.Configuration;
using Xunit;

namespace QuickSign.Application.Tests.Security;

public sealed class ClientIpResolverTests
{
    [Fact]
    public void Resolve_WhenPeerIsTrustedLoopback_HonorsForwardedHeaders()
    {
        var resolver = new ClientIpResolver(["127.0.0.1/8", "::1/128"]);
        var context = new DefaultHttpContext();
        context.Connection.RemoteIpAddress = IPAddress.Loopback;
        context.Request.Headers["X-Forwarded-For"] = "203.0.113.42, 127.0.0.1";

        resolver.Resolve(context).Should().Be("203.0.113.42");
    }

    [Fact]
    public void Resolve_WhenPeerIsTrusted_PrefersCfConnectingIp()
    {
        var resolver = new ClientIpResolver(["127.0.0.1/8"]);
        var context = new DefaultHttpContext();
        context.Connection.RemoteIpAddress = IPAddress.Loopback;
        context.Request.Headers["CF-Connecting-IP"] = "198.51.100.9";
        context.Request.Headers["X-Forwarded-For"] = "203.0.113.42";

        resolver.Resolve(context).Should().Be("198.51.100.9");
    }

    [Fact]
    public void Resolve_WhenPeerIsUntrusted_IgnoresSpoofedHeaders()
    {
        var resolver = new ClientIpResolver(["127.0.0.1/8"]);
        var context = new DefaultHttpContext();
        context.Connection.RemoteIpAddress = IPAddress.Parse("192.0.2.88");
        context.Request.Headers["CF-Connecting-IP"] = "1.1.1.1";
        context.Request.Headers["X-Forwarded-For"] = "8.8.8.8";

        resolver.Resolve(context).Should().Be("192.0.2.88");
    }
}
