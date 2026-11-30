using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Application.Mappings;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;

namespace QuickSign.Application.Services;

/// <summary>
/// Application service providing signed document metadata lookup and verification audit history.
/// </summary>
public sealed class DocumentAppService : IDocumentAppService
{
    private readonly ISignedDocumentRepository _signedDocumentRepository;
    private readonly ICurrentUserService _currentUserService;

    public DocumentAppService(
        ISignedDocumentRepository signedDocumentRepository,
        ICurrentUserService currentUserService)
    {
        _signedDocumentRepository = signedDocumentRepository;
        _currentUserService = currentUserService;
    }

    public async Task<IReadOnlyList<SignedDocumentDto>> GetMyDocumentsAsync(
        int skipCount = 0,
        int maxResultCount = 20,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var normalizedSkip = Math.Max(0, skipCount);
        var normalizedMax = Math.Clamp(maxResultCount, 1, 100);
        var documents = await _signedDocumentRepository.GetListByUserIdAsync(userId, normalizedSkip, normalizedMax, cancellationToken);
        return documents.ToDtoList();
    }

    public Task<int> GetMyDocumentsCountAsync(CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        return _signedDocumentRepository.GetCountByUserIdAsync(userId, cancellationToken);
    }

    public async Task<SignedDocumentDto> GetByIdAsync(Guid id, CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var document = await _signedDocumentRepository.GetByIdAsync(id, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.DocumentNotFound,
                "Document not found.",
                404);

        if (document.UserId != userId && !_currentUserService.IsAdmin)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.ForbiddenAccess,
                "You are not authorized to view this document.",
                403);
        }

        return document.ToDto();
    }

    public async Task<PublicDocumentLookupDto> GetByCodeAsync(string documentCode, CancellationToken cancellationToken = default)
    {
        var document = await _signedDocumentRepository.GetByCodeAsync(documentCode, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.DocumentNotFound,
                "Document not found with the specified code.",
                404);

        return document.ToPublicLookupDto();
    }

    public async Task<IReadOnlyList<VerificationLogDto>> GetVerificationHistoryAsync(
        Guid documentId,
        int skipCount = 0,
        int maxResultCount = 50,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var document = await _signedDocumentRepository.GetByIdAsync(documentId, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.DocumentNotFound,
                "Document not found.",
                404);

        if (document.UserId != userId && !_currentUserService.IsAdmin)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.ForbiddenAccess,
                "You are not authorized to view verification history for this document.",
                403);
        }

        var normalizedSkip = Math.Max(0, skipCount);
        var normalizedMax = Math.Clamp(maxResultCount, 1, 100);
        var logs = await _signedDocumentRepository.GetVerificationLogsAsync(documentId, normalizedSkip, normalizedMax, cancellationToken);
        return logs.ToDtoList();
    }
}
