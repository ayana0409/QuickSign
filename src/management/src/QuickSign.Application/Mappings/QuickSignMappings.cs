using QuickSign.Application.Contracts.DTOs.ApiKeys;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Domain.ApiKeys;
using QuickSign.Domain.Certificates;
using QuickSign.Domain.Documents;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Mappings;

/// <summary>
/// Compile-time safe static mapping extensions between Domain entities and Application Contracts DTOs.
/// </summary>
public static class QuickSignMappings
{
    public static CertificateResponseDto ToDto(this Certificate source)
    {
        var effectiveStatus =
            source.Status == CertificateStatusType.Active && !source.NeverExpires && source.ExpiresAt <= DateTimeOffset.UtcNow
                ? CertificateStatusType.Expired
                : source.Status;

        return new CertificateResponseDto
        {
            Id = source.Id,
            UserId = source.UserId,
            OwnerUserName = source.OwnerUserName,
            OwnerEmail = source.OwnerEmail,
            SubjectName = source.SubjectName,
            SerialNumber = source.SerialNumber,
            Algorithm = source.Algorithm,
            PublicKeyPem = source.PublicKeyPem,
            VaultKeyPath = source.VaultKeyPath,
            Status = effectiveStatus,
            IsDefault = source.IsDefault,
            NeverExpires = source.NeverExpires,
            SigningAppearance = source.SigningAppearance.ToDto(),
            RevokedAt = source.Revocation?.RevokedAt,
            InvalidatedFrom = source.Revocation?.InvalidatedFrom,
            RevokedReason = source.Revocation?.Reason,
            ExpiresAt = source.ExpiresAt,
            CreatedAt = source.CreatedAt
        };
    }

    public static IReadOnlyList<CertificateResponseDto> ToDtoList(this IEnumerable<Certificate> sources)
        => sources.Select(static s => s.ToDto()).ToList();

    public static SigningAppearanceDto ToDto(this SigningAppearance? source)
    {
        if (source is null)
        {
            return new SigningAppearanceDto();
        }

        return new SigningAppearanceDto
        {
            PaperSize = source.PaperSize,
            CustomPaper = source.CustomPaper?.ToDto(),
            Mode = source.Mode,
            Coordinate = source.Coordinate?.ToDto(),
            Margin = source.Margin?.ToDto(),
            IncludeVerifyLink = source.IncludeVerifyLink
        };
    }

    public static CustomPaperDimensionsDto ToDto(this CustomPaperDimensions source)
        => new()
        {
            WidthPt = source.WidthPt,
            HeightPt = source.HeightPt
        };

    public static CoordinatePlacementDto ToDto(this CoordinatePlacement source)
        => new()
        {
            PageTarget = source.PageTarget,
            XRatio = source.XRatio,
            YRatio = source.YRatio,
            WidthPt = source.WidthPt,
            HeightPt = source.HeightPt
        };

    public static MarginPlacementDto ToDto(this MarginPlacement source)
        => new()
        {
            Edge = source.Edge,
            OffsetPt = source.OffsetPt,
            PageScope = source.PageScope,
            ShowQr = source.ShowQr
        };

    public static ApiKeyItemDto ToDto(this ApiKey source)
        => new()
        {
            Id = source.Id,
            Name = source.Name,
            KeyPrefix = source.KeyPrefix,
            Scopes = source.Scopes,
            IsActive = source.IsActive,
            LastUsedAt = source.LastUsedAt,
            ExpiresAt = source.ExpiresAt,
            CreatedAt = source.CreatedAt
        };

    public static IReadOnlyList<ApiKeyItemDto> ToDtoList(this IEnumerable<ApiKey> sources)
        => sources.Select(static s => s.ToDto()).ToList();

    public static SignedDocumentDto ToDto(this SignedDocument source)
        => new()
        {
            Id = source.Id,
            DocumentCode = source.DocumentCode.Value,
            UserId = source.UserId,
            CertificateId = source.CertificateId,
            ApiKeyId = source.ApiKeyId,
            DocType = source.DocType,
            DocumentName = source.DocumentName,
            OriginalHash = source.OriginalHash.Value,
            SignedHash = source.SignedHash.Value,
            StoragePath = source.StoragePath,
            TotalVerifyCount = source.TotalVerifyCount,
            UniqueVerifyCount = source.UniqueVerifyCount,
            TamperedAlertCount = source.TamperedAlertCount,
            LastVerifiedAt = source.LastVerifiedAt,
            CreatedAt = source.CreatedAt
        };

    public static IReadOnlyList<SignedDocumentDto> ToDtoList(this IEnumerable<SignedDocument> sources)
        => sources.Select(static s => s.ToDto()).ToList();

    public static PublicDocumentLookupDto ToPublicLookupDto(this SignedDocument source)
        => new()
        {
            DocumentCode = source.DocumentCode.Value,
            DocumentName = source.DocumentName,
            DocType = source.DocType,
            CreatedAt = source.CreatedAt,
            TotalVerifyCount = source.TotalVerifyCount
        };

    public static VerificationLogDto ToDto(this VerificationLog source)
        => new()
        {
            Id = source.Id,
            SignedDocumentId = source.SignedDocumentId,
            SubmittedHash = source.SubmittedHash.Value,
            VerificationMethod = source.VerificationMethod,
            ApiKeyId = source.ApiKeyId,
            VerifierIp = source.VerifierIp,
            UserAgent = source.UserAgent,
            IsValid = source.IsValid,
            ValidationStatus = source.ValidationStatus,
            VerifiedAt = source.VerifiedAt
        };

    public static IReadOnlyList<VerificationLogDto> ToDtoList(this IEnumerable<VerificationLog> sources)
        => sources.Select(static s => s.ToDto()).ToList();
}
