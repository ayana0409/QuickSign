using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Domain.Repositories;

namespace QuickSign.Application.Services;

/// <summary>
/// Application service computing aggregated dashboard metrics and analytics.
/// </summary>
public sealed class StatisticsAppService : IStatisticsAppService
{
    private readonly ISignedDocumentRepository _signedDocumentRepository;
    private readonly ICertificateRepository _certificateRepository;
    private readonly IApiKeyRepository _apiKeyRepository;
    private readonly ICurrentUserService _currentUserService;

    public StatisticsAppService(
        ISignedDocumentRepository signedDocumentRepository,
        ICertificateRepository certificateRepository,
        IApiKeyRepository apiKeyRepository,
        ICurrentUserService currentUserService)
    {
        _signedDocumentRepository = signedDocumentRepository;
        _certificateRepository = certificateRepository;
        _apiKeyRepository = apiKeyRepository;
        _currentUserService = currentUserService;
    }

    public async Task<DashboardOverviewStatsDto> GetMyOverviewStatsAsync(CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();

        // Execute lightweight O(1) SQL aggregations sequentially on the scoped DbContext.
        var documentStats = await _signedDocumentRepository.GetUserStatsAsync(userId, cancellationToken);
        var activeCertsCount = await _certificateRepository.CountActiveByUserIdAsync(userId, cancellationToken);
        var activeApiKeysCount = await _apiKeyRepository.CountActiveByUserIdAsync(userId, cancellationToken);

        return new DashboardOverviewStatsDto
        {
            TotalSignedDocuments = documentStats.TotalSignedDocuments,
            TotalVerifications = documentStats.TotalVerifications,
            UniqueVerifications = documentStats.UniqueVerifications,
            TamperedAlerts = documentStats.TamperedAlerts,
            ActiveCertificates = activeCertsCount,
            ActiveApiKeys = activeApiKeysCount
        };
    }
}
