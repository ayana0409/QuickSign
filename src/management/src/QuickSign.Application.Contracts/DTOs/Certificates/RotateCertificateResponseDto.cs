namespace QuickSign.Application.Contracts.DTOs.Certificates;

public sealed class RotateCertificateResponseDto
{
    public Guid RevokedCertificateId { get; set; }
    public CertificateResponseDto NewDefaultCertificate { get; set; } = default!;
}
