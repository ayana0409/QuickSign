using System.Security.Claims;
using FluentAssertions;
using Microsoft.AspNetCore.Http;
using Moq;
using QuickSign.Infrastructure.Identity;
using Xunit;

namespace QuickSign.Infrastructure.Tests.Identity;

public class CurrentUserServiceTests
{
    [Fact]
    public void UserId_WhenPrincipalHasNullIdentity_ShouldReturnNullWithoutThrowing()
    {
        var httpContextMock = new Mock<HttpContext>();
        httpContextMock.Setup(c => c.User).Returns(new ClaimsPrincipal()); // Identity is null

        var accessorMock = new Mock<IHttpContextAccessor>();
        accessorMock.Setup(a => a.HttpContext).Returns(httpContextMock.Object);

        var service = new CurrentUserService(accessorMock.Object);
        service.UserId.Should().BeNull();
        service.IsAuthenticated.Should().BeFalse();
    }

    [Theory]
    [InlineData("Admin", true)]
    [InlineData("sso-admin", true)]
    [InlineData("SSO-ADMIN", true)]
    [InlineData("user,sso-admin", true)]
    [InlineData("user,admin", true)]
    [InlineData("user", false)]
    public void IsAdmin_ShouldRecognizeCaseInsensitiveAndCommaSeparatedRoles(string roleClaim, bool expected)
    {
        var identity = new ClaimsIdentity(
            new[]
            {
                new Claim("sub", "usr-123"),
                new Claim("role", roleClaim)
            },
            authenticationType: "Bearer");

        var httpContextMock = new Mock<HttpContext>();
        httpContextMock.Setup(c => c.User).Returns(new ClaimsPrincipal(identity));

        var accessorMock = new Mock<IHttpContextAccessor>();
        accessorMock.Setup(a => a.HttpContext).Returns(httpContextMock.Object);

        var service = new CurrentUserService(accessorMock.Object);
        service.UserId.Should().Be("usr-123");
        service.IsAdmin.Should().Be(expected);
    }
}
