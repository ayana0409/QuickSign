using FluentAssertions;
using Microsoft.Extensions.Logging.Abstractions;
using Moq;
using QuickSign.Application.Contracts.DTOs.Admin;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Application.Services;
using QuickSign.Domain.Documents;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Documents;
using Xunit;

namespace QuickSign.Application.Tests.Admin;

public class StorageCleanupProcessorTests
{
    private readonly Mock<ISignedDocumentRepository> _repoMock = new();
    private readonly Mock<IUnitOfWork> _uowMock = new();
    private readonly Mock<ICryptoEngineGrpcService> _grpcMock = new();
    private readonly Mock<ICacheService> _cacheMock = new();

    private StorageCleanupJobQueue CreateQueue()
    {
        return new StorageCleanupJobQueue(_cacheMock.Object, NullLogger<StorageCleanupJobQueue>.Instance);
    }

    private StorageCleanupProcessor CreateProcessor(IStorageCleanupJobQueue queue)
    {
        return new StorageCleanupProcessor(
            _repoMock.Object,
            _uowMock.Object,
            _grpcMock.Object,
            queue,
            NullLogger<StorageCleanupProcessor>.Instance,
            dbRetryDelays: [TimeSpan.Zero, TimeSpan.Zero, TimeSpan.Zero]);
    }

    private static SignedDocument CreatePdfDoc(string code, string path)
    {
        return new SignedDocument(
            Guid.NewGuid(),
            new DocumentCode(code),
            "user-01",
            Guid.NewGuid(),
            null,
            DocumentType.Pdf,
            $"{code}.pdf",
            new Sha256Hash(new string('a', 64)),
            new Sha256Hash(new string('b', 64)),
            "sig",
            path);
    }

