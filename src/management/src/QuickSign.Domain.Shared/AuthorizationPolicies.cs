namespace QuickSign.Domain.Shared;

/// <summary>
/// Centralized authorization policy names shared across HttpApi controllers and Host configuration.
/// </summary>
public static class AuthorizationPolicies
{
    public const string AdminOnly = "AdminOnly";
}
