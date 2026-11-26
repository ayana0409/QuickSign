using QuickSign.Application.Contracts.DTOs.Admin;

namespace QuickSign.Application.Contracts.Services;

/// <summary>
/// Immutable work item enqueued for background S3 storage cleanup execution.
/// </summary>
public sealed record StorageCleanupWorkItem(
    Guid JobId,
    int OlderThanDays,
    string? Search,
    DateTimeOffset CutoffUtc,
    string TriggeredByUserId);

/// <summary>
/// Manages single-active-job queuing and real-time job status persistence for S3 storage cleanup.
/// </summary>
public interface IStorageCleanupJobQueue
{
    Task<StorageCleanupJobStatusDto> EnqueueAsync(
        int olderThanDays,
        string? search,
        DateTimeOffset cutoffUtc,
        int totalCandidates,
        string triggeredByUserId,
        CancellationToken cancellationToken = default);

    ValueTask<StorageCleanupWorkItem> DequeueAsync(CancellationToken cancellationToken);

    Task<StorageCleanupJobStatusDto?> GetJobAsync(Guid jobId, CancellationToken cancellationToken = default);

    Task<StorageCleanupJobStatusDto?> GetActiveJobAsync(CancellationToken cancellationToken = default);

    Task<StorageCleanupJobStatusDto?> GetLastJobAsync(CancellationToken cancellationToken = default);

    Task UpdateJobAsync(StorageCleanupJobStatusDto status, CancellationToken cancellationToken = default);

    void ReleaseActiveJob(Guid jobId);
}
