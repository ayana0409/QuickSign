import type { AdminCertificateQuery } from "@/features/admin/types/admin.types";

const UUID_REGEX =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

/**
 * Validates whether a string is a standard UUID/GUID for quick admin certificate lookup.
 */
export function isValidUuid(value: string): boolean {
  return UUID_REGEX.test(value.trim());
}

/**
 * Builds normalized query parameters for GET /api/v1/admin/certificates.
 */
export function buildAdminCertificateQueryString(
  query: AdminCertificateQuery
): string {
  const params = new URLSearchParams();

  if (query.status !== undefined && query.status !== "all") {
    params.set("status", String(query.status));
  }

  const trimmedSearch = query.search?.trim();
  if (trimmedSearch) {
    params.set("search", trimmedSearch);
  }

  const skipCount = Math.max(0, Math.floor(query.skipCount ?? 0));
  const maxResultCount = Math.min(
    100,
    Math.max(1, Math.floor(query.maxResultCount ?? 20))
  );

  params.set("skipCount", String(skipCount));
  params.set("maxResultCount", String(maxResultCount));

  return params.toString();
}

export interface VerificationRatioInsights {
  uniqueRatePct: number;
  tamperedRatePct: number;
}

/**
 * Safely computes percentage metrics while guarding against division by zero.
 */
export function computeVerificationRatios(
  totalVerifications: number,
  uniqueVerifications: number,
  tamperedAlerts: number
): VerificationRatioInsights {
  if (totalVerifications <= 0) {
    return { uniqueRatePct: 0, tamperedRatePct: 0 };
  }

  const uniqueRatePct = Math.min(
    100,
    Math.round((uniqueVerifications / totalVerifications) * 1000) / 10
  );
  const tamperedRatePct = Math.min(
    100,
    Math.round((tamperedAlerts / totalVerifications) * 1000) / 10
  );

  return { uniqueRatePct, tamperedRatePct };
}
