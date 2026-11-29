export const MAX_VERIFY_FILE_BYTES = 25 * 1024 * 1024; // 25 MB synced with Go Crypto Engine
const PDF_HEADER_SCAN_LIMIT = 1024; // ISO 32000-1 allows %PDF- anywhere within the first 1024 bytes
const PDF_MAGIC_BYTES = [0x25, 0x50, 0x44, 0x46, 0x2d] as const; // "%PDF-"

export type FileGuardErrorKey =
  | "FILE_EMPTY"
  | "FILE_TOO_LARGE"
  | "NOT_A_PDF";

function containsPdfMagicHeader(bytes: Uint8Array): boolean {
  const limit = Math.min(bytes.length, PDF_HEADER_SCAN_LIMIT);
  const magicLen = PDF_MAGIC_BYTES.length;
  if (limit < magicLen) {
    return false;
  }

  for (let i = 0; i <= limit - magicLen; i++) {
    let match = true;
    for (let j = 0; j < magicLen; j++) {
      if (bytes[i + j] !== PDF_MAGIC_BYTES[j]) {
        match = false;
        break;
      }
    }
    if (match) {
      return true;
    }
  }

  return false;
}

export async function validatePdfFile(file: File): Promise<FileGuardErrorKey | null> {
  if (file.size === 0) {
    return "FILE_EMPTY";
  }

  if (file.size > MAX_VERIFY_FILE_BYTES) {
    return "FILE_TOO_LARGE";
  }

  // Inspect only the first 1024 bytes for %PDF- (matching ISO 32000-1 and Go backend HasPdfMagicHeader).
  const headerSlice = file.slice(0, PDF_HEADER_SCAN_LIMIT);
  const buffer = await headerSlice.arrayBuffer();
  const bytes = new Uint8Array(buffer);

  if (!containsPdfMagicHeader(bytes)) {
    return "NOT_A_PDF";
  }

  return null;
}
