using AutoMapper;
using QuickSign.Application.Contracts.DTOs.Admin;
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
/// Application service handling platform administrator tasks, system-wide analytics, and background S3 storage cleanup.
/// </summary>
public sealed class AdminAppService : IAdminAppService
{
    private const int MinOlderThanDays = 0;
    private const int MaxOlderThanDays = 3650;

    private readonly ICertificateAppService _certificateAppService;
    private readonly ISignedDocumentRepository _signedDocumentRepository;
    private readonly ICertificateRepository _certificateRepository;
    private readonly IApiKeyRepository _apiKeyRepository;
    private readonly IStorageCleanupJobQueue _storageCleanupJobQueue;
    private readonly ICurrentUserService _currentUserService;
    private readonly IMapper _mapper;

    public AdminAppService(
        ICertificateAppService certificateAppService,
        ISignedDocumentRepository signedDocumentRepository,
        ICertificateRepository certificateRepository,
        IApiKeyRepository apiKeyRepository,
        IStorageCleanupJobQueue storageCleanupJobQueue,
        ICurrentUserService currentUserService,
        IMapper mapper)
    {
        _certificateAppService = certificateAppService;
        _signedDocumentRepository = signedDocumentRepository;
        _certificateRepository = certificateRepository;
        _apiKeyRepository = apiKeyRepository;
        _storageCleanupJobQueue = storageCleanupJobQueue;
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

    public async Task<AdminStorageSummaryDto> GetStorageSummaryAsync(CancellationToken cancellationToken = default)
    {
        EnsureAdmin();

        var stats = await _signedDocumentRepository.GetStorageSummaryAsync(cancellationToken);
        var activeJob = await _storageCleanupJobQueue.GetActiveJobAsync(cancellationToken);
        var lastJob = await _storageCleanupJobQueue.GetLastJobAsync(cancellationToken);

        return new AdminStorageSummaryDto
        {
            TotalPdfDocuments = stats.TotalPdfDocuments,
            StoredPdfDocuments = stats.StoredPdfDocuments,
            PurgedPdfDocuments = stats.PurgedPdfDocuments,
            ActiveJob = activeJob,
            LastJob = lastJob
        };
    }

    public async Task<StorageCleanupPreviewResponseDto> PreviewStorageCleanupAsync(
        StorageCleanupRequestDto input,
        CancellationToken cancellationToken = default)
    {
        EnsureAdmin();
        ValidateCleanupInput(input);

        var normalizedSearch = NormalizeSearch(input.Search);
        var previewLimit = Math.Clamp(input.PreviewLimit <= 0 ? 20 : input.PreviewLimit, 1, 50);
        var cutoffUtc = DateTimeOffset.UtcNow.AddDays(-input.OlderThanDays);

        var totalMatched = await _signedDocumentRepository.CountCleanupCandidatesAsync(
            cutoffUtc,
            normalizedSearch,
            cancellationToken);

        var candidates = totalMatched == 0
            ? []
            : await _signedDocumentRepository.GetCleanupCandidatesAsync(
                cutoffUtc,
                normalizedSearch,
                previewLimit,
                excludeIds: null,
                cancellationToken);

        return new StorageCleanupPreviewResponseDto
        {
            OlderThanDays = input.OlderThanDays,
            CutoffUtc = cutoffUtc,
            TotalMatchedCount = totalMatched,
            SampleItems = candidates.Select(doc => new StorageCleanupCandidateDto
            {
                Id = doc.Id,
                DocumentCode = doc.DocumentCode.Value,
                DocumentName = doc.DocumentName,
                UserId = doc.UserId,
                StoragePath = doc.StoragePath ?? string.Empty,
                CreatedAt = doc.CreatedAt,
                TotalVerifyCount = doc.TotalVerifyCount
            }).ToArray()
        };
    }

    public async Task<StorageCleanupJobStatusDto> EnqueueStorageCleanupAsync(
        StorageCleanupRequestDto input,
        CancellationToken cancellationToken = default)
    {
        EnsureAdmin();
        ValidateCleanupInput(input);

        var normalizedSearch = NormalizeSearch(input.Search);
        var cutoffUtc = DateTimeOffset.UtcNow.AddDays(-input.OlderThanDays);
        var totalCandidates = await _signedDocumentRepository.CountCleanupCandidatesAsync(
            cutoffUtc,
            normalizedSearch,
            cancellationToken);

        var triggeredBy = string.IsNullOrWhiteSpace(_currentUserService.UserId)
            ? "admin"
            : _currentUserService.UserId!;

        return await _storageCleanupJobQueue.EnqueueAsync(
            input.OlderThanDays,
            normalizedSearch,
            cutoffUtc,
            totalCandidates,
            triggeredBy,
            cancellationToken);
    }

    public async Task<StorageCleanupJobStatusDto> GetStorageCleanupJobAsync(
        Guid jobId,
        CancellationToken cancellationToken = default)
    {
        EnsureAdmin();

        var job = await _storageCleanupJobQueue.GetJobAsync(jobId, cancellationToken);
        if (job == null)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.DocumentNotFound,
                $"Storage cleanup job '{jobId}' was not found or has expired.",
                404);
        }

        return job;
    }

    private static void ValidateCleanupInput(StorageCleanupRequestDto? input)
    {
        if (input == null || input.OlderThanDays < MinOlderThanDays || input.OlderThanDays > MaxOlderThanDays)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidPayload,
                $"olderThanDays must be between {MinOlderThanDays} and {MaxOlderThanDays}.",
                400);
        }
    }

    private static string? NormalizeSearch(string? search)
    {
        return string.IsNullOrWhiteSpace(search) ? null : search.Trim();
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
