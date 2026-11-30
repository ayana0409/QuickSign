import { ApiClientError } from "@/services/http/api-error";

export type OperatingStatus = "OPEN" | "MAINTENANCE" | "OFF_HOURS";
export type OperatingErrorCode = "SYSTEM_MAINTENANCE" | "SYSTEM_OFF_HOURS";

export interface OperatingScheduleConfig {
  maintainMode: boolean;
  startup: string | null;
  shutdown: string | null;
}

export interface VietnamTimeComponents {
  hour: number;
  minute: number;
  second: number;
  minutesSinceMidnight: number;
  formattedTime: string;
}

export interface OperatingEvaluation {
  status: OperatingStatus;
  isBlocked: boolean;
  errorCode: OperatingErrorCode | null;
  hasSchedule: boolean;
  startupLabel: string | null;
  shutdownLabel: string | null;
  remainingMinutes: number | null;
  vietnamTime: VietnamTimeComponents;
}

interface RuntimeScheduleState {
  initialized: boolean;
  config: OperatingScheduleConfig;
  clockOffsetMs: number;
}

const MINUTES_PER_DAY = 24 * 60;
const SCHEDULE_STATE_SYMBOL = Symbol.for("quicksign.operatingScheduleState");

const vietnamTimeFormatter = new Intl.DateTimeFormat("en-GB", {
  timeZone: "Asia/Ho_Chi_Minh",
  hourCycle: "h23",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
});

function getGlobalScheduleState(): RuntimeScheduleState | null {
  return (
    (globalThis as Record<symbol, RuntimeScheduleState | undefined>)[
      SCHEDULE_STATE_SYMBOL
    ] ?? null
  );
}

function setGlobalScheduleState(state: RuntimeScheduleState | null): void {
  const store = globalThis as Record<symbol, RuntimeScheduleState | undefined>;
  if (state === null) {
    delete store[SCHEDULE_STATE_SYMBOL];
    return;
  }
  store[SCHEDULE_STATE_SYMBOL] = state;
}

/**
 * Reads runtime operating schedule settings from environment variables.
 * Prefers server-side runtime env vars with fallback to NEXT_PUBLIC_* vars.
 */
export function readServerOperatingConfig(): OperatingScheduleConfig {
  const rawMaintain = (
    process.env.MAINTAIN_MODE ??
    process.env.NEXT_PUBLIC_MAINTAIN_MODE ??
    ""
  )
    .trim()
    .toLowerCase();

  const rawStartup = (
    process.env.STARTUP ??
    process.env.NEXT_PUBLIC_STARTUP ??
    ""
  ).trim();

  const rawShutdown = (
    process.env.SHUTDOWN ??
    process.env.NEXT_PUBLIC_SHUTDOWN ??
    ""
  ).trim();

  return {
    maintainMode: rawMaintain === "true" || rawMaintain === "1",
    startup: rawStartup || null,
    shutdown: rawShutdown || null,
  };
}

/**
 * Parses an "HH:mm" string into minutes since midnight (0..1439).
 * Returns null if the format or numeric bounds are invalid.
 */
export function parseTimeToMinutes(raw?: string | null): number | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  const match = /^(\d{1,2}):(\d{2})$/.exec(trimmed);
  if (!match) return null;

  const hours = Number(match[1]);
  const minutes = Number(match[2]);
  if (
    !Number.isInteger(hours) ||
    !Number.isInteger(minutes) ||
    hours < 0 ||
    hours > 23 ||
    minutes < 0 ||
    minutes > 59
  ) {
    return null;
  }

  return hours * 60 + minutes;
}

function formatMinutesAsClock(totalMinutes: number): string {
  const normalized =
    ((totalMinutes % MINUTES_PER_DAY) + MINUTES_PER_DAY) % MINUTES_PER_DAY;
  const hours = String(Math.floor(normalized / 60)).padStart(2, "0");
  const minutes = String(normalized % 60).padStart(2, "0");
  return `${hours}:${minutes}`;
}

/**
 * Extracts wall-clock time components in Asia/Ho_Chi_Minh (UTC+7).
 */
