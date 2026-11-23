namespace QuickSign.Domain.Documents;

/// <summary>
/// Immutable aggregate projection representing platform-wide document signing and verification counters.
/// </summary>
public sealed record SystemDocumentStats(
    int TotalSignedDocuments,
    int TotalVerifications,
    int UniqueVerifications,
    int TamperedAlerts
);
