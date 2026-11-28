using Microsoft.EntityFrameworkCore;
using QuickSign.Domain.Certificates;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.EntityFrameworkCore.Repositories;

/// <summary>
/// Entity Framework Core repository implementation for Certificate aggregate root.
/// Uses .AsNoTracking() on read operations for optimal memory and query throughput.
/// </summary>
public sealed class EfCoreCertificateRepository : ICertificateRepository
{
    private readonly QuickSignDbContext _dbContext;

    public EfCoreCertificateRepository(QuickSignDbContext dbContext)
    {
        _dbContext = dbContext;
    }

    public Task<Certificate?> GetByIdAsync(Guid id, CancellationToken cancellationToken = default)
    {
        return _dbContext.Certificates
            .FirstOrDefaultAsync(x => x.Id == id, cancellationToken);
    }

    public Task<Certificate?> GetBySerialNumberAsync(string serialNumber, CancellationToken cancellationToken = default)
    {
        return _dbContext.Certificates
            .FirstOrDefaultAsync(x => x.SerialNumber == serialNumber, cancellationToken);
    }

    public Task<Certificate?> FindDefaultActiveByUserIdAsync(string userId, CancellationToken cancellationToken = default)
    {
        return _dbContext.Certificates
            .FirstOrDefaultAsync(
                x => x.UserId == userId && x.IsDefault && x.Status == CertificateStatusType.Active,
                cancellationToken);
    }

    public Task<Certificate?> FindLatestActiveNeverExpiringByUserIdAsync(
        string userId,
        Guid? excludeCertificateId = null,
        CancellationToken cancellationToken = default)
    {
        var query = _dbContext.Certificates
            .Where(x => x.UserId == userId && x.Status == CertificateStatusType.Active && x.NeverExpires);

        if (excludeCertificateId.HasValue)
        {
            query = query.Where(x => x.Id != excludeCertificateId.Value);
        }

        return query
            .OrderByDescending(x => x.CreatedAt)
            .FirstOrDefaultAsync(cancellationToken);
    }

    public async Task<IReadOnlyList<Certificate>> GetListByUserIdAsync(string userId, CancellationToken cancellationToken = default)
    {
        return await _dbContext.Certificates
            .AsNoTracking()
            .Where(x => x.UserId == userId)
            .OrderByDescending(x => x.CreatedAt)
            .ToListAsync(cancellationToken);
    }

    public Task<int> CountActiveByUserIdAsync(string userId, CancellationToken cancellationToken = default)
    {
        var now = DateTimeOffset.UtcNow;
        return _dbContext.Certificates
            .CountAsync(
                x => x.UserId == userId &&
                     x.Status == CertificateStatusType.Active &&
                     (x.NeverExpires || x.ExpiresAt > now),
                cancellationToken);
    }

    public Task<int> CountAllActiveAsync(CancellationToken cancellationToken = default)
    {
        var now = DateTimeOffset.UtcNow;
        return _dbContext.Certificates
            .CountAsync(
                x => x.Status == CertificateStatusType.Active &&
                     (x.NeverExpires || x.ExpiresAt > now),
                cancellationToken);
    }

    public async Task<IReadOnlyList<Certificate>> GetPagedListAsync(
        CertificateStatusType? status = null,
        string? search = null,
        int skipCount = 0,
        int maxResultCount = 20,
        CancellationToken cancellationToken = default)
    {
        var query = ApplyAdminFilter(_dbContext.Certificates.AsNoTracking(), status, search);

        return await query
            .OrderByDescending(x => x.CreatedAt)
            .Skip(skipCount)
            .Take(maxResultCount)
            .ToListAsync(cancellationToken);
    }

    public Task<int> GetTotalCountAsync(
        CertificateStatusType? status = null,
        string? search = null,
        CancellationToken cancellationToken = default)
    {
        var query = ApplyAdminFilter(_dbContext.Certificates.AsNoTracking(), status, search);
        return query.CountAsync(cancellationToken);
    }

    private static IQueryable<Certificate> ApplyAdminFilter(
        IQueryable<Certificate> query,
        CertificateStatusType? status,
        string? search)
    {
        if (status.HasValue)
        {
            var now = DateTimeOffset.UtcNow;
            query = status.Value switch
            {
                CertificateStatusType.Active => query.Where(x =>
                    x.Status == CertificateStatusType.Active &&
                    (x.NeverExpires || x.ExpiresAt > now)),
                CertificateStatusType.Expired => query.Where(x =>
                    x.Status == CertificateStatusType.Expired ||
                    (x.Status == CertificateStatusType.Active && !x.NeverExpires && x.ExpiresAt <= now)),
                _ => query.Where(x => x.Status == status.Value)
            };
        }

        if (!string.IsNullOrWhiteSpace(search))
        {
            var term = search.Trim();
            var normalizedTerm = term.ToLowerInvariant();
            if (Guid.TryParse(term, out var certGuid))
            {
                query = query.Where(x =>
                    x.Id == certGuid ||
                    x.SubjectName.ToLower().Contains(normalizedTerm) ||
                    x.SerialNumber.ToLower().Contains(normalizedTerm) ||
                    x.UserId.ToLower().Contains(normalizedTerm) ||
                    (x.OwnerUserName != null && x.OwnerUserName.ToLower().Contains(normalizedTerm)) ||
                    (x.OwnerEmail != null && x.OwnerEmail.ToLower().Contains(normalizedTerm)));
            }
            else
            {
                query = query.Where(x =>
                    x.SubjectName.ToLower().Contains(normalizedTerm) ||
                    x.SerialNumber.ToLower().Contains(normalizedTerm) ||
                    x.UserId.ToLower().Contains(normalizedTerm) ||
                    (x.OwnerUserName != null && x.OwnerUserName.ToLower().Contains(normalizedTerm)) ||
                    (x.OwnerEmail != null && x.OwnerEmail.ToLower().Contains(normalizedTerm)));
            }
        }

        return query;
    }

    public async Task InsertAsync(Certificate certificate, CancellationToken cancellationToken = default)
    {
        await _dbContext.Certificates.AddAsync(certificate, cancellationToken);
    }

    public void Update(Certificate certificate)
    {
        _dbContext.Certificates.Update(certificate);
    }
}
