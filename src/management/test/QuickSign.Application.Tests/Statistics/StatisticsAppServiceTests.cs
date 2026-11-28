using FluentAssertions;
using Moq;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Services;
using QuickSign.Domain.Documents;
using QuickSign.Domain.Repositories;
using Xunit;

namespace QuickSign.Application.Tests.Statistics;

public class StatisticsAppServiceTests
{
    private readonly Mock<ISignedDocumentRepository> _signedDocumentRepositoryMock = new();
    private readonly Mock<ICertificateRepository> _certificateRepositoryMock = new();
    private readonly Mock<IApiKeyRepository> _apiKeyRepositoryMock = new();
    private readonly Mock<ICurrentUserService> _currentUserServiceMock = new();

    private const string CurrentUserId = "usr-stats-01";

    public StatisticsAppServiceTests()
    {
        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns(CurrentUserId);
    }

    private StatisticsAppService CreateService()
    {
        return new StatisticsAppService(
            _signedDocumentRepositoryMock.Object,
            _certificateRepositoryMock.Object,
            _apiKeyRepositoryMock.Object,
            _currentUserServiceMock.Object);
    }

    [Fact]
    public async Task GetMyOverviewStatsAsync_ShouldUseSqlAggregationsWithoutLoadingEntityLists()
    {
        // Arrange
        _signedDocumentRepositoryMock
            .Setup(r => r.GetUserStatsAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(new SystemDocumentStats(
                TotalSignedDocuments: 142,
                TotalVerifications: 980,
                UniqueVerifications: 410,
                TamperedAlerts: 3));

        _certificateRepositoryMock
            .Setup(r => r.CountActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(4);

        _apiKeyRepositoryMock
            .Setup(r => r.CountActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(2);

        var service = CreateService();

        // Act
        var result = await service.GetMyOverviewStatsAsync();

        // Assert
        result.TotalSignedDocuments.Should().Be(142);
        result.TotalVerifications.Should().Be(980);
        result.UniqueVerifications.Should().Be(410);
        result.TamperedAlerts.Should().Be(3);
        result.ActiveCertificates.Should().Be(4);
        result.ActiveApiKeys.Should().Be(2);

        _signedDocumentRepositoryMock.Verify(
            r => r.GetUserStatsAsync(CurrentUserId, It.IsAny<CancellationToken>()),
            Times.Once);
        _apiKeyRepositoryMock.Verify(
            r => r.CountActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()),
            Times.Once);

        // Must never materialize full entity lists into RAM
        _signedDocumentRepositoryMock.Verify(
            r => r.GetListByUserIdAsync(It.IsAny<string>(), It.IsAny<int>(), It.IsAny<int>(), It.IsAny<CancellationToken>()),
            Times.Never);
        _apiKeyRepositoryMock.Verify(
            r => r.GetListByUserIdAsync(It.IsAny<string>(), It.IsAny<CancellationToken>()),
            Times.Never);
    }

    [Fact]
    public async Task GetMyOverviewStatsAsync_WhenUserHasNoDocuments_ShouldReturnAllZeros()
    {
        // Arrange
        _signedDocumentRepositoryMock
            .Setup(r => r.GetUserStatsAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(new SystemDocumentStats(0, 0, 0, 0));

        _certificateRepositoryMock
            .Setup(r => r.CountActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(0);

        _apiKeyRepositoryMock
            .Setup(r => r.CountActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(0);

        var service = CreateService();

        // Act
        var result = await service.GetMyOverviewStatsAsync();

        // Assert
        result.TotalSignedDocuments.Should().Be(0);
        result.TotalVerifications.Should().Be(0);
        result.UniqueVerifications.Should().Be(0);
        result.TamperedAlerts.Should().Be(0);
        result.ActiveCertificates.Should().Be(0);
        result.ActiveApiKeys.Should().Be(0);
    }
}