    [Fact]
    public async Task Queue_WhenSecondCleanupEnqueuedWhileFirstIsActive_ShouldThrow409AlreadyRunning()
    {
        var queue = CreateQueue();
        var first = await queue.EnqueueAsync(90, null, DateTimeOffset.UtcNow.AddDays(-90), 10, "admin-1");

        var act = () => queue.EnqueueAsync(90, null, DateTimeOffset.UtcNow.AddDays(-90), 10, "admin-1");

        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.StorageCleanupAlreadyRunning);
        ex.Which.HttpStatus.Should().Be(409);
        ex.Which.Details.Should().ContainKey("activeJobId");
        ex.Which.Details!["activeJobId"].Should().Be(first.JobId);
    }

    [Fact]
    public async Task ProcessJobAsync_WhenAllS3DeletesAndDbTransactionSucceed_ShouldCompleteCleanly()
    {
        var queue = CreateQueue();
        var doc1 = CreatePdfDoc("DOC-2026-0001", "quicksign/signed/u1/DOC-2026-0001.pdf");
        var doc2 = CreatePdfDoc("DOC-2026-0002", "quicksign/signed/u1/DOC-2026-0002.pdf");

        var cutoff = DateTimeOffset.UtcNow.AddDays(-90);
        var queued = await queue.EnqueueAsync(90, null, cutoff, 2, "admin-1");
        var workItem = await queue.DequeueAsync(CancellationToken.None);

        var fetchCall = 0;
        _repoMock
            .Setup(r => r.GetCleanupCandidatesAsync(cutoff, null, StorageCleanupProcessor.MicroBatchSize, It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(() => ++fetchCall == 1 ? new[] { doc1, doc2 } : Array.Empty<SignedDocument>());

        _grpcMock
            .Setup(g => g.DeleteSignedDocumentsAsync(It.IsAny<IReadOnlyCollection<string>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(new DeleteSignedDocumentsResultDto
            {
                Success = true,
                DeletedPaths = [doc1.StoragePath!, doc2.StoragePath!],
                FailedPaths = []
            });

        _uowMock
            .Setup(u => u.ExecuteInTransactionAsync(It.IsAny<Func<CancellationToken, Task>>(), It.IsAny<CancellationToken>()))
            .Returns((Func<CancellationToken, Task> action, CancellationToken ct) => action(ct));

        _repoMock
            .Setup(r => r.ClearStoragePathsAsync(It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(2);

        var processor = CreateProcessor(queue);
        await processor.ProcessJobAsync(workItem, CancellationToken.None);

        var finalStatus = await queue.GetJobAsync(queued.JobId);
        finalStatus.Should().NotBeNull();
        finalStatus!.Status.Should().Be(StorageCleanupJobStates.Completed);
        finalStatus.ProcessedCount.Should().Be(2);
        finalStatus.DeletedCount.Should().Be(2);
        finalStatus.FailedCount.Should().Be(0);
        finalStatus.DbSyncPendingCount.Should().Be(0);
        (await queue.GetActiveJobAsync()).Should().BeNull();
    }

    [Fact]
    public async Task ProcessJobAsync_WhenS3PartiallyFails_ShouldOnlyUpdateDbForDeletedFilesAndSkipFailed()
    {
        var queue = CreateQueue();
        var docOk = CreatePdfDoc("DOC-2026-OK01", "quicksign/signed/u1/DOC-2026-OK01.pdf");
        var docFail = CreatePdfDoc("DOC-2026-FAIL", "quicksign/signed/u1/DOC-2026-FAIL.pdf");

        var cutoff = DateTimeOffset.UtcNow.AddDays(-90);
        var queued = await queue.EnqueueAsync(90, null, cutoff, 2, "admin-1");
        var workItem = await queue.DequeueAsync(CancellationToken.None);

        var fetchCall = 0;
        _repoMock
            .Setup(r => r.GetCleanupCandidatesAsync(cutoff, null, StorageCleanupProcessor.MicroBatchSize, It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(() => ++fetchCall == 1 ? new[] { docOk, docFail } : Array.Empty<SignedDocument>());

        _grpcMock
            .Setup(g => g.DeleteSignedDocumentsAsync(It.IsAny<IReadOnlyCollection<string>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(new DeleteSignedDocumentsResultDto
            {
                Success = false,
                DeletedPaths = [docOk.StoragePath!],
                FailedPaths = [docFail.StoragePath!],
                ErrorMessage = "1 failed"
            });

        IReadOnlyCollection<Guid>? updatedIds = null;
        _uowMock
            .Setup(u => u.ExecuteInTransactionAsync(It.IsAny<Func<CancellationToken, Task>>(), It.IsAny<CancellationToken>()))
            .Returns((Func<CancellationToken, Task> action, CancellationToken ct) => action(ct));
        _repoMock
            .Setup(r => r.ClearStoragePathsAsync(It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .Callback<IReadOnlyCollection<Guid>, CancellationToken>((ids, _) => updatedIds = ids.ToArray())
            .ReturnsAsync(1);

        var processor = CreateProcessor(queue);
        await processor.ProcessJobAsync(workItem, CancellationToken.None);

        updatedIds.Should().NotBeNull();
        updatedIds.Should().ContainSingle().Which.Should().Be(docOk.Id);
        updatedIds.Should().NotContain(docFail.Id);

        var finalStatus = await queue.GetJobAsync(queued.JobId);
        finalStatus!.Status.Should().Be(StorageCleanupJobStates.CompletedWithWarnings);
        finalStatus.DeletedCount.Should().Be(1);
        finalStatus.FailedCount.Should().Be(1);
        finalStatus.DbSyncPendingCount.Should().Be(0);
    }

    [Fact]
    public async Task ProcessJobAsync_WhenDbCommitFailsOnceThenRecovers_ShouldRetryAndCompleteCleanly()
    {
        var queue = CreateQueue();
        var doc = CreatePdfDoc("DOC-2026-RETRY", "quicksign/signed/u1/DOC-2026-RETRY.pdf");
        var cutoff = DateTimeOffset.UtcNow.AddDays(-90);
        var queued = await queue.EnqueueAsync(90, null, cutoff, 1, "admin-1");
        var workItem = await queue.DequeueAsync(CancellationToken.None);

        var fetchCall = 0;
        _repoMock
            .Setup(r => r.GetCleanupCandidatesAsync(cutoff, null, StorageCleanupProcessor.MicroBatchSize, It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(() => ++fetchCall == 1 ? new[] { doc } : Array.Empty<SignedDocument>());

        _grpcMock
            .Setup(g => g.DeleteSignedDocumentsAsync(It.IsAny<IReadOnlyCollection<string>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(new DeleteSignedDocumentsResultDto
            {
                Success = true,
                DeletedPaths = [doc.StoragePath!],
                FailedPaths = []
            });

        var txAttempts = 0;
        _uowMock
            .Setup(u => u.ExecuteInTransactionAsync(It.IsAny<Func<CancellationToken, Task>>(), It.IsAny<CancellationToken>()))
            .Returns(async (Func<CancellationToken, Task> action, CancellationToken ct) =>
            {
                txAttempts++;
                if (txAttempts == 1)
                {
                    throw new InvalidOperationException("Transient DB deadlock");
                }
                await action(ct);
            });
        _repoMock
            .Setup(r => r.ClearStoragePathsAsync(It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(1);

        var processor = CreateProcessor(queue);
        await processor.ProcessJobAsync(workItem, CancellationToken.None);

        txAttempts.Should().Be(2);
        var finalStatus = await queue.GetJobAsync(queued.JobId);
        finalStatus!.Status.Should().Be(StorageCleanupJobStates.Completed);
        finalStatus.DeletedCount.Should().Be(1);
        finalStatus.DbSyncPendingCount.Should().Be(0);
    }

    [Fact]
    public async Task ProcessJobAsync_WhenDbCommitFailsAllRetries_ShouldMarkCompletedWithWarningsAndTrackDbSyncPending()
    {
        var queue = CreateQueue();
        var doc = CreatePdfDoc("DOC-2026-DBFAIL", "quicksign/signed/u1/DOC-2026-DBFAIL.pdf");
        var cutoff = DateTimeOffset.UtcNow.AddDays(-90);
        var queued = await queue.EnqueueAsync(90, null, cutoff, 1, "admin-1");
        var workItem = await queue.DequeueAsync(CancellationToken.None);

        var fetchCall = 0;
        _repoMock
            .Setup(r => r.GetCleanupCandidatesAsync(cutoff, null, StorageCleanupProcessor.MicroBatchSize, It.IsAny<IReadOnlyCollection<Guid>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(() => ++fetchCall == 1 ? new[] { doc } : Array.Empty<SignedDocument>());

        _grpcMock
            .Setup(g => g.DeleteSignedDocumentsAsync(It.IsAny<IReadOnlyCollection<string>>(), It.IsAny<CancellationToken>()))
            .ReturnsAsync(new DeleteSignedDocumentsResultDto
            {
                Success = true,
                DeletedPaths = [doc.StoragePath!],
                FailedPaths = []
            });

        var txAttempts = 0;
        _uowMock
            .Setup(u => u.ExecuteInTransactionAsync(It.IsAny<Func<CancellationToken, Task>>(), It.IsAny<CancellationToken>()))
            .Returns(() =>
            {
                txAttempts++;
                throw new InvalidOperationException("PostgreSQL unavailable");
            });

        var processor = CreateProcessor(queue);
        await processor.ProcessJobAsync(workItem, CancellationToken.None);

        txAttempts.Should().Be(4); // 1 initial attempt + 3 retries
        var finalStatus = await queue.GetJobAsync(queued.JobId);
        finalStatus!.Status.Should().Be(StorageCleanupJobStates.CompletedWithWarnings);
        finalStatus.DeletedCount.Should().Be(0);
        finalStatus.FailedCount.Should().Be(0);
        finalStatus.DbSyncPendingCount.Should().Be(1);
    }
}
