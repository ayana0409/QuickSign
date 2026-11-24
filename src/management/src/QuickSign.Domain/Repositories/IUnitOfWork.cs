namespace QuickSign.Domain.Repositories;

/// <summary>
/// Unit of Work contract maintaining transaction boundaries across aggregate persistence.
/// </summary>
public interface IUnitOfWork
{
    Task<int> SaveChangesAsync(CancellationToken cancellationToken = default);
    Task ExecuteInTransactionAsync(Func<CancellationToken, Task> action, CancellationToken cancellationToken = default);
}
