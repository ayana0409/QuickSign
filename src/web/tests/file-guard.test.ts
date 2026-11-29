import { describe, it, expect } from "vitest";
import {
  MAX_VERIFY_FILE_BYTES,
  validatePdfFile,
} from "@/features/verification/utils/file-guard";

describe("validatePdfFile", () => {
  it("accepts valid PDF files starting with %PDF-", async () => {
    const file = new File(["%PDF-1.7\ncontent"], "contract.pdf", {
      type: "application/pdf",
    });
    expect(await validatePdfFile(file)).toBeNull();
  });

  it("accepts PDF files with leading BOM or whitespace before %PDF- within 1024 bytes", async () => {
    const bytes = new Uint8Array([
      0xef, 0xbb, 0xbf, 0x0a, 0x20, 0x25, 0x50, 0x44, 0x46, 0x2d, 0x31, 0x2e,
      0x37, 0x0a,
    ]);
    const file = new File([bytes], "cv-with-bom.pdf", {
      type: "application/pdf",
    });
    expect(await validatePdfFile(file)).toBeNull();
  });

  it("rejects empty files", async () => {
    const file = new File([], "empty.pdf", { type: "application/pdf" });
    expect(await validatePdfFile(file)).toBe("FILE_EMPTY");
  });

  it("accepts valid 22 MB and exact 25 MB PDF files with leading UTF-8 BOM", async () => {
    const bomHeader = [0xef, 0xbb, 0xbf, 0x25, 0x50, 0x44, 0x46, 0x2d, 0x31, 0x2e, 0x37];

    const mediumBytes = new Uint8Array(22 * 1024 * 1024);
    mediumBytes.set(bomHeader);
    const mediumFile = new File([mediumBytes], "medium-22mb.pdf", {
      type: "application/pdf",
    });
    expect(await validatePdfFile(mediumFile)).toBeNull();

    const maxBytes = new Uint8Array(MAX_VERIFY_FILE_BYTES);
    maxBytes.set(bomHeader);
    const maxFile = new File([maxBytes], "exact-25mb.pdf", {
      type: "application/pdf",
    });
    expect(await validatePdfFile(maxFile)).toBeNull();
  });

  it("rejects files larger than 25 MB", async () => {
    const oversized = new Uint8Array(MAX_VERIFY_FILE_BYTES + 1);
    oversized.set([0x25, 0x50, 0x44, 0x46, 0x2d]);
    const file = new File([oversized], "huge.pdf", { type: "application/pdf" });
    expect(await validatePdfFile(file)).toBe("FILE_TOO_LARGE");
  });

  it("rejects non-PDF files renamed to .pdf", async () => {
    const file = new File(["<html>not a pdf</html>"], "fake.pdf", {
      type: "application/pdf",
    });
    expect(await validatePdfFile(file)).toBe("NOT_A_PDF");
  });
});
