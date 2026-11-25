using FluentValidation;
using QuickSign.Application.Contracts.DTOs.Certificates;

namespace QuickSign.Application.Validators;

public sealed class UpdateCertificateAppearanceRequestValidator : AbstractValidator<UpdateCertificateAppearanceRequestDto>
{
    public UpdateCertificateAppearanceRequestValidator()
    {
        RuleFor(x => x.SigningAppearance)
            .NotNull()
            .WithMessage("SigningAppearance configuration is required.")
            .SetValidator(new SigningAppearanceDtoValidator());
    }
}
