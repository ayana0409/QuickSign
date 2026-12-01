import { NextRequest, NextResponse } from "next/server";
import {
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

  try {
    const body = await request.json();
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

    const upstream = await fetch(`${DOTNET_API_URL}/auth/login`, {
      method: "POST",
      headers: forwardHeaders,
      body: JSON.stringify(body),
      cache: "no-store",
    });

    const text = await upstream.text();
    const data = text ? (JSON.parse(text) as Record<string, unknown>) : {};

    if (!upstream.ok) {
      return NextResponse.json(data, { status: upstream.status });
    }

    const authData = data as unknown as DotNetAuthResponse;
    const expiresIn = authData.expires_in ?? 3600;
    const isSecure = resolveCookieSecureFlag(request);

    const response = NextResponse.json(
      {
        access_token: authData.access_token,
        token_type: authData.token_type ?? "Bearer",
        expires_in: expiresIn,
      },
      { status: 200 }
    );

    if (authData.refresh_token) {
      setChunkedHttpOnlyCookie(response, REFRESH_COOKIE_NAME, authData.refresh_token, {
        secure: isSecure,
        maxAge: 30 * 24 * 60 * 60,
      });
    }

    if (authData.access_token) {
      setChunkedHttpOnlyCookie(response, SESSION_COOKIE_NAME, authData.access_token, {
        secure: isSecure,
        maxAge: expiresIn,
      });
    }

    return response;
  } catch {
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
