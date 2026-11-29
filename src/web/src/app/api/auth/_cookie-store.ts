import type { ReadonlyRequestCookies } from "next/dist/server/web/spec-extension/adapters/request-cookies";
import type { NextRequest, NextResponse } from "next/server";

export const REFRESH_COOKIE_NAME = "qs_refresh_token";
export const SESSION_COOKIE_NAME = "qs_access_session";

const CHUNK_SIZE = 3200;
const MAX_CHUNKS = 8;

/**
 * Determines whether auth cookies should be marked Secure.
 * Handles reverse-proxy TLS termination (x-forwarded-proto), explicit COOKIE_SECURE
 * override, direct HTTPS URLs, and a production fail-safe fallback.
 */
export function resolveCookieSecureFlag(request: NextRequest): boolean {
  const override = process.env.COOKIE_SECURE?.trim().toLowerCase();
  if (override === "true") {
    return true;
  }
  if (override === "false") {
    return false;
  }

  const forwardedProto = request.headers.get("x-forwarded-proto");
  if (forwardedProto) {
    const firstHop = forwardedProto.split(",")[0]?.trim().toLowerCase();
    if (firstHop === "https") {
      return true;
    }
  }

  if (request.nextUrl.protocol === "https:") {
    return true;
  }

  return process.env.NODE_ENV === "production";
}

/**
 * Writes an HttpOnly cookie, automatically splitting across indexed chunks if the token
 * exceeds browser single-cookie limits (4096 bytes — common with OpenIddict/ABP tokens).
 */
export function setChunkedHttpOnlyCookie(
  response: NextResponse,
  name: string,
  value: string,
  options: { secure: boolean; maxAge: number }
): void {
  const baseOptions = {
    httpOnly: true,
    secure: options.secure,
    sameSite: "lax" as const,
    path: "/",
    maxAge: options.maxAge,
  };

  if (value.length <= CHUNK_SIZE) {
    response.cookies.set(name, value, baseOptions);
    // Clean up any leftover chunks from previous larger tokens
    for (let i = 0; i < MAX_CHUNKS; i++) {
      response.cookies.set(`${name}.${i}`, "", { ...baseOptions, maxAge: 0 });
    }
    return;
  }

  // Clear single-cookie key and store chunked parts
  response.cookies.set(name, "", { ...baseOptions, maxAge: 0 });
  const totalChunks = Math.min(MAX_CHUNKS, Math.ceil(value.length / CHUNK_SIZE));
  for (let i = 0; i < totalChunks; i++) {
    const chunk = value.slice(i * CHUNK_SIZE, (i + 1) * CHUNK_SIZE);
    response.cookies.set(`${name}.${i}`, chunk, baseOptions);
  }
  for (let i = totalChunks; i < MAX_CHUNKS; i++) {
    response.cookies.set(`${name}.${i}`, "", { ...baseOptions, maxAge: 0 });
  }
}

/**
 * Reads either a single HttpOnly cookie or reassembles a chunked HttpOnly cookie.
 */
export function getChunkedHttpOnlyCookie(
  cookieStore: ReadonlyRequestCookies,
  name: string
): string | undefined {
  const direct = cookieStore.get(name)?.value;
  if (direct) {
    return direct;
  }

  const parts: string[] = [];
  for (let i = 0; i < MAX_CHUNKS; i++) {
    const part = cookieStore.get(`${name}.${i}`)?.value;
    if (!part) break;
    parts.push(part);
  }

  return parts.length > 0 ? parts.join("") : undefined;
}

/**
 * Clears both root-scoped and legacy /api/auth-scoped cookies (single and chunked).
 */
export function clearChunkedHttpOnlyCookie(
  response: NextResponse,
  name: string,
  secure: boolean
): void {
  const paths = ["/", "/api/auth"];
  for (const path of paths) {
    response.cookies.set(name, "", {
      httpOnly: true,
      secure,
      sameSite: "lax",
      path,
      maxAge: 0,
    });
    for (let i = 0; i < MAX_CHUNKS; i++) {
      response.cookies.set(`${name}.${i}`, "", {
        httpOnly: true,
        secure,
        sameSite: "lax",
        path,
        maxAge: 0,
      });
    }
  }
}
