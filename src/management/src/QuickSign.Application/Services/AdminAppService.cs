using AutoMapper;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Services;

/// <summary>
/// Application service handling platform administrator tasks and system-wide analytics.
/// </summary>
public sealed class AdminAppService : IAdminAppService
{
    private readonly ICertificateAppService _certificateAppService;
    private readonly ISignedDocumentRepository _signedDocumentRepository;
    private readonly ICertificateRepository _certificateRepository;
    private readonly IApiKeyRepository _apiKeyRepository;
    private readonly ICurrentUserService _currentUserService;
    private readonly IMapper _mapper;

    public AdminAppService(
        ICertificateAppService certificateAppService,
        ISignedDocumentRepository signedDocumentRepository,
        ICertificateRepository certificateRepository,
        IApiKeyRepository apiKeyRepository,
        ICurrentUserService currentUserService,
        IMapper mapper)
    {
        _certificateAppService = certificateAppService;
        _signedDocumentRepository = signedDocumentRepository;
        _certificateRepository = certificateRepository;
        _apiKeyRepository = apiKeyRepository;
        _currentUserService = currentUserService;
        _mapper = mapper;
    }

    public async Task<DashboardOverviewStatsDto> GetSystemOverviewStatsAsync(CancellationToken cancellationToken = default)
    {
        EnsureAdmin();

        var docStats = await _signedDocumentRepository.GetSystemStatsAsync(cancellationToken);
        var activeCerts = await _certificateRepository.CountAllActiveAsync(cancellationToken);
        var activeApiKeys = await _apiKeyRepository.CountAllActiveAsync(cancellationToken);

        return new DashboardOverviewStatsDto
        {
            TotalSignedDocuments = docStats.TotalSignedDocuments,
            TotalVerifications = docStats.TotalVerifications,
            UniqueVerifications = docStats.UniqueVerifications,
            TamperedAlerts = docStats.TamperedAlerts,
            ActiveCertificates = activeCerts,
            ActiveApiKeys = activeApiKeys
        };
    }

    public async Task<AdminCertificateListResponseDto> GetCertificatesAsync(
        CertificateStatusType? status = null,
        string? search = null,
        int skipCount = 0,
        int maxResultCount = 20,
        CancellationToken cancellationToken = default)
    {
        EnsureAdmin();

        var normalizedSkip = Math.Max(0, skipCount);
        var normalizedMax = Math.Clamp(maxResultCount, 1, 100);
        var normalizedSearch = string.IsNullOrWhiteSpace(search) ? null : search.Trim();

        var totalCount = await _certificateRepository.GetTotalCountAsync(status, normalizedSearch, cancellationToken);
        var items = totalCount == 0
            ? []
            : await _certificateRepository.GetPagedListAsync(status, normalizedSearch, normalizedSkip, normalizedMax, cancellationToken);

        return new AdminCertificateListResponseDto
        {
            Items = _mapper.Map<IReadOnlyList<CertificateResponseDto>>(items),
            TotalCount = totalCount
        };
    }

    public Task RevokeAnyCertificateAsync(
        Guid certificateId,
        RevokeCertificateRequestDto request,
        CancellationToken cancellationToken = default)
    {
        EnsureAdmin();
        return _certificateAppService.RevokeCertificateAsync(certificateId, request, cancellationToken);
    }

    private void EnsureAdmin()
    {
        if (!_currentUserService.IsAdmin)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.ForbiddenAccess,
                "Access denied. Administrator role required.",
                403);
        }
    }
}
