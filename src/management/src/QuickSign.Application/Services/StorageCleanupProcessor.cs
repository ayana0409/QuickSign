using Microsoft.Extensions.Logging;
using QuickSign.Application.Contracts.DTOs.Admin;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Domain.Repositories;

namespace QuickSign.Application.Services;

/// <summary>
/// Executes a storage cleanup job in micro-batches (20 files per batch):
/// 1) Deletes PDF objects from Garage S3 via Go gRPC first.
/// 2) Updates PostgreSQL storage_path = NULL in a single transaction ONLY for S3-confirmed deleted paths.
/// 3) Retries DB transaction commit up to 3 times with exponential backoff on transient failures.
/// 4) Leaves failed S3 files untouched and records dbSyncPendingCount for idempotent reconciliation.
/// </summary>
public sealed class StorageCleanupProcessor
{
    public const int MicroBatchSize = 20;

    private static readonly TimeSpan[] DefaultDbRetryDelays =
    [
        TimeSpan.FromMilliseconds(500),
        TimeSpan.FromMilliseconds(1000),
        TimeSpan.FromMilliseconds(2000)
    ];

    private readonly ISignedDocumentRepository _signedDocumentRepository;
    private readonly IUnitOfWork _unitOfWork;
    private readonly ICryptoEngineGrpcService _cryptoEngineGrpcService;
    private readonly IStorageCleanupJobQueue _jobQueue;
    private readonly ILogger<StorageCleanupProcessor> _logger;
    private readonly TimeSpan[] _dbRetryDelays;

    public StorageCleanupProcessor(
        ISignedDocumentRepository signedDocumentRepository,
        IUnitOfWork unitOfWork,
        ICryptoEngineGrpcService cryptoEngineGrpcService,
        IStorageCleanupJobQueue jobQueue,
        ILogger<StorageCleanupProcessor> logger,
        TimeSpan[]? dbRetryDelays = null)
    {
        _signedDocumentRepository = signedDocumentRepository;
        _unitOfWork = unitOfWork;
        _cryptoEngineGrpcService = cryptoEngineGrpcService;
        _jobQueue = jobQueue;
        _logger = logger;
        _dbRetryDelays = dbRetryDelays ?? DefaultDbRetryDelays;
    }

    public async Task ProcessJobAsync(StorageCleanupWorkItem workItem, CancellationToken cancellationToken)
    {
        var current = await _jobQueue.GetJobAsync(workItem.JobId, cancellationToken)
            ?? new StorageCleanupJobStatusDto
            {
                JobId = workItem.JobId,
                Status = StorageCleanupJobStates.Queued,
                OlderThanDays = workItem.OlderThanDays,
                Search = workItem.Search,
                CutoffUtc = workItem.CutoffUtc,
                CreatedAtUtc = DateTimeOffset.UtcNow,
                TriggeredByUserId = workItem.TriggeredByUserId
            };

        var startedAt = DateTimeOffset.UtcNow;
        current = CloneWith(current, status: StorageCleanupJobStates.Running, startedAtUtc: startedAt);
        await _jobQueue.UpdateJobAsync(current, cancellationToken);

        var skippedIds = new HashSet<Guid>();
        var processedCount = 0;
        var deletedCount = 0;
        var failedCount = 0;
        var dbSyncPendingCount = 0;

        try
        {
            while (!cancellationToken.IsCancellationRequested)
            {
                var candidates = await _signedDocumentRepository.GetCleanupCandidatesAsync(
                    workItem.CutoffUtc,
                    workItem.Search,
                    MicroBatchSize,
                    skippedIds,
                    cancellationToken);

                if (candidates.Count == 0)
                {
                    break;
                }

                var storagePaths = candidates
                    .Where(c => !string.IsNullOrWhiteSpace(c.StoragePath))
                    .Select(c => c.StoragePath!)
                    .Distinct(StringComparer.Ordinal)
                    .ToArray();

                // Step 1: Delete binary PDFs from S3 first via Go Crypto Engine gRPC.
                var grpcResult = await _cryptoEngineGrpcService.DeleteSignedDocumentsAsync(storagePaths, cancellationToken);
                var deletedPathsSet = new HashSet<string>(grpcResult.DeletedPaths, StringComparer.Ordinal);

                var deletedIds = new List<Guid>(candidates.Count);
                foreach (var doc in candidates)
                {
                    if (!string.IsNullOrWhiteSpace(doc.StoragePath) && deletedPathsSet.Contains(doc.StoragePath))
                    {
                        deletedIds.Add(doc.Id);
                    }
                    else
                    {
                        // S3 deletion failed for this object: skip DB update and keep storage_path intact.
                        skippedIds.Add(doc.Id);
                        failedCount++;
                    }
                }

                // Step 2: Update DB storage_path = NULL in 1 PostgreSQL transaction ONLY for S3-deleted files.
                if (deletedIds.Count > 0)
                {
                    var dbSynced = await TryClearStoragePathsWithRetryAsync(workItem.JobId, deletedIds, cancellationToken);
                    if (dbSynced)
                    {
                        deletedCount += deletedIds.Count;
                    }
                    else
                    {
                        // DB commit failed after all retries; transaction rolled back and storage_path remains set.
                        // Next cleanup run will self-heal because S3 treats NoSuchKey/404 as idempotent success.
                        foreach (var id in deletedIds)
                        {
                            skippedIds.Add(id);
                        }
                        dbSyncPendingCount += deletedIds.Count;
                    }
                }

                processedCount += candidates.Count;
                current = CloneWith(
                    current,
                    status: StorageCleanupJobStates.Running,
                    processedCount: processedCount,
                    deletedCount: deletedCount,
                    failedCount: failedCount,
                    dbSyncPendingCount: dbSyncPendingCount);
                await _jobQueue.UpdateJobAsync(current, cancellationToken);
            }

            var hasWarnings = failedCount > 0 || dbSyncPendingCount > 0;
            var finalStatus = hasWarnings
                ? StorageCleanupJobStates.CompletedWithWarnings
                : StorageCleanupJobStates.Completed;

            string? warningMessage = null;
            if (dbSyncPendingCount > 0)
            {
                warningMessage = $"{dbSyncPendingCount} file(s) deleted from S3 are pending DB sync and will self-heal on the next cleanup run.";
            }
            else if (failedCount > 0)
            {
                warningMessage = $"{failedCount} file(s) could not be deleted from S3 and were skipped safely.";
            }

            current = CloneWith(
                current,
                status: finalStatus,
                processedCount: processedCount,
                deletedCount: deletedCount,
                failedCount: failedCount,
                dbSyncPendingCount: dbSyncPendingCount,
                errorMessage: warningMessage,
                completedAtUtc: DateTimeOffset.UtcNow);
            await _jobQueue.UpdateJobAsync(current, cancellationToken);
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            _logger.LogWarning("Storage cleanup job {JobId} was cancelled due to host shutdown.", workItem.JobId);
            current = CloneWith(
                current,
                status: StorageCleanupJobStates.Failed,
                processedCount: processedCount,
                deletedCount: deletedCount,
                failedCount: failedCount,
                dbSyncPendingCount: dbSyncPendingCount,
                errorMessage: "Cleanup job was interrupted by server shutdown.",
                completedAtUtc: DateTimeOffset.UtcNow);
            await _jobQueue.UpdateJobAsync(current, CancellationToken.None);
        }
        catch (Exception ex)
        {
            _logger.LogError(ex, "Storage cleanup job {JobId} failed unexpectedly.", workItem.JobId);
            current = CloneWith(
                current,
                status: StorageCleanupJobStates.Failed,
                processedCount: processedCount,
                deletedCount: deletedCount,
                failedCount: failedCount,
                dbSyncPendingCount: dbSyncPendingCount,
                errorMessage: ex.Message,
                completedAtUtc: DateTimeOffset.UtcNow);
            await _jobQueue.UpdateJobAsync(current, CancellationToken.None);
        }
        finally
        {
            _jobQueue.ReleaseActiveJob(workItem.JobId);
        }
    }

