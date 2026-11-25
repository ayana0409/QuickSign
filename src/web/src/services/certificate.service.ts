import { dotnetHttpClient } from "@/services/http/dotnetHttpClient";
import type {
  CertificateResponseDto,
  IssueCertificateRequestDto,
  RevokeCertificateRequestDto,
  RotateCertificateRequestDto,
  RotateCertificateResponseDto,
  UpdateCertificateAppearanceRequestDto,
} from "@/features/certificates/types/certificate.types";

export const certificateService = {
  getMyCertificates(): Promise<CertificateResponseDto[]> {
    return dotnetHttpClient.get<CertificateResponseDto[]>("/certificates");
  },

  getById(id: string): Promise<CertificateResponseDto> {
    return dotnetHttpClient.get<CertificateResponseDto>(
      `/certificates/${encodeURIComponent(id)}`
    );
  },

  issueCertificate(
    input: IssueCertificateRequestDto
  ): Promise<CertificateResponseDto> {
    return dotnetHttpClient.post<CertificateResponseDto>("/certificates", input);
  },

  revokeCertificate(
    id: string,
    input: RevokeCertificateRequestDto
  ): Promise<void> {
    return dotnetHttpClient.put<void>(
      `/certificates/${encodeURIComponent(id)}/revoke`,
      input
    );
  },

  setDefaultCertificate(id: string): Promise<CertificateResponseDto> {
    return dotnetHttpClient.put<CertificateResponseDto>(
      `/certificates/${encodeURIComponent(id)}/set-default`,
      {}
    );
  },

  rotateDefaultCertificate(
    id: string,
    input: RotateCertificateRequestDto
  ): Promise<RotateCertificateResponseDto> {
    return dotnetHttpClient.post<RotateCertificateResponseDto>(
      `/certificates/${encodeURIComponent(id)}/rotate`,
      input
    );
  },

  updateAppearance(
    id: string,
    input: UpdateCertificateAppearanceRequestDto
  ): Promise<CertificateResponseDto> {
    return dotnetHttpClient.put<CertificateResponseDto>(
      `/certificates/${encodeURIComponent(id)}/appearance`,
      input
    );
  },
};
