import { describe, expect, it, vi, afterEach } from "vitest";
import {
  evaluateOperatingStatus,
  getVietnamTimeComponents,
  parseTimeToMinutes,
  readServerOperatingConfig,
} from "@/lib/operating-schedule";

describe("parseTimeToMinutes", () => {
  it("parses valid 24-hour HH:mm strings", () => {
    expect(parseTimeToMinutes("00:00")).toBe(0);
    expect(parseTimeToMinutes("08:30")).toBe(510);
    expect(parseTimeToMinutes("23:59")).toBe(1439);
    expect(parseTimeToMinutes(" 7:05 ")).toBe(425);
  });

  it("rejects out-of-range or malformed strings", () => {
    expect(parseTimeToMinutes("")).toBeNull();
    expect(parseTimeToMinutes(null)).toBeNull();
    expect(parseTimeToMinutes("24:00")).toBeNull();
    expect(parseTimeToMinutes("25:99")).toBeNull();
    expect(parseTimeToMinutes("08:60")).toBeNull();
    expect(parseTimeToMinutes("08:5")).toBeNull();
    expect(parseTimeToMinutes("abc")).toBeNull();
  });
});

describe("evaluateOperatingStatus", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("prioritizes MAINTAIN_MODE over an active open window", () => {
    const nowMs = Date.parse("2026-11-30T10:00:00+07:00");
    const result = evaluateOperatingStatus(
      { maintainMode: true, startup: "08:00", shutdown: "23:00" },
      nowMs
    );

    expect(result.status).toBe("MAINTENANCE");
    expect(result.isBlocked).toBe(true);
    expect(result.errorCode).toBe("SYSTEM_MAINTENANCE");
    expect(result.remainingMinutes).toBeNull();
  });

  it("evaluates same-day window [STARTUP, SHUTDOWN) accurately including remaining minutes", () => {
    const config = { maintainMode: false, startup: "08:00", shutdown: "23:00" };

    const atStartup = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T08:00:00+07:00")
    );
    expect(atStartup.status).toBe("OPEN");
    expect(atStartup.isBlocked).toBe(false);
    expect(atStartup.remainingMinutes).toBe(15 * 60);

    const warningWindow = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T22:45:00+07:00")
    );
    expect(warningWindow.status).toBe("OPEN");
    expect(warningWindow.remainingMinutes).toBe(15);

    const atShutdown = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T23:00:00+07:00")
    );
    expect(atShutdown.status).toBe("OFF_HOURS");
    expect(atShutdown.isBlocked).toBe(true);
    expect(atShutdown.errorCode).toBe("SYSTEM_OFF_HOURS");

    const beforeStartup = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T07:59:59+07:00")
    );
    expect(beforeStartup.status).toBe("OFF_HOURS");
    expect(beforeStartup.isBlocked).toBe(true);
  });

  it("supports overnight windows (e.g. 22:00 -> 06:00)", () => {
    const config = { maintainMode: false, startup: "22:00", shutdown: "06:00" };

    const lateNight = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T23:30:00+07:00")
    );
    expect(lateNight.status).toBe("OPEN");
    expect(lateNight.remainingMinutes).toBe(6 * 60 + 30);

    const earlyMorning = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T01:30:00+07:00")
    );
    expect(earlyMorning.status).toBe("OPEN");
    expect(earlyMorning.remainingMinutes).toBe(4 * 60 + 30);

    const daytimeClosed = evaluateOperatingStatus(
      config,
      Date.parse("2026-11-30T07:00:00+07:00")
    );
    expect(daytimeClosed.status).toBe("OFF_HOURS");
    expect(daytimeClosed.isBlocked).toBe(true);
  });

  it("defaults to 24/7 OPEN when schedule is missing, invalid, or startup equals shutdown", () => {
    const nowMs = Date.parse("2026-11-30T03:00:00+07:00");

    expect(
      evaluateOperatingStatus({ maintainMode: false, startup: null, shutdown: null }, nowMs).status
    ).toBe("OPEN");
    expect(
      evaluateOperatingStatus({ maintainMode: false, startup: "25:99", shutdown: "23:00" }, nowMs).status
    ).toBe("OPEN");
    expect(
      evaluateOperatingStatus({ maintainMode: false, startup: "08:00", shutdown: "08:00" }, nowMs).status
    ).toBe("OPEN");
  });

  it("extracts Asia/Ho_Chi_Minh wall-clock components regardless of host timezone", () => {
    // 17:15:30 UTC is 00:15:30 next day in UTC+7
    const components = getVietnamTimeComponents(Date.parse("2026-11-30T17:15:30Z"));
    expect(components.hour).toBe(0);
    expect(components.minute).toBe(15);
    expect(components.second).toBe(30);
    expect(components.formattedTime).toBe("00:15:30");
  });

  it("reads runtime env vars on server with fallback to NEXT_PUBLIC_*", () => {
    vi.stubEnv("MAINTAIN_MODE", "1");
    vi.stubEnv("STARTUP", "07:30");
    vi.stubEnv("SHUTDOWN", "22:30");

    expect(readServerOperatingConfig()).toEqual({
      maintainMode: true,
      startup: "07:30",
      shutdown: "22:30",
    });
  });
});
