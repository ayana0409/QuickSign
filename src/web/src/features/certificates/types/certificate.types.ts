export type KeyAlgorithmType = 1 | 2; // 1 = Rsa2048, 2 = EcdsaP256
export type CertificateStatusType = 1 | 2 | 3; // 1 = Active, 2 = Expired, 3 = Revoked

export type PaperSizeType =
  | "AUTO"
  | "A4_PORTRAIT"
  | "A4_LANDSCAPE"
  | "LETTER"
  | "CUSTOM";

export type SigningAppearanceMode = "COORDINATE" | "MARGIN";
export type MarginEdgeType = "BOTTOM" | "TOP" | "LEFT" | "RIGHT";
export type SigningPageScopeType = "ALL_PAGES" | "LAST_PAGE";

export interface CustomPaperDimensionsDto {
  widthPt: number;
  heightPt: number;
}

export interface CoordinatePlacementDto {
  pageTarget: "LAST";
  xRatio: number;
  yRatio: number;
  widthPt: number;
  heightPt: number;
}

export interface MarginPlacementDto {
  edge: MarginEdgeType;
  offsetPt: number;
  pageScope: SigningPageScopeType;
  showQr: boolean;
}

export interface SigningAppearanceDto {
  paperSize: PaperSizeType;
  customPaper?: CustomPaperDimensionsDto | null;
  mode: SigningAppearanceMode;
  coordinate?: CoordinatePlacementDto | null;
  margin?: MarginPlacementDto | null;
  includeVerifyLink: boolean;
}

export interface UpdateCertificateAppearanceRequestDto {
  signingAppearance: SigningAppearanceDto;
}

export interface CertificateResponseDto {
  id: string;
  userId: string;
  ownerUserName?: string | null;
  ownerEmail?: string | null;
  subjectName: string;
  serialNumber: string;
  algorithm: KeyAlgorithmType;
  publicKeyPem: string;
  vaultKeyPath: string;
  status: CertificateStatusType;
  isDefault: boolean;
  neverExpires: boolean;
  signingAppearance?: SigningAppearanceDto | null;
  revokedAt?: string | null;
  invalidatedFrom?: string | null;
  revokedReason?: string | null;
  expiresAt: string;
  createdAt: string;
}

export interface IssueCertificateRequestDto {
  subjectName: string;
  algorithm: KeyAlgorithmType;
  validityDays: number;
  neverExpires?: boolean;
  isDefault?: boolean;
  signingAppearance?: SigningAppearanceDto | null;
}

export interface RevokeCertificateRequestDto {
  invalidatedFrom?: string | null;
  reason?: string | null;
}

export interface RotateCertificateRequestDto {
  invalidatedFrom?: string | null;
  reason?: string | null;
  algorithm?: KeyAlgorithmType | null;
  subjectName?: string | null;
}

export interface RotateCertificateResponseDto {
  revokedCertificateId: string;
  newDefaultCertificate: CertificateResponseDto;
}
