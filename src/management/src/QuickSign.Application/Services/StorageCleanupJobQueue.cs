using System.Collections.Concurrent;
using System.Text.Json;
using System.Threading.Channels;
using Microsoft.Extensions.Logging;
using QuickSign.Application.Contracts.DTOs.Admin;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Shared;

namespace QuickSign.Application.Services;

/// <summary>
/// Singleton in-process bounded queue + Redis-backed job status store (TTL 24h) with in-memory fallback.
/// Enforces single active cleanup job at a time to prevent concurrent S3/DB race conditions.
/// </summary>
public sealed class StorageCleanupJobQueue : IStorageCleanupJobQueue
{
    private const string JobKeyPrefix = "qs:admin:cleanup:job:";
    private const string LatestJobKey = "qs:admin:cleanup:latest";
    private static readonly TimeSpan JobStatusTtl = TimeSpan.FromHours(24);
    private static readonly JsonSerializerOptions JsonOptions = new(JsonSerializerDefaults.Web);

    private readonly Channel<StorageCleanupWorkItem> _channel;
    private readonly ICacheService _cacheService;
    private readonly ILogger<StorageCleanupJobQueue> _logger;
    private readonly SemaphoreSlim _activeLock = new(1, 1);
    private readonly ConcurrentDictionary<Guid, StorageCleanupJobStatusDto> _memoryStore = new();

    private Guid? _activeJobId;
    private Guid? _lastJobId;

    public StorageCleanupJobQueue(
        ICacheService cacheService,
        ILogger<StorageCleanupJobQueue> logger)
    {
        _cacheService = cacheService;
        _logger = logger;
        _channel = Channel.CreateBounded<StorageCleanupWorkItem>(new BoundedChannelOptions(16)
        {
            FullMode = BoundedChannelFullMode.Wait,
            SingleReader = true,
            SingleWriter = false
        });
    }

    public async Task<StorageCleanupJobStatusDto> EnqueueAsync(
        int olderThanDays,
        string? search,
        DateTimeOffset cutoffUtc,
        int totalCandidates,
        string triggeredByUserId,
        CancellationToken cancellationToken = default)
    {
        await _activeLock.WaitAsync(cancellationToken);
        try
        {
            if (_activeJobId.HasValue)
            {
                throw new BusinessException(
                    QuickSignDomainErrorCodes.StorageCleanupAlreadyRunning,
                    "A storage cleanup background job is already running.",
                    409,
                    new Dictionary<string, object>
                    {
                        ["activeJobId"] = _activeJobId.Value
                    });
            }

            var jobId = Guid.NewGuid();
            var status = new StorageCleanupJobStatusDto
            {
                JobId = jobId,
                Status = StorageCleanupJobStates.Queued,
                OlderThanDays = olderThanDays,
                Search = search,
                CutoffUtc = cutoffUtc,
                TotalCandidates = totalCandidates,
                ProcessedCount = 0,
                DeletedCount = 0,
                FailedCount = 0,
                DbSyncPendingCount = 0,
                CreatedAtUtc = DateTimeOffset.UtcNow,
                TriggeredByUserId = triggeredByUserId
            };

            _activeJobId = jobId;
            _lastJobId = jobId;
            await PersistJobAsync(status, cancellationToken);

            var workItem = new StorageCleanupWorkItem(jobId, olderThanDays, search, cutoffUtc, triggeredByUserId);
            await _channel.Writer.WriteAsync(workItem, cancellationToken);

            return status;
        }
        finally
        {
            _activeLock.Release();
        }
    }

    public ValueTask<StorageCleanupWorkItem> DequeueAsync(CancellationToken cancellationToken)
    {
        return _channel.Reader.ReadAsync(cancellationToken);
    }

    public async Task<StorageCleanupJobStatusDto?> GetJobAsync(Guid jobId, CancellationToken cancellationToken = default)
    {
        var cached = await TryReadFromCacheAsync(BuildJobKey(jobId), cancellationToken);
        if (cached != null)
        {
            _memoryStore[jobId] = cached;
            return cached;
        }

        return _memoryStore.TryGetValue(jobId, out var memStatus) ? memStatus : null;
    }

    public async Task<StorageCleanupJobStatusDto?> GetActiveJobAsync(CancellationToken cancellationToken = default)
    {
        var activeId = _activeJobId;
        if (!activeId.HasValue)
        {
            return null;
        }

        var job = await GetJobAsync(activeId.Value, cancellationToken);
        if (job != null && (job.Status == StorageCleanupJobStates.Queued || job.Status == StorageCleanupJobStates.Running))
        {
            return job;
        }

        return null;
    }

    public async Task<StorageCleanupJobStatusDto?> GetLastJobAsync(CancellationToken cancellationToken = default)
    {
        var cached = await TryReadFromCacheAsync(LatestJobKey, cancellationToken);
        if (cached != null)
        {
            _memoryStore[cached.JobId] = cached;
            return cached;
        }

        var lastId = _lastJobId;
        if (lastId.HasValue && _memoryStore.TryGetValue(lastId.Value, out var memStatus))
        {
            return memStatus;
        }

        return null;
    }

    public async Task UpdateJobAsync(StorageCleanupJobStatusDto status, CancellationToken cancellationToken = default)
    {
        _lastJobId = status.JobId;
        await PersistJobAsync(status, cancellationToken);
    }

    public void ReleaseActiveJob(Guid jobId)
    {
        _activeLock.Wait();
        try
        {
            if (_activeJobId == jobId)
            {
                _activeJobId = null;
            }
        }
        finally
        {
            _activeLock.Release();
        }
    }

    private async Task PersistJobAsync(StorageCleanupJobStatusDto status, CancellationToken cancellationToken)
    {
        _memoryStore[status.JobId] = status;
        var json = JsonSerializer.Serialize(status, JsonOptions);

        try
        {
            await _cacheService.SetStringAsync(BuildJobKey(status.JobId), json, JobStatusTtl, cancellationToken);
            await _cacheService.SetStringAsync(LatestJobKey, json, JobStatusTtl, cancellationToken);
        }
        catch (Exception ex)
        {
            // Degrade gracefully to in-memory status if Redis is temporarily unavailable.
            _logger.LogWarning(ex, "Unable to persist storage cleanup job {JobId} status to Redis. Continuing with in-memory fallback.", status.JobId);
        }
    }

    private async Task<StorageCleanupJobStatusDto?> TryReadFromCacheAsync(string key, CancellationToken cancellationToken)
    {
        try
        {
            var raw = await _cacheService.GetStringAsync(key, cancellationToken);
            if (string.IsNullOrWhiteSpace(raw))
            {
                return null;
            }

            return JsonSerializer.Deserialize<StorageCleanupJobStatusDto>(raw, JsonOptions);
        }
        catch (Exception ex)
        {
            _logger.LogWarning(ex, "Unable to read storage cleanup status key '{Key}' from Redis. Falling back to memory.", key);
            return null;
        }
    }

    private static string BuildJobKey(Guid jobId) => $"{JobKeyPrefix}{jobId:N}";
}
