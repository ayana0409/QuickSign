using QuickSign.Application.Contracts.Services;
using QuickSign.Application.Services;

namespace QuickSign.HttpApi.Host.BackgroundServices;

/// <summary>
/// Long-running ASP.NET Core BackgroundService consuming queued admin S3 storage cleanup jobs.
/// Creates a fresh DI scope per job so EF Core DbContext instances remain short-lived and thread-safe.
/// </summary>
public sealed class StorageCleanupBackgroundService : BackgroundService
{
    private readonly IStorageCleanupJobQueue _jobQueue;
    private readonly IServiceScopeFactory _scopeFactory;
    private readonly ILogger<StorageCleanupBackgroundService> _logger;

    public StorageCleanupBackgroundService(
        IStorageCleanupJobQueue jobQueue,
        IServiceScopeFactory scopeFactory,
        ILogger<StorageCleanupBackgroundService> logger)
    {
        _jobQueue = jobQueue;
        _scopeFactory = scopeFactory;
        _logger = logger;
    }

    protected override async Task ExecuteAsync(CancellationToken stoppingToken)
    {
        _logger.LogInformation("StorageCleanupBackgroundService started and listening for queued cleanup jobs.");

        while (!stoppingToken.IsCancellationRequested)
        {
            StorageCleanupWorkItem workItem;
            try
            {
                workItem = await _jobQueue.DequeueAsync(stoppingToken);
            }
            catch (OperationCanceledException) when (stoppingToken.IsCancellationRequested)
            {
                break;
            }

            try
            {
                using var scope = _scopeFactory.CreateScope();
                var processor = scope.ServiceProvider.GetRequiredService<StorageCleanupProcessor>();
                await processor.ProcessJobAsync(workItem, stoppingToken);
            }
            catch (Exception ex)
            {
                _logger.LogError(ex, "Unhandled error while executing background storage cleanup job {JobId}.", workItem.JobId);
                _jobQueue.ReleaseActiveJob(workItem.JobId);
            }
        }

        _logger.LogInformation("StorageCleanupBackgroundService stopped.");
    }
}
