using AutoMapper;
using FluentAssertions;
using Moq;
using QuickSign.Application.Contracts.DTOs.Admin;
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
using QuickSign.Domain.Shared.Documents;
using Xunit;

namespace QuickSign.Application.Tests.Admin;

public class AdminAppServiceTests
{
    private readonly Mock<ICertificateAppService> _certificateAppServiceMock = new();
    private readonly Mock<ISignedDocumentRepository> _signedDocumentRepositoryMock = new();
    private readonly Mock<ICertificateRepository> _certificateRepositoryMock = new();
    private readonly Mock<IApiKeyRepository> _apiKeyRepositoryMock = new();
    private readonly Mock<IStorageCleanupJobQueue> _storageCleanupJobQueueMock = new();
    private readonly Mock<ICurrentUserService> _currentUserServiceMock = new();
    private readonly Mock<IMapper> _mapperMock = new();

    private AdminAppService CreateService()
    {
        return new AdminAppService(
            _certificateAppServiceMock.Object,
            _signedDocumentRepositoryMock.Object,
            _certificateRepositoryMock.Object,
            _apiKeyRepositoryMock.Object,
            _storageCleanupJobQueueMock.Object,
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

    [Fact]
    public async Task GetStorageSummaryAsync_WhenAdmin_ShouldReturnPdfStorageMetricsAndJobs()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _signedDocumentRepositoryMock
            .Setup(r => r.GetStorageSummaryAsync(It.IsAny<CancellationToken>()))
            .ReturnsAsync(new StorageSummaryStats(100, 65, 35));

        var lastJob = new StorageCleanupJobStatusDto
        {
            JobId = Guid.NewGuid(),
            Status = StorageCleanupJobStates.Completed,
            DeletedCount = 35
        };
        _storageCleanupJobQueueMock
            .Setup(q => q.GetActiveJobAsync(It.IsAny<CancellationToken>()))
            .ReturnsAsync((StorageCleanupJobStatusDto?)null);
        _storageCleanupJobQueueMock
            .Setup(q => q.GetLastJobAsync(It.IsAny<CancellationToken>()))
            .ReturnsAsync(lastJob);

        var service = CreateService();

        // Act
        var result = await service.GetStorageSummaryAsync();

        // Assert
        result.TotalPdfDocuments.Should().Be(100);
        result.StoredPdfDocuments.Should().Be(65);
        result.PurgedPdfDocuments.Should().Be(35);
        result.ActiveJob.Should().BeNull();
        result.LastJob.Should().NotBeNull();
        result.LastJob!.JobId.Should().Be(lastJob.JobId);
    }

    [Fact]
    public async Task PreviewStorageCleanupAsync_WhenOlderThanDaysOutOfRange_ShouldThrowInvalidPayload400()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        var service = CreateService();

        // Act
        var act = () => service.PreviewStorageCleanupAsync(new StorageCleanupRequestDto { OlderThanDays = -1 });

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.InvalidPayload);
        ex.Which.HttpStatus.Should().Be(400);
    }

    [Fact]
    public async Task PreviewStorageCleanupAsync_WhenOlderThanDaysIsZero_ShouldAllowClearingAll()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _signedDocumentRepositoryMock
            .Setup(r => r.CountCleanupCandidatesAsync(It.IsAny<DateTimeOffset>(), null, It.IsAny<CancellationToken>()))
            .ReturnsAsync(5);
        _signedDocumentRepositoryMock
            .Setup(r => r.GetCleanupCandidatesAsync(It.IsAny<DateTimeOffset>(), null, 20, null, It.IsAny<CancellationToken>()))
            .ReturnsAsync([]);

        var service = CreateService();

        // Act
        var preview = await service.PreviewStorageCleanupAsync(new StorageCleanupRequestDto { OlderThanDays = 0 });

        // Assert
        preview.OlderThanDays.Should().Be(0);
        preview.TotalMatchedCount.Should().Be(5);
    }

    [Fact]
    public async Task PreviewStorageCleanupAsync_WhenValid_ShouldReturnMatchedCountAndSamples()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        var doc = new SignedDocument(
            Guid.NewGuid(),
            new DocumentCode("DOC-2026-OLD001"),
            "user-01",
            Guid.NewGuid(),
            null,
            DocumentType.Pdf,
            "old-contract.pdf",
            new Sha256Hash(new string('a', 64)),
            new Sha256Hash(new string('b', 64)),
            "sig",
            "quicksign/signed/user-01/DOC-2026-OLD001.pdf");

        _signedDocumentRepositoryMock
            .Setup(r => r.CountCleanupCandidatesAsync(It.IsAny<DateTimeOffset>(), "user-01", It.IsAny<CancellationToken>()))
            .ReturnsAsync(12);
        _signedDocumentRepositoryMock
            .Setup(r => r.GetCleanupCandidatesAsync(It.IsAny<DateTimeOffset>(), "user-01", 20, null, It.IsAny<CancellationToken>()))
            .ReturnsAsync([doc]);

        var service = CreateService();

        // Act
        var preview = await service.PreviewStorageCleanupAsync(new StorageCleanupRequestDto
        {
            OlderThanDays = 90,
            Search = "  user-01  ",
            PreviewLimit = 20
        });

        // Assert
        preview.OlderThanDays.Should().Be(90);
        preview.TotalMatchedCount.Should().Be(12);
        preview.SampleItems.Should().ContainSingle();
        preview.SampleItems[0].DocumentCode.Should().Be("DOC-2026-OLD001");
        preview.SampleItems[0].StoragePath.Should().Be("quicksign/signed/user-01/DOC-2026-OLD001.pdf");
    }

    [Fact]
    public async Task EnqueueStorageCleanupAsync_WhenAdmin_ShouldEnqueueImmediatelyAndReturnQueuedStatus()
    {
        // Arrange
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _currentUserServiceMock.Setup(s => s.UserId).Returns("admin-01");
        _signedDocumentRepositoryMock
            .Setup(r => r.CountCleanupCandidatesAsync(It.IsAny<DateTimeOffset>(), null, It.IsAny<CancellationToken>()))
            .ReturnsAsync(25);

        var queuedJob = new StorageCleanupJobStatusDto
        {
            JobId = Guid.NewGuid(),
            Status = StorageCleanupJobStates.Queued,
            OlderThanDays = 90,
            TotalCandidates = 25,
            TriggeredByUserId = "admin-01"
        };

        _storageCleanupJobQueueMock
            .Setup(q => q.EnqueueAsync(90, null, It.IsAny<DateTimeOffset>(), 25, "admin-01", It.IsAny<CancellationToken>()))
            .ReturnsAsync(queuedJob);

        var service = CreateService();

        // Act
        var result = await service.EnqueueStorageCleanupAsync(new StorageCleanupRequestDto { OlderThanDays = 90 });

        // Assert
        result.JobId.Should().Be(queuedJob.JobId);
        result.Status.Should().Be(StorageCleanupJobStates.Queued);
        result.TotalCandidates.Should().Be(25);
    }
}
