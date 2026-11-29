using QuickSign.Domain.Exceptions;
using QuickSign.Domain.SeedWork;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Domain.Certificates;

/// <summary>
/// Digital Certificate Aggregate Root managing identity, cryptographic keys, and lifecycle status.
/// </summary>
public sealed class Certificate : AggregateRoot<Guid>
{
    public string UserId { get; private set; } = default!;
    public string? OwnerUserName { get; private set; }
    public string? OwnerEmail { get; private set; }
    public string SubjectName { get; private set; } = default!;
    public string SerialNumber { get; private set; } = default!;
    public KeyAlgorithmType Algorithm { get; private set; }
    public string PublicKeyPem { get; private set; } = default!;
    public string VaultKeyPath { get; private set; } = default!;
    public CertificateStatusType Status { get; private set; }
    public bool IsDefault { get; private set; }
    public bool NeverExpires { get; private set; }
    public SigningAppearance SigningAppearance { get; private set; } = SigningAppearance.CreateDefault();
    public RevocationInfo? Revocation { get; private set; }
    public DateTimeOffset ExpiresAt { get; private set; }
    public DateTimeOffset CreatedAt { get; private set; }

    /// <summary>
    /// Parameterless constructor required by Entity Framework Core.
    /// </summary>
    private Certificate() { }

    /// <summary>
    /// Internal constructor invoked exclusively via ICertificateManager domain service.
    /// </summary>
    internal Certificate(
        Guid id,
        string userId,
        string subjectName,
        string serialNumber,
        KeyAlgorithmType algorithm,
        string publicKeyPem,
        string vaultKeyPath,
        DateTimeOffset expiresAt,
        string? ownerUserName = null,
        string? ownerEmail = null,
        bool neverExpires = false,
        bool isDefault = false,
        SigningAppearance? signingAppearance = null) : base(id)
    {
        if (string.IsNullOrWhiteSpace(userId))
            throw new ArgumentException("UserId cannot be empty.", nameof(userId));

        if (string.IsNullOrWhiteSpace(subjectName))
            throw new ArgumentException("SubjectName cannot be empty.", nameof(subjectName));

        if (string.IsNullOrWhiteSpace(serialNumber))
            throw new ArgumentException("SerialNumber cannot be empty.", nameof(serialNumber));

        if (string.IsNullOrWhiteSpace(publicKeyPem))
            throw new ArgumentException("PublicKeyPem cannot be empty.", nameof(publicKeyPem));

        if (string.IsNullOrWhiteSpace(vaultKeyPath))
            throw new ArgumentException("VaultKeyPath cannot be empty.", nameof(vaultKeyPath));

        if (isDefault && !neverExpires)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertDefaultMustNotExpire,
                "Only non-expiring certificates can be set as default.",
                400);
        }

        UserId = userId.Trim();
        OwnerUserName = string.IsNullOrWhiteSpace(ownerUserName) ? null : ownerUserName.Trim();
        OwnerEmail = string.IsNullOrWhiteSpace(ownerEmail) ? null : ownerEmail.Trim();
        SubjectName = subjectName.Trim();
        SerialNumber = serialNumber.Trim();
        Algorithm = algorithm;
        PublicKeyPem = publicKeyPem.Trim();
        VaultKeyPath = vaultKeyPath.Trim();
        Status = CertificateStatusType.Active;
        NeverExpires = neverExpires;
        IsDefault = isDefault;
        SigningAppearance = signingAppearance ?? SigningAppearance.CreateDefault();
        CreatedAt = DateTimeOffset.UtcNow;
        ExpiresAt = neverExpires ? CertificateConsts.NeverExpiresUtc : expiresAt;
    }

    /// <summary>
    /// Revokes the certificate with an explicit invalidation timestamp and reason.
    /// </summary>
    /// <param name="invalidatedFrom">The point in time from which signatures are deemed invalid.</param>
    /// <param name="reason">Human-readable reason for certificate revocation.</param>
    public void Revoke(DateTimeOffset invalidatedFrom, string? reason)
    {
        if (Status == CertificateStatusType.Revoked)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertAlreadyRevoked,
                "Certificate has already been revoked.",
                400);
        }

        if (invalidatedFrom < CreatedAt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidRevocationTimestamp,
                "Invalidation timestamp cannot be earlier than certificate creation time.",
                400);
        }

        if (invalidatedFrom > DateTimeOffset.UtcNow.AddSeconds(5))
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidRevocationTimestamp,
                "Invalidation timestamp cannot be in the future.",
                400);
        }

        Status = CertificateStatusType.Revoked;
        IsDefault = false;
        Revocation = new RevocationInfo(DateTimeOffset.UtcNow, invalidatedFrom, reason);
    }

    /// <summary>
    /// Marks this certificate as the user's default signing certificate.
    /// </summary>
    public void MarkAsDefault()
    {
        if (Status != CertificateStatusType.Active)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertInactive,
                "Only active certificates can be set as default.",
                400);
        }

        if (!NeverExpires)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertDefaultMustNotExpire,
                "Only non-expiring certificates can be set as default.",
                400);
        }

        IsDefault = true;
    }

    /// <summary>
    /// Clears the default flag from this certificate.
    /// </summary>
    public void UnmarkAsDefault()
    {
        IsDefault = false;
    }

    /// <summary>
    /// Updates the PDF visual signing appearance configuration for future signing operations.
    /// Does not retroactively alter any previously signed documents.
    /// </summary>
    public void UpdateSigningAppearance(SigningAppearance signingAppearance)
    {
        ArgumentNullException.ThrowIfNull(signingAppearance);

        if (Status != CertificateStatusType.Active || (!NeverExpires && DateTimeOffset.UtcNow >= ExpiresAt))
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertInactive,
                "Only active and non-expired certificates can update their signing appearance.",
                400);
        }

        SigningAppearance = signingAppearance;
    }

    /// <summary>
    /// Marks the certificate as expired if current time exceeds expiration boundary.
    /// </summary>
    public void CheckAndMarkExpired()
    {
        if (!NeverExpires && Status == CertificateStatusType.Active && DateTimeOffset.UtcNow >= ExpiresAt)
        {
            Status = CertificateStatusType.Expired;
            IsDefault = false;
        }
    }
}
