using QuickSign.Domain.Shared.Documents;

namespace QuickSign.Application.Contracts.DTOs.Documents;

/// <summary>
/// Sanitized public-facing document metadata returned by anonymous document code lookup endpoints,
/// intentionally omitting internal identifiers (UserId, CertificateId, ApiKeyId) and S3 StoragePath.
/// </summary>
public sealed class PublicDocumentLookupDto
{
    public string DocumentCode { get; set; } = default!;
    public string DocumentName { get; set; } = default!;
    public DocumentType DocType { get; set; }
    public DateTimeOffset CreatedAt { get; set; }
    public int TotalVerifyCount { get; set; }
}
