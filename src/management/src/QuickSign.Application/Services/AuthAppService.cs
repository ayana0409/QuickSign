using System.Text;
using System.Text.Json;
using Microsoft.Extensions.Logging;
using QuickSign.Application.Contracts.DTOs.Auth;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;

namespace QuickSign.Application.Services;

/// <summary>
/// Application service implementing user authentication workflows via external SSO Identity integration.
/// Ensures each user gets a non-expiring default signing certificate upon first login.
/// </summary>
public sealed class AuthAppService : IAuthAppService
{
    private readonly ISsoIdentityService _ssoIdentityService;
    private readonly ICertificateAppService _certificateAppService;
    private readonly ILogger<AuthAppService> _logger;

    public AuthAppService(
        ISsoIdentityService ssoIdentityService,
        ICertificateAppService certificateAppService,
        ILogger<AuthAppService> logger)
    {
        _ssoIdentityService = ssoIdentityService;
        _certificateAppService = certificateAppService;
        _logger = logger;
    }

    public async Task<AuthTokenResponseDto> LoginAsync(LoginRequestDto request, CancellationToken cancellationToken = default)
    {
        var tokenDto = await _ssoIdentityService.LoginAsync(request, cancellationToken);

        // Best-effort auto-provisioning using identity claims from the newly issued access token
        try
        {
            var claims = TryReadJwtClaims(tokenDto.AccessToken);
            if (!string.IsNullOrWhiteSpace(claims.UserId))
            {
                await _certificateAppService.EnsureDefaultCertificateAsync(
                    claims.UserId,
                    claims.UserName,
                    claims.Email,
                    cancellationToken);
            }
        }
        catch (Exception ex)
        {
            _logger.LogWarning(ex, "Best-effort default certificate auto-provisioning failed during login.");
        }

        return tokenDto;
    }

    public Task RegisterAsync(RegisterRequestDto request, CancellationToken cancellationToken = default)
    {
        return _ssoIdentityService.RegisterAsync(request, cancellationToken);
    }

    public Task<AuthTokenResponseDto> RefreshTokenAsync(string refreshToken, CancellationToken cancellationToken = default)
    {
        return _ssoIdentityService.RefreshTokenAsync(refreshToken, cancellationToken);
    }

    private static (string? UserId, string? UserName, string? Email) TryReadJwtClaims(string? jwt)
    {
        if (string.IsNullOrWhiteSpace(jwt))
        {
            return (null, null, null);
        }

        var parts = jwt.Split('.');
        if (parts.Length < 2)
        {
            return (null, null, null);
        }

        var payloadBase64 = parts[1]
            .Replace('-', '+')
            .Replace('_', '/');
        switch (payloadBase64.Length % 4)
        {
            case 2:
                payloadBase64 += "==";
                break;
            case 3:
                payloadBase64 += "=";
                break;
        }

        var payloadBytes = Convert.FromBase64String(payloadBase64);
        using var doc = JsonDocument.Parse(payloadBytes);
        var root = doc.RootElement;

        var userId = GetStringClaim(root, "sub") ?? GetStringClaim(root, "nameid");
        var userName = GetStringClaim(root, "preferred_username") ?? GetStringClaim(root, "name");
        var email = GetStringClaim(root, "email");

        return (userId, userName, email);
    }

    private static string? GetStringClaim(JsonElement root, string claimName)
    {
        return root.TryGetProperty(claimName, out var prop) && prop.ValueKind == JsonValueKind.String
            ? prop.GetString()
            : null;
    }
}
