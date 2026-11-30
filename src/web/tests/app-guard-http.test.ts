import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";
import { POST as loginPost } from "@/app/api/auth/login/route";
import { POST as refreshPost } from "@/app/api/auth/refresh/route";
import {
  resetRuntimeScheduleState,
  setRuntimeScheduleState,
} from "@/lib/operating-schedule";
import { ApiClientError } from "@/services/http/api-error";
import {
  dotnetHttpClient,
  refreshAccessTokenSingleFlight,
} from "@/services/http/dotnetHttpClient";
import { goCryptoHttpClient } from "@/services/http/goCryptoHttpClient";

describe("3-layer operating hours & maintenance zero-request guard", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockReset();
  });

  afterEach(() => {
    resetRuntimeScheduleState();
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("blocks all dotnet & go HTTP client calls with 0 fetch invocations in MAINTENANCE mode", async () => {
    setRuntimeScheduleState(
      { maintainMode: true, startup: "08:00", shutdown: "23:00" },
      0
    );

    await expect(dotnetHttpClient.get("/documents")).rejects.toMatchObject({
      name: "ApiClientError",
      payload: {
        errorCode: "SYSTEM_MAINTENANCE",
        httpStatus: 503,
      },
    });

    await expect(refreshAccessTokenSingleFlight()).rejects.toMatchObject({
      name: "ApiClientError",
      payload: {
        errorCode: "SYSTEM_MAINTENANCE",
        httpStatus: 503,
      },
    });

    await expect(goCryptoHttpClient.getPublic("/verify/code/DOC-1")).rejects.toMatchObject({
      name: "ApiClientError",
      payload: {
        errorCode: "SYSTEM_MAINTENANCE",
        httpStatus: 503,
      },
    });

    await expect(
      goCryptoHttpClient.postAuthenticatedJson("/sign/json", { payload: { a: 1 } })
    ).rejects.toBeInstanceOf(ApiClientError);

    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("blocks HTTP clients with SYSTEM_OFF_HOURS using server clock offset", async () => {
    // Host clock claims 10:00 UTC+7 (open), but server clock offset pushes effective time +13 hours to 23:00 (off-hours).
    vi.useFakeTimers();
    const fakeClientNowMs = Date.parse("2026-11-30T10:00:00+07:00");
    vi.setSystemTime(fakeClientNowMs);

    const serverNowMs = Date.parse("2026-11-30T23:05:00+07:00");
    const clockOffsetMs = serverNowMs - fakeClientNowMs;

    setRuntimeScheduleState(
      { maintainMode: false, startup: "08:00", shutdown: "23:00" },
      clockOffsetMs
    );

    await expect(dotnetHttpClient.get("/certificates")).rejects.toMatchObject({
      name: "ApiClientError",
      payload: {
        errorCode: "SYSTEM_OFF_HOURS",
        httpStatus: 503,
      },
    });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("blocks /api/auth/login and /api/auth/refresh BFF routes with 503 and 0 upstream calls during maintenance or off-hours", async () => {
    vi.stubEnv("MAINTAIN_MODE", "true");

    const loginReq = new NextRequest("http://localhost:3000/api/auth/login", {
      method: "POST",
      body: JSON.stringify({ username: "u", password: "p" }),
    });
    const loginRes = await loginPost(loginReq);
    expect(loginRes.status).toBe(503);
    expect(await loginRes.json()).toMatchObject({
      errorCode: "SYSTEM_MAINTENANCE",
      httpStatus: 503,
    });

    vi.stubEnv("MAINTAIN_MODE", "false");
    vi.stubEnv("STARTUP", "08:00");
    vi.stubEnv("SHUTDOWN", "23:00");
    vi.useFakeTimers();
    vi.setSystemTime(Date.parse("2026-11-30T23:30:00+07:00"));

    const refreshReq = new NextRequest("http://localhost:3000/api/auth/refresh", {
      method: "POST",
    });
    const refreshRes = await refreshPost(refreshReq);
    expect(refreshRes.status).toBe(503);
    expect(await refreshRes.json()).toMatchObject({
      errorCode: "SYSTEM_OFF_HOURS",
      httpStatus: 503,
    });

    expect(fetchMock).not.toHaveBeenCalled();
  });
});
