using AutoMapper;
using FluentAssertions;
using Moq;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Application.Services;
using QuickSign.Domain.Certificates;
using QuickSign.Domain.Documents;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;
using Xunit;

namespace QuickSign.Application.Tests.Admin;

public class AdminAppServiceTests
{
    private readonly Mock<ICertificateAppService> _certificateAppServiceMock = new();
    private readonly Mock<ISignedDocumentRepository> _signedDocumentRepositoryMock = new();
    private readonly Mock<ICertificateRepository> _certificateRepositoryMock = new();
    private readonly Mock<IApiKeyRepository> _apiKeyRepositoryMock = new();
    private readonly Mock<ICurrentUserService> _currentUserServiceMock = new();
    private readonly Mock<IMapper> _mapperMock = new();

    private AdminAppService CreateService()
    {
        return new AdminAppService(
            _certificateAppServiceMock.Object,
            _signedDocumentRepositoryMock.Object,
            _certificateRepositoryMock.Object,
            _apiKeyRepositoryMock.Object,
            _currentUserServiceMock.Object,
            _mapperMock.Object
        );
    }

    [Fact]
    public async Task GetSystemOverviewStatsAsync_WhenAdmin_ShouldReturnAggregatedCounts()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _signedDocumentRepositoryMock
            .Setup(r => r.GetSystemStatsAsync(It.IsAny<CancellationToken>()))
            .ReturnsAsync(new SystemDocumentStats(42, 310, 185, 2));
        _certificateRepositoryMock
            .Setup(r => r.CountAllActiveAsync(It.IsAny<CancellationToken>()))
            .ReturnsAsync(15);
        _apiKeyRepositoryMock
            .Setup(r => r.CountAllActiveAsync(It.IsAny<CancellationToken>()))
            .ReturnsAsync(8);

        var service = CreateService();

        // Act
        var result = await service.GetSystemOverviewStatsAsync();

        // Assert
        result.TotalSignedDocuments.Should().Be(42);
        result.TotalVerifications.Should().Be(310);
        result.UniqueVerifications.Should().Be(185);
        result.TamperedAlerts.Should().Be(2);
        result.ActiveCertificates.Should().Be(15);
        result.ActiveApiKeys.Should().Be(8);
    }

    [Fact]
    public async Task GetSystemOverviewStatsAsync_WhenNotAdmin_ShouldThrowForbidden403()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(false);
        var service = CreateService();

        // Act
        var act = () => service.GetSystemOverviewStatsAsync();

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.ForbiddenAccess);
        ex.Which.HttpStatus.Should().Be(403);
    }

    [Fact]
    public async Task GetCertificatesAsync_ShouldClampPaginationAndTrimSearch()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        var cert = new Certificate(
            Guid.NewGuid(),
            "usr_01",
            "CN=Acme Corp, C=VN",
            "SN-001",
            KeyAlgorithmType.Rsa2048,
            "PEM",
            "secret/path",
            DateTimeOffset.UtcNow.AddDays(365));

        var dto = new CertificateResponseDto
        {
            Id = cert.Id,
            UserId = cert.UserId,
            SubjectName = cert.SubjectName,
            SerialNumber = cert.SerialNumber,
            Algorithm = cert.Algorithm,
            PublicKeyPem = cert.PublicKeyPem,
            VaultKeyPath = cert.VaultKeyPath,
            Status = cert.Status,
            ExpiresAt = cert.ExpiresAt,
            CreatedAt = cert.CreatedAt
        };

        _certificateRepositoryMock
            .Setup(r => r.GetTotalCountAsync(CertificateStatusType.Active, "Acme", It.IsAny<CancellationToken>()))
            .ReturnsAsync(1);
        _certificateRepositoryMock
            .Setup(r => r.GetPagedListAsync(CertificateStatusType.Active, "Acme", 0, 100, It.IsAny<CancellationToken>()))
            .ReturnsAsync([cert]);
        _mapperMock
            .Setup(m => m.Map<IReadOnlyList<CertificateResponseDto>>(It.IsAny<IReadOnlyList<Certificate>>()))
            .Returns([dto]);

        var service = CreateService();

        // Act: negative skipCount and oversized maxResultCount (> 100) must be clamped
        var result = await service.GetCertificatesAsync(CertificateStatusType.Active, "  Acme  ", -10, 500);

        // Assert
        result.TotalCount.Should().Be(1);
        result.Items.Should().ContainSingle(i => i.Id == cert.Id);
        _certificateRepositoryMock.Verify(
            r => r.GetPagedListAsync(CertificateStatusType.Active, "Acme", 0, 100, It.IsAny<CancellationToken>()),
            Times.Once);
    }

    [Fact]
    public async Task RevokeAnyCertificateAsync_WhenAdmin_ShouldDelegateToCertificateAppService()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        var certId = Guid.NewGuid();
        var request = new RevokeCertificateRequestDto
        {
            Reason = "Emergency security incident revocation"
        };

        var service = CreateService();

        // Act
        await service.RevokeAnyCertificateAsync(certId, request);

        // Assert
        _certificateAppServiceMock.Verify(
            c => c.RevokeCertificateAsync(certId, request, It.IsAny<CancellationToken>()),
            Times.Once);
    }

    [Fact]
    public async Task RevokeAnyCertificateAsync_WhenNotAdmin_ShouldThrowForbidden403()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(false);
        var service = CreateService();

        // Act
        var act = () => service.RevokeAnyCertificateAsync(Guid.NewGuid(), new RevokeCertificateRequestDto());

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.ForbiddenAccess);
        ex.Which.HttpStatus.Should().Be(403);
        _certificateAppServiceMock.Verify(
            c => c.RevokeCertificateAsync(It.IsAny<Guid>(), It.IsAny<RevokeCertificateRequestDto>(), It.IsAny<CancellationToken>()),
            Times.Never);
    }
}
