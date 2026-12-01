import { cookies } from "next/headers";
import { NextRequest, NextResponse } from "next/server";
import {
  clearChunkedHttpOnlyCookie,
  getChunkedHttpOnlyCookie,
  REFRESH_COOKIE_NAME,
  resolveCookieSecureFlag,
  SESSION_COOKIE_NAME,
  setChunkedHttpOnlyCookie,
} from "@/app/api/auth/_cookie-store";
import {
  evaluateOperatingStatus,
  readServerOperatingConfig,
} from "@/lib/operating-schedule";

const DOTNET_API_URL =
  process.env.DOTNET_API_URL ??
  process.env.NEXT_PUBLIC_DOTNET_API_URL ??
  "http://localhost:5001/api/v1";

interface DotNetAuthResponse {
  access_token: string;
  token_type?: string;
  expires_in?: number;
  refresh_token?: string | null;
}

function isTokenStillValid(token: string, skewSeconds = 15): boolean {
  try {
    const parts = token.split(".");
    if (parts.length !== 3) return false;
    const payloadJson = Buffer.from(parts[1], "base64url").toString("utf-8");
    const claims = JSON.parse(payloadJson) as { exp?: number };
    if (!claims.exp) return true;
    return claims.exp > Math.floor(Date.now() / 1000) + skewSeconds;
  } catch {
    return false;
  }
}

async function parseForceFlag(request: NextRequest): Promise<boolean> {
  try {
    const text = await request.text();
    if (!text) return false;
    const body = JSON.parse(text) as { force?: boolean };
    return Boolean(body.force);
  } catch {
    return false;
  }
}

export async function POST(request: NextRequest) {
  const guard = evaluateOperatingStatus(readServerOperatingConfig(), Date.now());
  if (guard.isBlocked && guard.errorCode) {
    return NextResponse.json(
      {
        errorCode: guard.errorCode,
        httpStatus: 503,
        timestamp: new Date().toISOString(),
      },
      { status: 503 }
    );
  }

  const forceRefresh = await parseForceFlag(request);
  const cookieStore = await cookies();
  const refreshToken = getChunkedHttpOnlyCookie(cookieStore, REFRESH_COOKIE_NAME);
  const sessionToken = getChunkedHttpOnlyCookie(cookieStore, SESSION_COOKIE_NAME);
  const isSecure = resolveCookieSecureFlag(request);

  // For session bootstrap (F5, new tab, Fast Refresh), reuse the still-valid HttpOnly access session
  // instead of unnecessarily burning a refresh call against SSO.
  if (!forceRefresh && sessionToken && isTokenStillValid(sessionToken, 60)) {
    return NextResponse.json(
      { access_token: sessionToken, token_type: "Bearer" },
      { status: 200 }
    );
  }

  if (refreshToken) {
    try {
      const forwardHeaders: Record<string, string> = {
        "Content-Type": "application/json",
      };
      const clientIp =
        request.headers.get("cf-connecting-ip")?.trim() ||
        request.headers.get("x-forwarded-for")?.split(",")[0]?.trim() ||
        request.headers.get("x-real-ip")?.trim();
      if (clientIp) {
        forwardHeaders["X-Forwarded-For"] = clientIp;
      }

      // .NET AuthController.RefreshTokenAsync expects [FromBody] string refreshToken
      const upstream = await fetch(`${DOTNET_API_URL}/auth/refresh`, {
        method: "POST",
        headers: forwardHeaders,
        body: JSON.stringify(refreshToken),
        cache: "no-store",
      });

      const text = await upstream.text();
      const data = text ? (JSON.parse(text) as Record<string, unknown>) : {};

      if (upstream.ok) {
        const authData = data as unknown as DotNetAuthResponse;
        const expiresIn = authData.expires_in ?? 3600;
        const response = NextResponse.json(
          {
            access_token: authData.access_token,
            token_type: authData.token_type ?? "Bearer",
            expires_in: expiresIn,
          },
          { status: 200 }
        );

        // Preserve existing refresh_token if upstream SSO/backend does not rotate or return a new one.
        const effectiveRefreshToken = authData.refresh_token || refreshToken;
        setChunkedHttpOnlyCookie(response, REFRESH_COOKIE_NAME, effectiveRefreshToken, {
          secure: isSecure,
          maxAge: 30 * 24 * 60 * 60,
        });

        if (authData.access_token) {
          setChunkedHttpOnlyCookie(response, SESSION_COOKIE_NAME, authData.access_token, {
            secure: isSecure,
            maxAge: expiresIn,
          });
        }

        return response;
      }

      console.warn("[auth/refresh] Upstream .NET /auth/refresh failed", {
        status: upstream.status,
        errorCode: data.errorCode,
      });

      // Transient upstream errors (5xx) must NOT wipe the user's HttpOnly refresh cookie.
      if (upstream.status !== 401 && upstream.status !== 400) {
        if (!forceRefresh && sessionToken && isTokenStillValid(sessionToken, 10)) {
          return NextResponse.json(
            { access_token: sessionToken, token_type: "Bearer" },
            { status: 200 }
          );
        }
        return NextResponse.json(
          {
            errorCode: "SERVICE_UNAVAILABLE",
            httpStatus: 503,
            timestamp: new Date().toISOString(),
          },
          { status: 503 }
        );
      }

      // Upstream explicitly rejected the refresh token (401/400): clear stale cookies and return accurate error code.
      const expiredResponse = NextResponse.json(
        {
          errorCode:
            (typeof data.errorCode === "string" && data.errorCode) ||
            "REFRESH_TOKEN_EXPIRED",
          httpStatus: 401,
          timestamp: new Date().toISOString(),
        },
        { status: 401 }
      );
      clearChunkedHttpOnlyCookie(expiredResponse, REFRESH_COOKIE_NAME, isSecure);
      clearChunkedHttpOnlyCookie(expiredResponse, SESSION_COOKIE_NAME, isSecure);
      return expiredResponse;
    } catch (err) {
      console.error("[auth/refresh] Network error calling .NET /auth/refresh", err);
      if (!forceRefresh && sessionToken && isTokenStillValid(sessionToken, 10)) {
        return NextResponse.json(
          { access_token: sessionToken, token_type: "Bearer" },
          { status: 200 }
        );
      }
      return NextResponse.json(
        {
          errorCode: "SERVICE_UNAVAILABLE",
          httpStatus: 503,
          timestamp: new Date().toISOString(),
        },
        { status: 503 }
      );
    }
  }

  // Fallback to HttpOnly session cookie if still valid
  if (!forceRefresh && sessionToken && isTokenStillValid(sessionToken, 10)) {
    return NextResponse.json(
      { access_token: sessionToken, token_type: "Bearer" },
      { status: 200 }
    );
  }

  const missingResponse = NextResponse.json(
    {
      errorCode: "REFRESH_TOKEN_MISSING",
      httpStatus: 401,
      timestamp: new Date().toISOString(),
    },
    { status: 401 }
  );
  clearChunkedHttpOnlyCookie(missingResponse, REFRESH_COOKIE_NAME, isSecure);
  clearChunkedHttpOnlyCookie(missingResponse, SESSION_COOKIE_NAME, isSecure);
  return missingResponse;
}
