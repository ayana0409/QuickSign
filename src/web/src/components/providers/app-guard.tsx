"use client";

import React, { useEffect, useRef, useState } from "react";
import {
  Clock,
  Moon,
  ShieldCheck,
  Wrench,
  X,
} from "@phosphor-icons/react";
import { DoubleBezelCard } from "@/components/ui/double-bezel-card";
import { LanguageSwitcher } from "@/components/ui/language-switcher";
import { useTranslation } from "@/i18n/language-context";
import {
  evaluateOperatingStatus,
  setRuntimeScheduleState,
  type OperatingEvaluation,
  type OperatingScheduleConfig,
} from "@/lib/operating-schedule";

interface AppGuardProps {
  config: OperatingScheduleConfig;
  serverNowMs: number;
  children: React.ReactNode;
}

const SHUTDOWN_WARNING_THRESHOLD_MINUTES = 30;

function GuardStatusScreen({
  evaluation,
  variant,
}: {
  evaluation: OperatingEvaluation;
  variant: "MAINTENANCE" | "OFF_HOURS";
}) {
  const { t } = useTranslation();
  const isMaintenance = variant === "MAINTENANCE";

  const badge = isMaintenance
    ? t.common.guard.maintenanceBadge
    : t.common.guard.offHoursBadge;
  const title = isMaintenance
    ? t.common.guard.maintenanceTitle
    : t.common.guard.offHoursTitle;
  const description = isMaintenance
    ? t.common.guard.maintenanceDescription
    : t.common.guard.offHoursDescription;

  // Single-accent lock per screen state: amber for maintenance, emerald for scheduled off-hours.
  const ambientGlowStyle = isMaintenance
    ? "radial-gradient(ellipse 65% 50% at 22% 20%, rgba(245, 158, 11, 0.09), transparent 70%)"
    : "radial-gradient(ellipse 65% 50% at 22% 20%, rgba(16, 185, 129, 0.09), transparent 70%)";

  const pillClasses = isMaintenance
    ? "inline-flex items-center gap-2 rounded-full px-3 py-1 text-[11px] font-medium tracking-wide bg-amber-500/10 text-amber-300 ring-1 ring-amber-500/25"
    : "inline-flex items-center gap-2 rounded-full px-3 py-1 text-[11px] font-medium tracking-wide bg-emerald-500/10 text-emerald-300 ring-1 ring-emerald-500/25";

  const statusDotClasses = isMaintenance
    ? "h-1.5 w-1.5 rounded-full bg-amber-400"
    : "h-1.5 w-1.5 rounded-full bg-emerald-400";

  const accentIconColor = isMaintenance ? "text-amber-400" : "text-emerald-400";

  return (
    <div className="relative z-10 flex min-h-[100dvh] w-full flex-col justify-between overflow-hidden">
      <div
        className="pointer-events-none fixed inset-0 z-0"
        style={{ background: ambientGlowStyle }}
        aria-hidden="true"
      />

      <header className="relative z-10 mx-auto flex w-full max-w-5xl items-center justify-between px-4 pt-6 sm:px-6 sm:pt-8">
        <div className="flex items-center gap-2.5">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-white/[0.04] ring-1 ring-white/10">
            <ShieldCheck size={18} weight="light" className="text-emerald-400" />
          </div>
          <span className="text-sm font-semibold tracking-tight text-white">
            {t.common.brandName}
          </span>
        </div>

        <LanguageSwitcher />
      </header>

      <main className="relative z-10 mx-auto flex w-full max-w-5xl flex-1 items-center px-4 py-12 sm:px-6 sm:py-16">
        <div className="animate-guard-enter grid w-full grid-cols-1 items-center gap-8 lg:grid-cols-12 lg:gap-12">
          {/* Editorial Narrative Pane */}
          <div className="space-y-6 lg:col-span-7">
            <span className={pillClasses}>
              <span className={statusDotClasses} aria-hidden="true" />
              {isMaintenance ? (
                <Wrench size={13} weight="light" />
              ) : (
                <Moon size={13} weight="light" />
              )}
              <span>{badge}</span>
            </span>

            <div className="space-y-4">
              <h1 className="text-3xl font-semibold tracking-tight text-white leading-[1.12] sm:text-4xl lg:text-[2.75rem]">
                {title}
              </h1>
              <p className="max-w-[52ch] text-base leading-relaxed text-zinc-400">
                {description}
              </p>
            </div>

            <div className="space-y-2.5 border-t border-white/[0.06] pt-6">
              <div className="flex items-center gap-2.5 text-sm text-zinc-300">
                <ShieldCheck
                  size={16}
                  weight="light"
                  className={accentIconColor}
                />
                <span>{t.common.guard.statusNote}</span>
              </div>
              {!isMaintenance ? (
                <p className="pl-[26px] text-xs text-zinc-500">
                  {t.common.guard.retryHint}
                </p>
              ) : null}
            </div>
          </div>

          {/* Machined Double-Bezel Timepiece Card */}
          <div className="lg:col-span-5">
            <DoubleBezelCard innerClassName="space-y-6">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium uppercase tracking-[0.14em] text-zinc-400">
                  {t.common.guard.currentTimeLabel}
                </span>
                <Clock size={16} weight="light" className={accentIconColor} />
              </div>

              <div>
                <p className="font-mono text-4xl font-medium tracking-tight tabular-nums text-white sm:text-5xl">
                  {evaluation.vietnamTime.formattedTime}
                </p>
                <p className="mt-2 text-xs text-zinc-500">
                  {t.common.guard.timezoneNote}
                </p>
              </div>

              {evaluation.hasSchedule &&
              evaluation.startupLabel &&
              evaluation.shutdownLabel ? (
                <div className="flex items-center justify-between border-t border-white/[0.06] pt-5">
                  <span className="text-xs font-medium uppercase tracking-[0.12em] text-zinc-400">
                    {t.common.guard.operatingHoursLabel}
                  </span>
                  <span className="font-mono text-sm font-medium tabular-nums text-zinc-200">
                    {evaluation.startupLabel} – {evaluation.shutdownLabel}
                  </span>
                </div>
              ) : null}
            </DoubleBezelCard>
          </div>
        </div>
      </main>

      <footer className="relative z-10 mx-auto w-full max-w-5xl px-4 pb-6 sm:px-6">
        <p className="text-xs text-zinc-600">{t.common.brandTagline}</p>
      </footer>
    </div>
  );
}