    private async Task<bool> TryClearStoragePathsWithRetryAsync(
        Guid jobId,
        IReadOnlyCollection<Guid> deletedIds,
        CancellationToken cancellationToken)
    {
        var maxAttempts = _dbRetryDelays.Length + 1;
        for (var attempt = 1; attempt <= maxAttempts; attempt++)
        {
            try
            {
                await _unitOfWork.ExecuteInTransactionAsync(async ct =>
                {
                    await _signedDocumentRepository.ClearStoragePathsAsync(deletedIds, ct);
                }, cancellationToken);

                return true;
            }
            catch (Exception ex) when (attempt < maxAttempts && !cancellationToken.IsCancellationRequested)
            {
                var delay = _dbRetryDelays[attempt - 1];
                _logger.LogWarning(
                    ex,
                    "DB transaction commit failed after S3 deletion in job {JobId} (attempt {Attempt}/{MaxAttempts}, count={Count}). Retrying in {DelayMs}ms.",
                    jobId, attempt, maxAttempts, deletedIds.Count, delay.TotalMilliseconds);

                if (delay > TimeSpan.Zero)
                {
                    await Task.Delay(delay, cancellationToken);
                }
            }
            catch (Exception ex)
            {
                _logger.LogError(
                    ex,
                    "DB transaction commit failed permanently after {Attempts} attempts in job {JobId}. Affected DocumentIds pending idempotent reconciliation: {DocumentIds}",
                    attempt, jobId, string.Join(",", deletedIds));
                return false;
            }
        }

        return false;
    }

    private static StorageCleanupJobStatusDto CloneWith(
        StorageCleanupJobStatusDto source,
        string? status = null,
        int? processedCount = null,
        int? deletedCount = null,
        int? failedCount = null,
        int? dbSyncPendingCount = null,
        string? errorMessage = null,
        DateTimeOffset? startedAtUtc = null,
        DateTimeOffset? completedAtUtc = null)
    {
        return new StorageCleanupJobStatusDto
        {
            JobId = source.JobId,
            Status = status ?? source.Status,
            OlderThanDays = source.OlderThanDays,
            Search = source.Search,
            CutoffUtc = source.CutoffUtc,
            TotalCandidates = source.TotalCandidates,
            ProcessedCount = processedCount ?? source.ProcessedCount,
            DeletedCount = deletedCount ?? source.DeletedCount,
            FailedCount = failedCount ?? source.FailedCount,
            DbSyncPendingCount = dbSyncPendingCount ?? source.DbSyncPendingCount,
            ErrorMessage = errorMessage ?? source.ErrorMessage,
            CreatedAtUtc = source.CreatedAtUtc,
            StartedAtUtc = startedAtUtc ?? source.StartedAtUtc,
            CompletedAtUtc = completedAtUtc ?? source.CompletedAtUtc,
            TriggeredByUserId = source.TriggeredByUserId
        };
    }
}
