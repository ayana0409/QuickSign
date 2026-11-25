namespace QuickSign.Application.Contracts.DTOs.Certificates;

public sealed class UpdateCertificateAppearanceRequestDto
{
    public SigningAppearanceDto SigningAppearance { get; set; } = new();
}
