using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Contracts.DTOs.Certificates;

public sealed class RotateCertificateRequestDto
{
    public DateTimeOffset? InvalidatedFrom { get; set; }
    public string? Reason { get; set; }
    public KeyAlgorithmType? Algorithm { get; set; }
    public string? SubjectName { get; set; }
}
