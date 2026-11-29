import { afterEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";
import { resolveCookieSecureFlag } from "@/app/api/auth/_cookie-store";

describe("resolveCookieSecureFlag", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("returns true when x-forwarded-proto is https behind a reverse proxy", () => {
    vi.stubEnv("NODE_ENV", "development");
    const request = new NextRequest("http://localhost:3000/api/auth/login", {
      headers: { "x-forwarded-proto": "https" },
    });

    expect(resolveCookieSecureFlag(request)).toBe(true);
  });

  it("uses the first hop of a comma-separated x-forwarded-proto header", () => {
    vi.stubEnv("NODE_ENV", "development");
    const request = new NextRequest("http://localhost:3000/api/auth/refresh", {
      headers: { "x-forwarded-proto": "HTTPS, http" },
    });

    expect(resolveCookieSecureFlag(request)).toBe(true);
  });

  it("returns true for direct HTTPS requests without proxy headers", () => {
    vi.stubEnv("NODE_ENV", "development");
    const request = new NextRequest("https://quicksign.thuandd.io.vn/api/auth/logout");

    expect(resolveCookieSecureFlag(request)).toBe(true);
  });

  it("returns false for local HTTP development without proxy headers", () => {
    vi.stubEnv("NODE_ENV", "development");
    const request = new NextRequest("http://localhost:3000/api/auth/login");

    expect(resolveCookieSecureFlag(request)).toBe(false);
  });

  it("defaults to true in production even when x-forwarded-proto is missing", () => {
    vi.stubEnv("NODE_ENV", "production");
    const request = new NextRequest("http://internal-web:3000/api/auth/login");

    expect(resolveCookieSecureFlag(request)).toBe(true);
  });

  it("honors explicit COOKIE_SECURE=false and COOKIE_SECURE=true overrides", () => {
    vi.stubEnv("NODE_ENV", "production");
    vi.stubEnv("COOKIE_SECURE", "false");
    const prodHttpRequest = new NextRequest("http://localhost:3000/api/auth/login", {
      headers: { "x-forwarded-proto": "https" },
    });
    expect(resolveCookieSecureFlag(prodHttpRequest)).toBe(false);

    vi.stubEnv("NODE_ENV", "development");
    vi.stubEnv("COOKIE_SECURE", "true");
    const devHttpRequest = new NextRequest("http://localhost:3000/api/auth/login");
    expect(resolveCookieSecureFlag(devHttpRequest)).toBe(true);
  });
});
