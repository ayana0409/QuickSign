using System.Text.Json;
using AutoMapper;
using FluentAssertions;
using Microsoft.Extensions.Logging;
using Moq;
using QuickSign.Application.Contracts.DTOs.ApiKeys;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Application.Services;
using QuickSign.Application.Validators;
using QuickSign.Domain.ApiKeys;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.ApiKeys;
using Xunit;

namespace QuickSign.Application.Tests.ApiKeys;

public class ApiKeyAppServiceTests
{
    private readonly Mock<IApiKeyRepository> _apiKeyRepositoryMock = new();
    private readonly Mock<IApiKeyCryptoService> _apiKeyCryptoServiceMock = new();
    private readonly Mock<ICertificateAppService> _certificateAppServiceMock = new();
    private readonly Mock<ICurrentUserService> _currentUserServiceMock = new();
    private readonly Mock<ICacheService> _cacheServiceMock = new();
    private readonly Mock<IUnitOfWork> _unitOfWorkMock = new();
    private readonly Mock<IMapper> _mapperMock = new();
    private readonly Mock<ILogger<ApiKeyAppService>> _loggerMock = new();

    private ApiKeyAppService CreateService()
    {
        return new ApiKeyAppService(
            _apiKeyRepositoryMock.Object,
            _apiKeyCryptoServiceMock.Object,
            _certificateAppServiceMock.Object,
            _currentUserServiceMock.Object,
            _cacheServiceMock.Object,
            _unitOfWorkMock.Object,
            _mapperMock.Object,
            _loggerMock.Object);
    }

    [Fact]
    public async Task CreateApiKeyAsync_ShouldCacheCamelCasePayloadWithSharedPrefixAnd15MinTtl()
    {
        // Arrange
        const string userId = "usr-apikey-01";
        var secretHash = new string('a', ApiKeyConsts.Sha256HexLength);
        const string prefix = "qs_live_abcd";
        const string plaintext = "qs_live_abcd_secretvalue";

        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns(userId);
        _apiKeyCryptoServiceMock
            .Setup(c => c.GenerateApiKey())
            .Returns((plaintext, prefix, secretHash));

        string? capturedKey = null;
        string? capturedPayload = null;
        TimeSpan? capturedExpiry = null;

        _cacheServiceMock
            .Setup(c => c.SetStringAsync(It.IsAny<string>(), It.IsAny<string>(), It.IsAny<TimeSpan?>(), It.IsAny<CancellationToken>()))
            .Callback<string, string, TimeSpan?, CancellationToken>((k, v, exp, _) =>
            {
                capturedKey = k;
                capturedPayload = v;
                capturedExpiry = exp;
            })
            .Returns(Task.CompletedTask);

        var service = CreateService();

        // Act
        var expectedExpiry = DateTimeOffset.UtcNow.AddDays(30);
        var result = await service.CreateApiKeyAsync(new CreateApiKeyRequestDto
        {
            Name = "ERP Integration",
            Scopes = "sign,verify",
            ExpiresAt = expectedExpiry
        });

        // Assert
        result.PlaintextApiKey.Should().Be(plaintext);
        capturedKey.Should().Be($"qs_key:{secretHash}");
        capturedExpiry.Should().Be(ApiKeyCacheConsts.DefaultTtl);

        capturedPayload.Should().NotBeNull();
        using var doc = JsonDocument.Parse(capturedPayload!);
        doc.RootElement.GetProperty("id").GetGuid().Should().Be(result.Id);
        doc.RootElement.GetProperty("userId").GetString().Should().Be(userId);
        doc.RootElement.GetProperty("scopes").GetString().Should().Be("sign,verify");
        doc.RootElement.GetProperty("isActive").GetBoolean().Should().BeTrue();
        doc.RootElement.GetProperty("expiresAt").GetDateTimeOffset().Should().BeCloseTo(expectedExpiry, TimeSpan.FromMilliseconds(1));
    }

