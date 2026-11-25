using QuickSign.Application.Contracts.DTOs.Certificates;

namespace QuickSign.Application.Contracts.Services;

public interface ICertificateAppService
{
    Task<CertificateResponseDto> IssueCertificateAsync(IssueCertificateRequestDto request, CancellationToken cancellationToken = default);
    Task RevokeCertificateAsync(Guid certificateId, RevokeCertificateRequestDto request, CancellationToken cancellationToken = default);
    Task<CertificateResponseDto> SetDefaultCertificateAsync(Guid certificateId, CancellationToken cancellationToken = default);
    Task<RotateCertificateResponseDto> RotateDefaultCertificateAsync(Guid certificateId, RotateCertificateRequestDto request, CancellationToken cancellationToken = default);
    Task<CertificateResponseDto> UpdateAppearanceAsync(Guid certificateId, UpdateCertificateAppearanceRequestDto request, CancellationToken cancellationToken = default);
    Task<CertificateResponseDto?> EnsureDefaultCertificateAsync(
        string userId,
        string? userName = null,
        string? email = null,
        CancellationToken cancellationToken = default);
    Task<IReadOnlyList<CertificateResponseDto>> GetMyCertificatesAsync(CancellationToken cancellationToken = default);
    Task<CertificateResponseDto> GetByIdAsync(Guid certificateId, CancellationToken cancellationToken = default);
}
