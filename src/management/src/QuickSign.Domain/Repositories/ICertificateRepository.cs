using QuickSign.Domain.Certificates;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Domain.Repositories;

/// <summary>
/// Repository abstraction for Certificate aggregate roots.
/// </summary>
public interface ICertificateRepository
{
    Task<Certificate?> GetByIdAsync(Guid id, CancellationToken cancellationToken = default);
    Task<Certificate?> GetBySerialNumberAsync(string serialNumber, CancellationToken cancellationToken = default);
    Task<Certificate?> FindDefaultActiveByUserIdAsync(string userId, CancellationToken cancellationToken = default);
    Task<Certificate?> FindLatestActiveNeverExpiringByUserIdAsync(
        string userId,
        Guid? excludeCertificateId = null,
        CancellationToken cancellationToken = default);
    Task<IReadOnlyList<Certificate>> GetListByUserIdAsync(string userId, CancellationToken cancellationToken = default);
    Task<int> CountActiveByUserIdAsync(string userId, CancellationToken cancellationToken = default);
    Task<int> CountAllActiveAsync(CancellationToken cancellationToken = default);
    Task<IReadOnlyList<Certificate>> GetPagedListAsync(
        CertificateStatusType? status = null,
        string? search = null,
        int skipCount = 0,
        int maxResultCount = 20,
        CancellationToken cancellationToken = default);
    Task<int> GetTotalCountAsync(
        CertificateStatusType? status = null,
        string? search = null,
        CancellationToken cancellationToken = default);
    Task InsertAsync(Certificate certificate, CancellationToken cancellationToken = default);
    void Update(Certificate certificate);
}