    [Fact]
    public async Task RevokeApiKeyAsync_WhenAdminRoleVariant_ShouldRevokeAndEvictSharedRedisKey()
    {
        // Arrange: caller is NOT the owner, but has IsAdmin == true (covering admin / sso-admin / Admin)
        var keyId = Guid.NewGuid();
        var secretHash = new string('b', ApiKeyConsts.Sha256HexLength);
        var apiKey = new ApiKey(keyId, "owner-user-01", "External App", "qs_live_1234", new ApiKeySecretHash(secretHash), "sign");

        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns("sso-admin-user");
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _apiKeyRepositoryMock
            .Setup(r => r.GetByIdAsync(keyId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(apiKey);

        var service = CreateService();

        // Act
        await service.RevokeApiKeyAsync(keyId);

        // Assert
        apiKey.IsActive.Should().BeFalse();
        _apiKeyRepositoryMock.Verify(r => r.Update(apiKey), Times.Once);
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Once);
        _cacheServiceMock.Verify(c => c.RemoveAsync($"qs_key:{secretHash}", It.IsAny<CancellationToken>()), Times.Once);
    }

    [Fact]
    public async Task RevokeApiKeyAsync_WhenNotOwnerAndNotAdmin_ShouldThrowForbidden403WithoutEvictingCache()
    {
        // Arrange
        var keyId = Guid.NewGuid();
        var secretHash = new string('c', ApiKeyConsts.Sha256HexLength);
        var apiKey = new ApiKey(keyId, "owner-user-01", "External App", "qs_live_5678", new ApiKeySecretHash(secretHash), "sign");

        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns("other-user-99");
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(false);
        _apiKeyRepositoryMock
            .Setup(r => r.GetByIdAsync(keyId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(apiKey);

        var service = CreateService();

        // Act
        var act = () => service.RevokeApiKeyAsync(keyId);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.ForbiddenAccess);
        ex.Which.HttpStatus.Should().Be(403);

        apiKey.IsActive.Should().BeTrue();
        _cacheServiceMock.Verify(c => c.RemoveAsync(It.IsAny<string>(), It.IsAny<CancellationToken>()), Times.Never);
    }

    [Fact]
    public void CreateApiKeyRequestValidator_ShouldRejectPastExpiresAtAndAcceptFutureOrNull()
    {
        var validator = new CreateApiKeyRequestValidator();

        var pastResult = validator.Validate(new CreateApiKeyRequestDto
        {
            Name = "Past Key",
            Scopes = "sign",
            ExpiresAt = DateTimeOffset.UtcNow.AddMinutes(-1)
        });
        pastResult.IsValid.Should().BeFalse();

        var futureResult = validator.Validate(new CreateApiKeyRequestDto
        {
            Name = "Future Key",
            Scopes = "sign",
            ExpiresAt = DateTimeOffset.UtcNow.AddDays(7)
        });
        futureResult.IsValid.Should().BeTrue();

        var noExpiryResult = validator.Validate(new CreateApiKeyRequestDto
        {
            Name = "Perpetual Key",
            Scopes = "sign,verify",
            ExpiresAt = null
        });
        noExpiryResult.IsValid.Should().BeTrue();
    }

    [Theory]
    [InlineData("sign", true)]
    [InlineData("verify", true)]
    [InlineData("sign, verify", true)]
    [InlineData("admin,sign", false)]
    [InlineData("sign,", false)]
    [InlineData("read", false)]
    public void CreateApiKeyRequestValidator_ShouldAllowOnlySignAndVerifyScopes(string scopes, bool expectedValid)
    {
        var validator = new CreateApiKeyRequestValidator();
        var result = validator.Validate(new CreateApiKeyRequestDto
        {
            Name = "Scope Test Key",
            Scopes = scopes
        });

        result.IsValid.Should().Be(expectedValid);
    }
}
