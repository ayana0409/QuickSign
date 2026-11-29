using FluentValidation;
using QuickSign.Application.Contracts.DTOs.ApiKeys;
using QuickSign.Domain.Shared.ApiKeys;

namespace QuickSign.Application.Validators;

public sealed class CreateApiKeyRequestValidator : AbstractValidator<CreateApiKeyRequestDto>
{
    private static readonly HashSet<string> AllowedScopes = new(StringComparer.OrdinalIgnoreCase)
    {
        "sign",
        "verify"
    };

    public CreateApiKeyRequestValidator()
    {
        RuleFor(x => x.Name)
            .NotEmpty().WithMessage("API Key friendly name is required.")
            .MaximumLength(ApiKeyConsts.MaxNameLength)
            .WithMessage($"API Key name cannot exceed {ApiKeyConsts.MaxNameLength} characters.");

        RuleFor(x => x.Scopes)
            .NotEmpty().WithMessage("Scopes cannot be empty.")
            .MaximumLength(ApiKeyConsts.MaxScopesLength)
            .WithMessage($"Scopes cannot exceed {ApiKeyConsts.MaxScopesLength} characters.")
            .Must(HaveValidScopes)
            .WithMessage("Scopes may only contain 'sign' and/or 'verify' separated by commas.");

        RuleFor(x => x.ExpiresAt)
            .Must(exp => !exp.HasValue || exp.Value > DateTimeOffset.UtcNow)
            .WithMessage("Expiration timestamp must be in the future.");
    }

    private static bool HaveValidScopes(string? scopes)
    {
        if (string.IsNullOrWhiteSpace(scopes))
        {
            return false;
        }

        var parts = scopes.Split(',', StringSplitOptions.TrimEntries);
        return parts.Length > 0 && parts.All(p => !string.IsNullOrWhiteSpace(p) && AllowedScopes.Contains(p));
    }
}
