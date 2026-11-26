import { dotnetHttpClient } from "@/services/http/dotnetHttpClient";
import type { RevokeCertificateRequestDto } from "@/features/certificates/types/certificate.types";
import type { DashboardOverviewStatsDto } from "@/features/statistics/types/statistics.types";
import type {
  AdminCertificateListResponseDto,
  AdminCertificateQuery,
  AdminStorageSummaryDto,
  StorageCleanupJobStatusDto,
  StorageCleanupPreviewResponseDto,
  StorageCleanupRequestDto,
} from "@/features/admin/types/admin.types";
import { buildAdminCertificateQueryString } from "@/features/admin/utils/admin-certificate-query";

export const adminService = {
  getSystemOverview(
    signal?: AbortSignal
  ): Promise<DashboardOverviewStatsDto> {
    return dotnetHttpClient.get<DashboardOverviewStatsDto>(
      "/admin/stats/overview",
      { signal }
    );
  },

  getAllCertificates(
    query: AdminCertificateQuery = {},
    signal?: AbortSignal
  ): Promise<AdminCertificateListResponseDto> {
    const qs = buildAdminCertificateQueryString(query);
    return dotnetHttpClient.get<AdminCertificateListResponseDto>(
      `/admin/certificates?${qs}`,
      { signal }
    );
  },

  revokeAnyCertificate(
    id: string,
    input: RevokeCertificateRequestDto
  ): Promise<void> {
    return dotnetHttpClient.put<void>(
      `/admin/certificates/${encodeURIComponent(id)}/revoke`,
      input
    );
  },

  getStorageSummary(signal?: AbortSignal): Promise<AdminStorageSummaryDto> {
    return dotnetHttpClient.get<AdminStorageSummaryDto>(
      "/admin/storage/summary",
      { signal }
    );
  },

  previewStorageCleanup(
    input: StorageCleanupRequestDto
  ): Promise<StorageCleanupPreviewResponseDto> {
    return dotnetHttpClient.post<StorageCleanupPreviewResponseDto>(
      "/admin/storage/cleanup/preview",
      input
    );
  },

  enqueueStorageCleanup(
    input: StorageCleanupRequestDto
  ): Promise<StorageCleanupJobStatusDto> {
    return dotnetHttpClient.post<StorageCleanupJobStatusDto>(
      "/admin/storage/cleanup",
      input
    );
  },

  getStorageCleanupJob(
    jobId: string,
    signal?: AbortSignal
  ): Promise<StorageCleanupJobStatusDto> {
    return dotnetHttpClient.get<StorageCleanupJobStatusDto>(
      `/admin/storage/cleanup/jobs/${encodeURIComponent(jobId)}`,
      { signal }
    );
  },
};
