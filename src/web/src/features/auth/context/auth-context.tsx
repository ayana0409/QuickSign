"use client";

import React, { useEffect } from "react";
import { usePathname } from "next/navigation";
import { decodeJwtUser } from "@/lib/token-memory";
import { refreshAccessTokenSingleFlight } from "@/services/http/dotnetHttpClient";
import { useAuthStore } from "@/stores/auth-store";

const PROACTIVE_REFRESH_LEAD_SECONDS = 60;
const MIN_REFRESH_DELAY_MS = 5_000;
const AUTH_PUBLIC_ROUTES = new Set(["/login", "/register"]);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const bootstrapSession = useAuthStore((s) => s.bootstrapSession);
  const accessToken = useAuthStore((s) => s.accessToken);

  useEffect(() => {
    if (pathname && AUTH_PUBLIC_ROUTES.has(pathname) && !accessToken) {
      useAuthStore.setState({ isBootstrapping: false });
      return;
    }
    void bootstrapSession();
  }, [bootstrapSession, pathname, accessToken]);

  // Proactively refresh the in-memory access token before its `exp` claim expires
  // so idle tabs stay authenticated without triggering unexpected 401 errors.
  useEffect(() => {
    const decoded = decodeJwtUser(accessToken);
    if (!decoded || !decoded.expiresAt) {
      return;
    }

    const nowSeconds = Math.floor(Date.now() / 1000);
    const secondsUntilRefresh =
      decoded.expiresAt - nowSeconds - PROACTIVE_REFRESH_LEAD_SECONDS;
    const delayMs = Math.max(MIN_REFRESH_DELAY_MS, secondsUntilRefresh * 1000);

    const timer = window.setTimeout(() => {
      void refreshAccessTokenSingleFlight({ force: true });
    }, delayMs);

    return () => {
      window.clearTimeout(timer);
    };
  }, [accessToken]);

  return <>{children}</>;
}

export function useAuth() {
  return useAuthStore();
}