export function getVietnamTimeComponents(nowMs: number): VietnamTimeComponents {
  const parts = vietnamTimeFormatter.formatToParts(new Date(nowMs));
  let hour = 0;
  let minute = 0;
  let second = 0;

  for (const part of parts) {
    if (part.type === "hour") hour = Number(part.value) % 24;
    else if (part.type === "minute") minute = Number(part.value);
    else if (part.type === "second") second = Number(part.value);
  }

  const formattedTime = `${String(hour).padStart(2, "0")}:${String(minute).padStart(2, "0")}:${String(second).padStart(2, "0")}`;

  return {
    hour,
    minute,
    second,
    minutesSinceMidnight: hour * 60 + minute,
    formattedTime,
  };
}

/**
 * Evaluates whether the application is open, in maintenance, or outside operating hours.
 * Supports both same-day (STARTUP < SHUTDOWN) and overnight (STARTUP > SHUTDOWN) windows
 * using half-open [STARTUP, SHUTDOWN) intervals in UTC+7.
 */
export function evaluateOperatingStatus(
  config: OperatingScheduleConfig,
  nowMs: number
): OperatingEvaluation {
  const vietnamTime = getVietnamTimeComponents(nowMs);
  const startupMinutes = parseTimeToMinutes(config.startup);
  const shutdownMinutes = parseTimeToMinutes(config.shutdown);
  const hasSchedule =
    startupMinutes !== null &&
    shutdownMinutes !== null &&
    startupMinutes !== shutdownMinutes;

  const startupLabel = hasSchedule ? formatMinutesAsClock(startupMinutes) : null;
  const shutdownLabel = hasSchedule
    ? formatMinutesAsClock(shutdownMinutes)
    : null;

  if (config.maintainMode) {
    return {
      status: "MAINTENANCE",
      isBlocked: true,
      errorCode: "SYSTEM_MAINTENANCE",
      hasSchedule,
      startupLabel,
      shutdownLabel,
      remainingMinutes: null,
      vietnamTime,
    };
  }

  if (!hasSchedule) {
    return {
      status: "OPEN",
      isBlocked: false,
      errorCode: null,
      hasSchedule: false,
      startupLabel: null,
      shutdownLabel: null,
      remainingMinutes: null,
      vietnamTime,
    };
  }

  const current = vietnamTime.minutesSinceMidnight;
  const isSameDay = startupMinutes < shutdownMinutes;
  const isOpen = isSameDay
    ? current >= startupMinutes && current < shutdownMinutes
    : current >= startupMinutes || current < shutdownMinutes;

  if (!isOpen) {
    return {
      status: "OFF_HOURS",
      isBlocked: true,
      errorCode: "SYSTEM_OFF_HOURS",
      hasSchedule: true,
      startupLabel,
      shutdownLabel,
      remainingMinutes: null,
      vietnamTime,
    };
  }

  const remainingMinutes = isSameDay
    ? shutdownMinutes - current
    : current >= startupMinutes
      ? MINUTES_PER_DAY - current + shutdownMinutes
      : shutdownMinutes - current;

  return {
    status: "OPEN",
    isBlocked: false,
    errorCode: null,
    hasSchedule: true,
    startupLabel,
    shutdownLabel,
    remainingMinutes,
    vietnamTime,
  };
}

/**
 * Synchronizes runtime schedule configuration and server-to-client clock offset
 * so HTTP clients can block outgoing requests immediately without extra network calls.
 */
export function setRuntimeScheduleState(
  config: OperatingScheduleConfig,
  clockOffsetMs = 0
): void {
  setGlobalScheduleState({
    initialized: true,
    config,
    clockOffsetMs,
  });
}

/**
 * Clears the runtime schedule state (used in unit tests).
 */
export function resetRuntimeScheduleState(): void {
  setGlobalScheduleState(null);
}

/**
 * Checks whether the client is currently permitted to dispatch backend requests.
 * Throws ApiClientError (503) immediately when maintenance or off-hours mode is active.
 */
export function assertSystemOperating(): void {
  const state = getGlobalScheduleState();
  if (!state?.initialized) {
    return;
  }

  const effectiveNowMs = Date.now() + state.clockOffsetMs;
  const evaluation = evaluateOperatingStatus(state.config, effectiveNowMs);
  if (evaluation.isBlocked && evaluation.errorCode) {
    throw new ApiClientError({
      errorCode: evaluation.errorCode,
      httpStatus: 503,
      timestamp: new Date(effectiveNowMs).toISOString(),
    });
  }
}
