using Microsoft.EntityFrameworkCore;
using QuickSign.Domain.Documents;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared.Documents;

namespace QuickSign.EntityFrameworkCore.Repositories;

/// <summary>
/// Entity Framework Core repository implementation for SignedDocument aggregate root and verification audit logs.
/// </summary>
public sealed class EfCoreSignedDocumentRepository : ISignedDocumentRepository
{
    private readonly QuickSignDbContext _dbContext;

    public EfCoreSignedDocumentRepository(QuickSignDbContext dbContext)
    {
        _dbContext = dbContext;
    }

    public Task<SignedDocument?> GetByIdAsync(Guid id, CancellationToken cancellationToken = default)
    {
        return _dbContext.SignedDocuments
            .FirstOrDefaultAsync(x => x.Id == id, cancellationToken);
    }

    public Task<SignedDocument?> GetByCodeAsync(string documentCode, CancellationToken cancellationToken = default)
    {
        var targetCode = new DocumentCode(documentCode);
        return _dbContext.SignedDocuments
            .FirstOrDefaultAsync(x => x.DocumentCode == targetCode, cancellationToken);
    }

    public async Task<IReadOnlyList<SignedDocument>> GetListByUserIdAsync(
        string userId,
        int skipCount = 0,
        int maxResultCount = 20,
        CancellationToken cancellationToken = default)
    {
        return await _dbContext.SignedDocuments
            .AsNoTracking()
            .Where(x => x.UserId == userId)
            .OrderByDescending(x => x.CreatedAt)
            .Skip(skipCount)
            .Take(maxResultCount)
            .ToListAsync(cancellationToken);
    }

    public Task<int> GetCountByUserIdAsync(string userId, CancellationToken cancellationToken = default)
    {
        return _dbContext.SignedDocuments
            .CountAsync(x => x.UserId == userId, cancellationToken);
    }

    public async Task<IReadOnlyList<VerificationLog>> GetVerificationLogsAsync(
        Guid signedDocumentId,
        int skipCount = 0,
        int maxResultCount = 50,
        CancellationToken cancellationToken = default)
    {
        return await _dbContext.VerificationLogs
            .AsNoTracking()
            .Where(x => x.SignedDocumentId == signedDocumentId)
            .OrderByDescending(x => x.VerifiedAt)
            .Skip(skipCount)
            .Take(maxResultCount)
            .ToListAsync(cancellationToken);
    }

    public async Task<SystemDocumentStats> GetSystemStatsAsync(CancellationToken cancellationToken = default)
    {
        // Aggregate counters directly in SQL to avoid loading SignedDocuments rows into .NET memory.
        var stats = await _dbContext.SignedDocuments
            .AsNoTracking()
            .GroupBy(_ => 1)
            .Select(g => new SystemDocumentStats(
                g.Count(),
                g.Sum(x => x.TotalVerifyCount),
                g.Sum(x => x.UniqueVerifyCount),
                g.Sum(x => x.TamperedAlertCount)))
            .FirstOrDefaultAsync(cancellationToken);

        return stats ?? new SystemDocumentStats(0, 0, 0, 0);
    }

    public async Task<SystemDocumentStats> GetUserStatsAsync(string userId, CancellationToken cancellationToken = default)
    {
        // Aggregate per-user document metrics directly in SQL rather than materializing all SignedDocuments rows.
        var stats = await _dbContext.SignedDocuments
            .AsNoTracking()
            .Where(x => x.UserId == userId)
            .GroupBy(_ => 1)
            .Select(g => new SystemDocumentStats(
                g.Count(),
                g.Sum(x => x.TotalVerifyCount),
                g.Sum(x => x.UniqueVerifyCount),
                g.Sum(x => x.TamperedAlertCount)))
            .FirstOrDefaultAsync(cancellationToken);

        return stats ?? new SystemDocumentStats(0, 0, 0, 0);
    }

