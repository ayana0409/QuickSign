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
