namespace QuickSign.Domain.Documents;

/// <summary>
/// Read-only aggregate metrics describing PDF binary storage distribution across S3.
/// </summary>
public sealed record StorageSummaryStats(
    int TotalPdfDocuments,
    int StoredPdfDocuments,
    int PurgedPdfDocuments);