    public async Task<StorageSummaryStats> GetStorageSummaryAsync(CancellationToken cancellationToken = default)
    {
        // Aggregate PDF binary storage distribution directly in PostgreSQL without loading entities.
        var summary = await _dbContext.SignedDocuments
            .AsNoTracking()
            .Where(x => x.DocType == DocumentType.Pdf)
            .GroupBy(_ => 1)
            .Select(g => new StorageSummaryStats(
                g.Count(),
                g.Count(x => x.StoragePath != null && x.StoragePath != ""),
                g.Count(x => x.StoragePath == null || x.StoragePath == "")))
            .FirstOrDefaultAsync(cancellationToken);

        return summary ?? new StorageSummaryStats(0, 0, 0);
    }

    public Task<int> CountCleanupCandidatesAsync(
        DateTimeOffset cutoffUtc,
        string? search = null,
        CancellationToken cancellationToken = default)
    {
        return BuildCleanupQuery(cutoffUtc, search, excludeIds: null)
            .CountAsync(cancellationToken);
    }

    public async Task<IReadOnlyList<SignedDocument>> GetCleanupCandidatesAsync(
        DateTimeOffset cutoffUtc,
        string? search = null,
        int maxResultCount = 20,
        IReadOnlyCollection<Guid>? excludeIds = null,
        CancellationToken cancellationToken = default)
    {
        var normalizedMax = Math.Clamp(maxResultCount, 1, 200);

        return await BuildCleanupQuery(cutoffUtc, search, excludeIds)
            .OrderBy(x => x.CreatedAt)
            .ThenBy(x => x.Id)
            .Take(normalizedMax)
            .ToListAsync(cancellationToken);
    }

    public Task<int> ClearStoragePathsAsync(
        IReadOnlyCollection<Guid> documentIds,
        CancellationToken cancellationToken = default)
    {
        if (documentIds == null || documentIds.Count == 0)
        {
            return Task.FromResult(0);
        }

        // Execute a single bulk SQL UPDATE inside the caller's PostgreSQL transaction.
        return _dbContext.SignedDocuments
            .Where(x => documentIds.Contains(x.Id))
            .ExecuteUpdateAsync(
                setters => setters.SetProperty(x => x.StoragePath, (string?)null),
                cancellationToken);
    }

    private IQueryable<SignedDocument> BuildCleanupQuery(
        DateTimeOffset cutoffUtc,
        string? search,
        IReadOnlyCollection<Guid>? excludeIds)
    {
        var query = _dbContext.SignedDocuments
            .AsNoTracking()
            .Where(x =>
                x.DocType == DocumentType.Pdf &&
                x.StoragePath != null &&
                x.StoragePath != "" &&
                x.CreatedAt <= cutoffUtc);

        if (excludeIds is { Count: > 0 })
        {
            query = query.Where(x => !excludeIds.Contains(x.Id));
        }

        if (!string.IsNullOrWhiteSpace(search))
        {
            var term = search.Trim();
            var normalizedTerm = term.ToLowerInvariant();
            var upperTerm = term.ToUpperInvariant();
            var exactCode = new DocumentCode(upperTerm);

            query = query.Where(x =>
                x.DocumentCode == exactCode ||
                x.UserId.ToLower().Contains(normalizedTerm) ||
                x.DocumentName.ToLower().Contains(normalizedTerm));
        }

        return query;
    }

    public async Task InsertAsync(SignedDocument document, CancellationToken cancellationToken = default)
    {
        await _dbContext.SignedDocuments.AddAsync(document, cancellationToken);
    }

    public async Task InsertVerificationLogAsync(VerificationLog log, CancellationToken cancellationToken = default)
    {
        await _dbContext.VerificationLogs.AddAsync(log, cancellationToken);
    }

    public void Update(SignedDocument document)
    {
        _dbContext.SignedDocuments.Update(document);
    }
}
