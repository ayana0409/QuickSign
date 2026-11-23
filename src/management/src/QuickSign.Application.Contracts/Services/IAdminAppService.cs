using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Contracts.Services;

public interface IAdminAppService
{
    Task<DashboardOverviewStatsDto> GetSystemOverviewStatsAsync(CancellationToken cancellationToken = default);
    Task<AdminCertificateListResponseDto> GetCertificatesAsync(
        CertificateStatusType? status = null,
        string? search = null,
        int skipCount = 0,
        int maxResultCount = 20,
        CancellationToken cancellationToken = default);
    Task RevokeAnyCertificateAsync(Guid certificateId, RevokeCertificateRequestDto request, CancellationToken cancellationToken = default);
}
