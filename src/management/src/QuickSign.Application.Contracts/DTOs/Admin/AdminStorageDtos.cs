namespace QuickSign.Application.Contracts.DTOs.Admin;

/// <summary>
/// Canonical SCREAMING_SNAKE_CASE lifecycle states for background S3 storage cleanup jobs.
/// </summary>
public static class StorageCleanupJobStates
{
    public const string Queued = "QUEUED";
    public const string Running = "RUNNING";
    public const string Completed = "COMPLETED";
    public const string CompletedWithWarnings = "COMPLETED_WITH_WARNINGS";
    public const string Failed = "FAILED";
}

/// <summary>
/// Result returned by Go Crypto Engine gRPC batch S3 deletion.
/// </summary>
public sealed class DeleteSignedDocumentsResultDto
{
    public bool Success { get; init; }
    public IReadOnlyList<string> DeletedPaths { get; init; } = [];
    public IReadOnlyList<string> FailedPaths { get; init; } = [];
    public string? ErrorMessage { get; init; }
}

/// <summary>
/// Request payload for previewing or enqueuing an admin S3 PDF cleanup job.
/// </summary>
public sealed class StorageCleanupRequestDto
{
    /// <summary>
    /// Minimum age in days for signed PDF documents to be eligible (0..3650; 0 selects all stored documents).
    /// </summary>
    public int OlderThanDays { get; init; } = 90;

    /// <summary>
    /// Optional case-insensitive filter matching userId, documentName, or documentCode.
    /// </summary>
    public string? Search { get; init; }

    /// <summary>
    /// Maximum number of sample rows returned during Dry-Run preview (1..50, default 20).
    /// </summary>
    public int PreviewLimit { get; init; } = 20;
}

/// <summary>
/// Sample document row shown to administrators before confirming S3 cleanup.
/// </summary>
public sealed class StorageCleanupCandidateDto
{
    public Guid Id { get; init; }
    public string DocumentCode { get; init; } = string.Empty;
    public string DocumentName { get; init; } = string.Empty;
    public string UserId { get; init; } = string.Empty;
    public string StoragePath { get; init; } = string.Empty;
    public DateTimeOffset CreatedAt { get; init; }
    public int TotalVerifyCount { get; init; }
}

/// <summary>
/// Dry-Run preview response listing total eligible PDF count and oldest sample documents.
/// </summary>
public sealed class StorageCleanupPreviewResponseDto
{
    public int OlderThanDays { get; init; }
    public DateTimeOffset CutoffUtc { get; init; }
    public int TotalMatchedCount { get; init; }
    public IReadOnlyList<StorageCleanupCandidateDto> SampleItems { get; init; } = [];
}

/// <summary>
/// Real-time progress snapshot for an asynchronous storage cleanup job.
/// </summary>
public sealed class StorageCleanupJobStatusDto
{
    public Guid JobId { get; init; }
    public string Status { get; init; } = StorageCleanupJobStates.Queued;
    public int OlderThanDays { get; init; }
    public string? Search { get; init; }
    public DateTimeOffset CutoffUtc { get; init; }
    public int TotalCandidates { get; init; }
    public int ProcessedCount { get; init; }
    public int DeletedCount { get; init; }
    public int FailedCount { get; init; }
    public int DbSyncPendingCount { get; init; }
    public string? ErrorMessage { get; init; }
    public DateTimeOffset CreatedAtUtc { get; init; }
    public DateTimeOffset? StartedAtUtc { get; init; }
    public DateTimeOffset? CompletedAtUtc { get; init; }
    public string TriggeredByUserId { get; init; } = string.Empty;
}

/// <summary>
/// Summary KPIs for S3 PDF storage plus active/latest background cleanup job snapshots.
/// </summary>
public sealed class AdminStorageSummaryDto
{
    public int TotalPdfDocuments { get; init; }
    public int StoredPdfDocuments { get; init; }
    public int PurgedPdfDocuments { get; init; }
    public StorageCleanupJobStatusDto? ActiveJob { get; init; }
    public StorageCleanupJobStatusDto? LastJob { get; init; }
}
