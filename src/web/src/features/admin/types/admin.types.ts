import type {
  CertificateResponseDto,
  CertificateStatusType,
} from "@/features/certificates/types/certificate.types";

export type AdminCertificateStatusFilter = "all" | CertificateStatusType;

export interface AdminCertificateQuery {
  status?: AdminCertificateStatusFilter;
  search?: string;
  skipCount?: number;
  maxResultCount?: number;
}

export interface AdminCertificateListResponseDto {
  items: CertificateResponseDto[];
  totalCount: number;
}

export type StorageCleanupJobState =
  | "QUEUED"
  | "RUNNING"
  | "COMPLETED"
  | "COMPLETED_WITH_WARNINGS"
  | "FAILED";

export interface StorageCleanupRequestDto {
  olderThanDays: number;
  search?: string;
  previewLimit?: number;
}

export interface StorageCleanupCandidateDto {
  id: string;
  documentCode: string;
  documentName: string;
  userId: string;
  storagePath: string;
  createdAt: string;
  totalVerifyCount: number;
}

export interface StorageCleanupPreviewResponseDto {
  olderThanDays: number;
  cutoffUtc: string;
  totalMatchedCount: number;
  sampleItems: StorageCleanupCandidateDto[];
}

export interface StorageCleanupJobStatusDto {
  jobId: string;
  status: StorageCleanupJobState;
  olderThanDays: number;
  search?: string | null;
  cutoffUtc: string;
  totalCandidates: number;
  processedCount: number;
  deletedCount: number;
  failedCount: number;
  dbSyncPendingCount: number;
  errorMessage?: string | null;
  createdAtUtc: string;
  startedAtUtc?: string | null;
  completedAtUtc?: string | null;
  triggeredByUserId: string;
}

export interface AdminStorageSummaryDto {
  totalPdfDocuments: number;
  storedPdfDocuments: number;
  purgedPdfDocuments: number;
  activeJob?: StorageCleanupJobStatusDto | null;
  lastJob?: StorageCleanupJobStatusDto | null;
}
