namespace QuickSign.Application.Contracts.DTOs.Certificates;

/// <summary>
/// Paginated response DTO for platform-wide certificate administration.
/// </summary>
public sealed class AdminCertificateListResponseDto
{
    public IReadOnlyList<CertificateResponseDto> Items { get; set; } = [];
    public int TotalCount { get; set; }
}
