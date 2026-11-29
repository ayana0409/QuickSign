using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Mvc;
using QuickSign.Application.Contracts.DTOs.Admin;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Application.Contracts.Services;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.HttpApi.Controllers;

[Authorize(Policy = AuthorizationPolicies.AdminOnly)]
[Route("api/v1/admin")]
public sealed class AdminController : QuickSignControllerBase
{
    private readonly IAdminAppService _adminAppService;

    public AdminController(IAdminAppService adminAppService)
    {
        _adminAppService = adminAppService;
    }

    [HttpGet("stats/overview")]
    public Task<DashboardOverviewStatsDto> GetSystemOverviewStatsAsync(CancellationToken cancellationToken)
    {
        return _adminAppService.GetSystemOverviewStatsAsync(cancellationToken);
    }

    [HttpGet("certificates")]
    public Task<AdminCertificateListResponseDto> GetCertificatesAsync(
        [FromQuery] CertificateStatusType? status = null,
        [FromQuery] string? search = null,
        [FromQuery] int skipCount = 0,
        [FromQuery] int maxResultCount = 20,
        CancellationToken cancellationToken = default)
    {
        return _adminAppService.GetCertificatesAsync(status, search, skipCount, maxResultCount, cancellationToken);
    }

    [HttpPut("certificates/{id:guid}/revoke")]
    public async Task<IActionResult> RevokeAnyCertificateAsync(
        Guid id,
        [FromBody] RevokeCertificateRequestDto input,
        CancellationToken cancellationToken)
    {
        await _adminAppService.RevokeAnyCertificateAsync(id, input, cancellationToken);
        return NoContent();
    }

    [HttpGet("storage/summary")]
    public Task<AdminStorageSummaryDto> GetStorageSummaryAsync(CancellationToken cancellationToken)
    {
        return _adminAppService.GetStorageSummaryAsync(cancellationToken);
    }

    [HttpPost("storage/cleanup/preview")]
    public Task<StorageCleanupPreviewResponseDto> PreviewStorageCleanupAsync(
        [FromBody] StorageCleanupRequestDto input,
        CancellationToken cancellationToken)
    {
        return _adminAppService.PreviewStorageCleanupAsync(input, cancellationToken);
    }

    [HttpPost("storage/cleanup")]
    [ProducesResponseType(typeof(StorageCleanupJobStatusDto), StatusCodes.Status202Accepted)]
    public async Task<IActionResult> EnqueueStorageCleanupAsync(
        [FromBody] StorageCleanupRequestDto input,
        CancellationToken cancellationToken)
    {
        var job = await _adminAppService.EnqueueStorageCleanupAsync(input, cancellationToken);
        return Accepted($"/api/v1/admin/storage/cleanup/jobs/{job.JobId}", job);
    }

    [HttpGet("storage/cleanup/jobs/{jobId:guid}")]
    public Task<StorageCleanupJobStatusDto> GetStorageCleanupJobAsync(
        Guid jobId,
        CancellationToken cancellationToken)
    {
        return _adminAppService.GetStorageCleanupJobAsync(jobId, cancellationToken);
    }
}
