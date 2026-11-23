import { describe, expect, it } from "vitest";
import {
  buildAdminCertificateQueryString,
  computeVerificationRatios,
  isValidUuid,
} from "@/features/admin/utils/admin-certificate-query";

describe("admin-certificate-query utilities", () => {
  it("validates UUID strings accurately", () => {
    expect(isValidUuid("e4b5a3f2-1234-4a6b-9c8d-112233445566")).toBe(true);
    expect(isValidUuid("  E4B5A3F2-1234-4A6B-9C8D-112233445566  ")).toBe(true);
    expect(isValidUuid("not-a-guid")).toBe(false);
    expect(isValidUuid("")).toBe(false);
  });

  it("builds normalized query string and omits default 'all' status", () => {
    const qs = buildAdminCertificateQueryString({
      status: "all",
      search: "  Acme Corp  ",
      skipCount: -5,
      maxResultCount: 250,
    });

    const params = new URLSearchParams(qs);
    expect(params.get("status")).toBeNull();
    expect(params.get("search")).toBe("Acme Corp");
    expect(params.get("skipCount")).toBe("0");
    expect(params.get("maxResultCount")).toBe("100");
  });

  it("includes explicit numeric status filter when specified", () => {
    const qs = buildAdminCertificateQueryString({
      status: 3,
      skipCount: 20,
      maxResultCount: 10,
    });

    const params = new URLSearchParams(qs);
    expect(params.get("status")).toBe("3");
    expect(params.get("skipCount")).toBe("20");
    expect(params.get("maxResultCount")).toBe("10");
  });

  it("computes verification ratios safely without division by zero", () => {
    expect(computeVerificationRatios(0, 0, 0)).toEqual({
      uniqueRatePct: 0,
      tamperedRatePct: 0,
    });

    expect(computeVerificationRatios(200, 125, 3)).toEqual({
      uniqueRatePct: 62.5,
      tamperedRatePct: 1.5,
    });
  });
});