function ShutdownWarningBanner({
  remainingMinutes,
  shutdownLabel,
  onDismiss,
}: {
  remainingMinutes: number;
  shutdownLabel: string | null;
  onDismiss: () => void;
}) {
  const { t } = useTranslation();

  return (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none fixed inset-x-0 top-4 z-30 flex justify-center px-4"
    >
      <div className="animate-guard-enter pointer-events-auto inline-flex max-w-full items-center gap-3 rounded-full bg-[#0B0C10]/90 px-4 py-2 text-xs text-amber-200 backdrop-blur-xl ring-1 ring-amber-400/25 shadow-[0_16px_40px_-12px_rgba(0,0,0,0.7)] transition-all duration-500 ease-[cubic-bezier(0.32,0.72,0,1)] sm:text-sm">
        <span
          className="h-2 w-2 shrink-0 rounded-full bg-amber-400"
          aria-hidden="true"
        />
        <Clock size={15} weight="light" className="shrink-0 text-amber-300" />
        <span className="truncate">
          {t.common.guard.shutdownWarningPrefix}{" "}
          <strong className="font-mono font-semibold tabular-nums text-amber-100">
            {remainingMinutes} {t.common.guard.shutdownWarningMinutes}
          </strong>
          {shutdownLabel ? (
            <>
              {" "}
              ({t.common.guard.shutdownWarningAt}{" "}
              <span className="font-mono tabular-nums">{shutdownLabel}</span>)
            </>
          ) : null}
        </span>

        <button
          type="button"
          onClick={onDismiss}
          aria-label={t.common.guard.dismissWarning}
          className="inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-full bg-white/[0.04] text-amber-300 transition-all duration-300 ease-[cubic-bezier(0.32,0.72,0,1)] hover:bg-amber-500/20 hover:text-amber-100 active:scale-[0.94]"
        >
          <X size={13} weight="light" />
        </button>
      </div>
    </div>
  );
}

export function AppGuard({ config, serverNowMs, children }: AppGuardProps) {
  // Initialize clock offset before child effects run so HTTP clients use server-aligned time.
  const [clockOffsetMs] = useState<number>(() => {
    const offset =
      typeof window !== "undefined" ? serverNowMs - Date.now() : 0;
    if (typeof window !== "undefined") {
      setRuntimeScheduleState(config, offset);
    }
    return offset;
  });

  // Render first pass deterministically from serverNowMs to guarantee zero hydration mismatch.
  const [nowMs, setNowMs] = useState<number>(serverNowMs);
  const [dismissedWarning, setDismissedWarning] = useState<boolean>(false);
  const lastConfigKeyRef = useRef<string>("");

  useEffect(() => {
    const configKey = `${config.maintainMode}|${config.startup ?? ""}|${config.shutdown ?? ""}`;
    if (lastConfigKeyRef.current !== configKey) {
      lastConfigKeyRef.current = configKey;
      setRuntimeScheduleState(config, clockOffsetMs);
    }

    const tick = () => {
      setNowMs(Date.now() + clockOffsetMs);
    };

    tick();
    const timerId = window.setInterval(tick, 1000);
    return () => {
      window.clearInterval(timerId);
    };
  }, [config, clockOffsetMs]);

  const evaluation = evaluateOperatingStatus(config, nowMs);

  if (evaluation.status === "MAINTENANCE") {
    return <GuardStatusScreen evaluation={evaluation} variant="MAINTENANCE" />;
  }

  if (evaluation.status === "OFF_HOURS") {
    return <GuardStatusScreen evaluation={evaluation} variant="OFF_HOURS" />;
  }

  const showShutdownWarning =
    !dismissedWarning &&
    evaluation.remainingMinutes !== null &&
    evaluation.remainingMinutes > 0 &&
    evaluation.remainingMinutes <= SHUTDOWN_WARNING_THRESHOLD_MINUTES;

  return (
    <>
      {showShutdownWarning && evaluation.remainingMinutes !== null ? (
        <ShutdownWarningBanner
          remainingMinutes={evaluation.remainingMinutes}
          shutdownLabel={evaluation.shutdownLabel}
          onDismiss={() => setDismissedWarning(true)}
        />
      ) : null}
      {children}
    </>
  );
}
