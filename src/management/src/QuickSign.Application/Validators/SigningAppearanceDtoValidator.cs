using FluentValidation;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Domain.Certificates;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Validators;

public sealed class SigningAppearanceDtoValidator : AbstractValidator<SigningAppearanceDto>
{
    public SigningAppearanceDtoValidator()
    {
        RuleFor(x => x.PaperSize)
            .IsInEnum()
            .WithMessage("Unsupported paper size.");

        RuleFor(x => x.Mode)
            .IsInEnum()
            .WithMessage("Unsupported signing appearance mode.");

        When(x => x.PaperSize == PaperSizeType.Custom, () =>
        {
            RuleFor(x => x.CustomPaper)
                .NotNull()
                .WithMessage("Custom paper dimensions are required when paperSize is CUSTOM.");

            When(x => x.CustomPaper is not null, () =>
            {
                RuleFor(x => x.CustomPaper!.WidthPt)
                    .InclusiveBetween(SigningAppearance.MinCustomPaperPt, SigningAppearance.MaxCustomPaperPt);

                RuleFor(x => x.CustomPaper!.HeightPt)
                    .InclusiveBetween(SigningAppearance.MinCustomPaperPt, SigningAppearance.MaxCustomPaperPt);
            });
        });

        When(x => x.Coordinate is not null, () =>
        {
            RuleFor(x => x.Coordinate!.PageTarget)
                .Must(v => string.IsNullOrWhiteSpace(v) || string.Equals(v.Trim(), "LAST", StringComparison.OrdinalIgnoreCase))
                .WithMessage("Coordinate pageTarget must be 'LAST'.");

            RuleFor(x => x.Coordinate!.XRatio)
                .InclusiveBetween(0, 1);

            RuleFor(x => x.Coordinate!.YRatio)
                .InclusiveBetween(0, 1);

            RuleFor(x => x.Coordinate!.WidthPt)
                .InclusiveBetween(SigningAppearance.MinBoxWidthPt, SigningAppearance.MaxBoxWidthPt);

            RuleFor(x => x.Coordinate!.HeightPt)
                .InclusiveBetween(SigningAppearance.MinBoxHeightPt, SigningAppearance.MaxBoxHeightPt);
        });

        When(x => x.Margin is not null, () =>
        {
            RuleFor(x => x.Margin!.Edge)
                .IsInEnum();

            RuleFor(x => x.Margin!.PageScope)
                .IsInEnum();

            RuleFor(x => x.Margin!.OffsetPt)
                .InclusiveBetween(SigningAppearance.MinMarginOffsetPt, SigningAppearance.MaxMarginOffsetPt);
        });
    }
}
