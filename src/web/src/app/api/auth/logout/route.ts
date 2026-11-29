import { NextRequest, NextResponse } from "next/server";
import {
  clearChunkedHttpOnlyCookie,
  REFRESH_COOKIE_NAME,
  resolveCookieSecureFlag,
  SESSION_COOKIE_NAME,
} from "@/app/api/auth/_cookie-store";

export async function POST(request: NextRequest) {
  const isSecure = resolveCookieSecureFlag(request);
  const response = NextResponse.json({ success: true }, { status: 200 });

  clearChunkedHttpOnlyCookie(response, REFRESH_COOKIE_NAME, isSecure);
  clearChunkedHttpOnlyCookie(response, SESSION_COOKIE_NAME, isSecure);

  return response;
}
