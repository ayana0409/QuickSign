import { dotnetHttpClient } from "@/services/http/dotnetHttpClient";
import type { RevokeCertificateRequestDto } from "@/features/certificates/types/certificate.types";
import type { DashboardOverviewStatsDto } from "@/features/statistics/types/statistics.types";
import type {
  AdminCertificateListResponseDto,
  AdminCertificateQuery,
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
};
