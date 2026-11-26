"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowUpRight,
  ArrowsClockwise,
  CaretDown,
  CheckCircle,
  CircleNotch,
  HardDrives,
  ShieldCheck,
  Trash,
  WarningCircle,
} from "@phosphor-icons/react";
import { clsx } from "clsx";
import { CopyButton } from "@/components/ui/copy-button";
import { DoubleBezelCard } from "@/components/ui/double-bezel-card";
import { EmptyState } from "@/components/ui/empty-state";
import { FormField } from "@/components/ui/form-field";
import { ModalDialog } from "@/components/ui/modal-dialog";
import type {
  AdminStorageSummaryDto,
  StorageCleanupJobStatusDto,
  StorageCleanupPreviewResponseDto,
} from "@/features/admin/types/admin.types";
import { useTranslation } from "@/i18n/language-context";
import { mapErrorMessage } from "@/i18n/map-error-message";
import { adminService } from "@/services/admin.service";
import { ApiClientError } from "@/services/http/api-error";
import { uiStyles } from "@/styles/ui.styles";

const AGE_PRESETS = [0, 30, 90, 180, 365] as const;
const POLL_INTERVAL_MS = 1500;

function isJobActive(
  job: StorageCleanupJobStatusDto | null | undefined
): boolean {
  return job?.status === "QUEUED" || job?.status === "RUNNING";
}

function shortenId(value: string): string {
  return value.length > 16 ? `${value.slice(0, 8)}…${value.slice(-4)}` : value;
}

export function AdminStorageManager() {
  const { t, locale } = useTranslation();

  // Summary & polling state
  const [summary, setSummary] = useState<AdminStorageSummaryDto | null>(null);
  const [loadingSummary, setLoadingSummary] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [error, setError] = useState<unknown>(null);

  // Cleanup criteria & preview state
  const [olderThanDaysInput, setOlderThanDaysInput] = useState<string>("90");
  const [searchInput, setSearchInput] = useState<string>("");
  const [validationError, setValidationError] = useState<string | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [preview, setPreview] =
    useState<StorageCleanupPreviewResponseDto | null>(null);

  // Confirm modal & background job progress state
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [enqueueing, setEnqueueing] = useState(false);
  const [trackedJob, setTrackedJob] =
    useState<StorageCleanupJobStatusDto | null>(null);
  const [attachedNotice, setAttachedNotice] = useState(false);

  const pollTimerRef = useRef<number | null>(null);

  const formatDate = useCallback(
    (iso: string) =>
      new Date(iso).toLocaleDateString(locale === "vi" ? "vi-VN" : "en-US"),
    [locale]
  );

  const formatDateTime = useCallback(
    (iso: string) =>
      new Date(iso).toLocaleString(locale === "vi" ? "vi-VN" : "en-US", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
      }),
    [locale]
  );

  const loadSummary = useCallback(async (silent = false) => {
    if (!silent) {
      setLoadingSummary(true);
    } else {
      setRefreshing(true);
    }
    setError(null);

    try {
      const data = await adminService.getStorageSummary();
      setSummary(data);
      setLastUpdated(new Date());
      if (data.activeJob) {
        setTrackedJob(data.activeJob);
      } else if (data.lastJob) {
        setTrackedJob((prev) => prev ?? data.lastJob ?? null);
      }
    } catch (err) {
      setError(err);
    } finally {
      setLoadingSummary(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void loadSummary(false);
  }, [loadSummary]);

  // Poll active background job every 1.5s until terminal state
  useEffect(() => {
    if (!trackedJob || !isJobActive(trackedJob)) {
      return;
    }

    let cancelled = false;
    const jobId = trackedJob.jobId;

    const poll = async () => {
      try {
        const latest = await adminService.getStorageCleanupJob(jobId);
        if (cancelled) return;
        setTrackedJob(latest);

        if (!isJobActive(latest)) {
          setAttachedNotice(false);
          setPreview(null);
          void loadSummary(true);
        } else {
          pollTimerRef.current = window.setTimeout(poll, POLL_INTERVAL_MS);
        }
      } catch {
        if (!cancelled) {
          pollTimerRef.current = window.setTimeout(poll, POLL_INTERVAL_MS * 2);
        }
      }
    };

    pollTimerRef.current = window.setTimeout(poll, POLL_INTERVAL_MS);

    return () => {
      cancelled = true;
      if (pollTimerRef.current !== null) {
        window.clearTimeout(pollTimerRef.current);
        pollTimerRef.current = null;
      }
    };
  }, [trackedJob?.jobId, trackedJob?.status, loadSummary]);

  const parseOlderThanDays = (): number | null => {
    const parsed = Number.parseInt(olderThanDaysInput.trim(), 10);
    if (!Number.isFinite(parsed) || parsed < 0 || parsed > 3650) {
      setValidationError(t.admin.storage.filters.invalidDays);
      return null;
    }
    setValidationError(null);
    return parsed;
  };

  const handlePreview = async (e: React.FormEvent) => {
    e.preventDefault();
    const days = parseOlderThanDays();
    if (days === null) return;

    setPreviewing(true);
    setError(null);
    try {
      const result = await adminService.previewStorageCleanup({
        olderThanDays: days,
        search: searchInput.trim() || undefined,
        previewLimit: 20,
      });
      setPreview(result);
    } catch (err) {
      setError(err);
    } finally {
      setPreviewing(false);
    }
  };

  const handleConfirmCleanup = async () => {
    const days = parseOlderThanDays();
    if (days === null) return;

    setEnqueueing(true);
    setError(null);
    setAttachedNotice(false);

    try {
      const job = await adminService.enqueueStorageCleanup({
        olderThanDays: days,
        search: searchInput.trim() || undefined,
      });
      setTrackedJob(job);
      setConfirmOpen(false);
    } catch (err) {
      if (
        err instanceof ApiClientError &&
        err.payload.errorCode === "STORAGE_CLEANUP_ALREADY_RUNNING"
      ) {
        const activeJobId = err.payload.details?.activeJobId;
        if (typeof activeJobId === "string" && activeJobId.length > 0) {
          try {
            const activeJob =
              await adminService.getStorageCleanupJob(activeJobId);
            setTrackedJob(activeJob);
            setAttachedNotice(true);
            setConfirmOpen(false);
            return;
          } catch {
            // Fall through to standard localized error alert
          }
        }
      }
      setError(err);
      setConfirmOpen(false);
    } finally {
      setEnqueueing(false);
    }
  };

  const totalPdf = summary?.totalPdfDocuments ?? 0;
  const storedPdf = summary?.storedPdfDocuments ?? 0;
  const purgedPdf = summary?.purgedPdfDocuments ?? 0;

  const storedRatePct =
    totalPdf > 0 ? Math.round((storedPdf / totalPdf) * 100) : 0;
  const purgedRatePct =
    totalPdf > 0 ? Math.round((purgedPdf / totalPdf) * 100) : 0;

  const activeRunning = isJobActive(trackedJob);
  const progressRatio =
    trackedJob && trackedJob.totalCandidates > 0
      ? Math.min(1, trackedJob.processedCount / trackedJob.totalCandidates)
      : trackedJob?.status === "COMPLETED" ||
          trackedJob?.status === "COMPLETED_WITH_WARNINGS"
        ? 1
        : 0;
  const progressPercent = Math.round(progressRatio * 100);

  const formattedTime = lastUpdated
    ? lastUpdated.toLocaleTimeString(locale === "vi" ? "vi-VN" : "en-US")
    : "";

  const kpis = [
    {
      label: t.admin.storage.kpis.totalPdf,
      value: totalPdf,
      tone: "text-white",
    },
    {
      label: t.admin.storage.kpis.storedPdf,
      value: storedPdf,
      tone: "text-amber-300",
    },
    {
      label: t.admin.storage.kpis.purgedPdf,
      value: purgedPdf,
      tone: "text-emerald-400",
    },
  ];

  return (
    <div className="space-y-6">
      {/* Header matching AdminStatisticsView */}
      <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-4">
        <div className="space-y-1.5">
          <span className={uiStyles.typography.eyebrowBadge}>
            {t.admin.storage.eyebrow}
          </span>
          <h1 className={uiStyles.typography.sectionTitle}>
            {t.admin.storage.title}
          </h1>
          <p className={uiStyles.typography.bodyMuted}>
            {t.admin.storage.subtitle}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          {formattedTime && (
            <span className="text-xs text-zinc-500">
              {t.admin.storage.lastUpdated.replace("{time}", formattedTime)}
            </span>
          )}
          <button
            type="button"
            disabled={refreshing}
            onClick={() => void loadSummary(true)}
            className={uiStyles.button.ghostPill}
          >
            <ArrowsClockwise
              size={15}
              weight="light"
              className={refreshing ? "animate-spin" : undefined}
            />
            <span>
              {refreshing
                ? t.admin.storage.refreshing
                : t.admin.storage.refresh}
            </span>
          </button>
        </div>
      </div>

      {error !== null && (
        <div className={uiStyles.alert.error} role="alert">
          <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
          <span>{mapErrorMessage(error, t.errors)}</span>
        </div>
      )}

      {attachedNotice && (
        <div className={uiStyles.alert.warning} role="status">
          <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
          <span>{t.admin.storage.job.attachedNotice}</span>
        </div>
      )}

      {/* Row 1: Headline Storage Metric Tiles (matching AdminStatisticsView) */}
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 sm:gap-4">
        {loadingSummary
          ? [0, 1, 2].map((idx) => (
              <div key={idx} className={uiStyles.card.metricTile}>
                <div className="h-3 w-28 rounded-full bg-white/[0.06] animate-pulse" />
                <div className="mt-3 h-8 w-20 rounded-xl bg-white/[0.08] animate-pulse" />
              </div>
            ))
          : kpis.map((kpi) => (
              <div key={kpi.label} className={uiStyles.card.metricTile}>
                <p className="text-xs text-zinc-400">{kpi.label}</p>
                <p
                  className={`mt-2 text-2xl sm:text-3xl font-semibold tracking-tight tabular-nums ${kpi.tone}`}
                >
                  {kpi.value}
                </p>
              </div>
            ))}
      </div>

      {/* Live / Latest Background Job Progress Card */}
      {trackedJob && (
        <DoubleBezelCard>
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2.5">
                {activeRunning ? (
                  <CircleNotch
                    size={18}
                    weight="light"
                    className="animate-spin text-amber-400"
                  />
                ) : trackedJob.status === "COMPLETED" ? (
                  <CheckCircle
                    size={18}
                    weight="duotone"
                    className="text-emerald-400"
                  />
                ) : (
                  <WarningCircle
                    size={18}
                    weight="duotone"
                    className="text-amber-400"
                  />
                )}
                <h2 className="text-base font-semibold text-white">
                  {activeRunning
                    ? t.admin.storage.job.activeTitle
                    : t.admin.storage.job.lastTitle}
                </h2>
              </div>

              <span
                className={
                  trackedJob.status === "COMPLETED"
                    ? uiStyles.badge.emerald
                    : trackedJob.status === "FAILED"
                      ? uiStyles.badge.danger
                      : uiStyles.badge.amber
                }
              >
                {t.admin.storage.job.statuses[trackedJob.status]}
              </span>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="text-zinc-400">
                  {t.admin.storage.job.progress
                    .replace("{processed}", String(trackedJob.processedCount))
                    .replace("{total}", String(trackedJob.totalCandidates))}
                </span>
                <span className="font-mono font-medium text-zinc-200 tabular-nums">
                  {progressPercent}%
                </span>
              </div>
              <div className="h-2 w-full overflow-hidden rounded-full bg-white/[0.06]">
                <div
                  className={clsx(
                    "h-full w-full origin-left rounded-full transition-transform duration-700 ease-[cubic-bezier(0.32,0.72,0,1)]",
                    trackedJob.status === "FAILED"
                      ? "bg-rose-400"
                      : trackedJob.status === "COMPLETED_WITH_WARNINGS"
                        ? "bg-amber-400"
                        : "bg-emerald-400"
                  )}
                  style={{ transform: `scaleX(${progressRatio})` }}
                />
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <span className={uiStyles.badge.emerald}>
                {t.admin.storage.job.deletedCount.replace(
                  "{count}",
                  String(trackedJob.deletedCount)
                )}
              </span>
              {trackedJob.failedCount > 0 && (
                <span className={uiStyles.badge.danger}>
                  {t.admin.storage.job.failedCount.replace(
                    "{count}",
                    String(trackedJob.failedCount)
                  )}
                </span>
              )}
              {trackedJob.dbSyncPendingCount > 0 && (
                <span className={uiStyles.badge.amber}>
                  {t.admin.storage.job.dbSyncPendingCount.replace(
                    "{count}",
                    String(trackedJob.dbSyncPendingCount)
                  )}
                </span>
              )}
            </div>

            {trackedJob.dbSyncPendingCount > 0 && (
              <p className="text-xs text-zinc-400 leading-relaxed">
                {t.admin.storage.job.selfHealHint}
              </p>
            )}
          </div>
        </DoubleBezelCard>
      )}

      {/* Row 2: Asymmetrical Bento Split (5 cols Storage Footprint + 7 cols Cleanup Controls) */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
        <div className="lg:col-span-5">
          <DoubleBezelCard className="h-full" innerClassName="h-full">
            <div className="flex h-full flex-col justify-between gap-6">
              <div className="space-y-5">
                <div className="flex items-center gap-2.5">
                  <ShieldCheck
                    size={20}
                    weight="duotone"
                    className="text-emerald-400"
                  />
                  <h2 className="text-base font-semibold text-white">
                    {t.admin.storage.footprint.title}
                  </h2>
                </div>

                <div className="space-y-4">
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs">
                      <span className="text-zinc-400">
                        {t.admin.storage.footprint.storedRateLabel}
                      </span>
                      <span className="font-mono font-medium text-amber-300 tabular-nums">
                        {storedRatePct}%
                      </span>
                    </div>
                    <div className="h-2 w-full overflow-hidden rounded-full bg-white/[0.06]">
                      <div
                        className="h-full w-full origin-left rounded-full bg-amber-400 transition-transform duration-700 ease-[cubic-bezier(0.32,0.72,0,1)]"
                        style={{ transform: `scaleX(${storedRatePct / 100})` }}
                      />
                    </div>
                  </div>

                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs">
                      <span className="text-zinc-400">
                        {t.admin.storage.footprint.purgedRateLabel}
                      </span>
                      <span className="font-mono font-medium text-emerald-400 tabular-nums">
                        {purgedRatePct}%
                      </span>
                    </div>
                    <div className="h-2 w-full overflow-hidden rounded-full bg-white/[0.06]">
                      <div
                        className="h-full w-full origin-left rounded-full bg-emerald-400 transition-transform duration-700 ease-[cubic-bezier(0.32,0.72,0,1)]"
                        style={{ transform: `scaleX(${purgedRatePct / 100})` }}
                      />
                    </div>
                  </div>
                </div>
              </div>

              <p className="text-xs text-zinc-400 leading-relaxed pt-3 border-t border-white/[0.06]">
                {t.admin.storage.footprint.assuranceHint}
              </p>
            </div>
          </DoubleBezelCard>
        </div>

        <div className="lg:col-span-7">
          <DoubleBezelCard className="h-full" innerClassName="h-full">
            <form
              onSubmit={(e) => void handlePreview(e)}
              className="flex h-full flex-col justify-between gap-5"
            >
              <div className="space-y-5">
                <div className="space-y-1">
                  <h2 className="text-base font-semibold text-white">
                    {t.admin.storage.filters.title}
                  </h2>
                  <p className="text-xs text-zinc-400 leading-relaxed">
                    {t.admin.storage.filters.description}
                  </p>
                </div>

                {/* Preset Age Pills (44px touch targets matching AdminCertificatesManager) */}
                <div className="flex flex-wrap items-center gap-2">
                  {AGE_PRESETS.map((preset) => {
                    const active = olderThanDaysInput === String(preset);
                    return (
                      <button
                        key={preset}
                        type="button"
                        onClick={() => {
                          setOlderThanDaysInput(String(preset));
                          setValidationError(null);
                        }}
                        className={clsx(
                          uiStyles.filter.pillBase,
                          active
                            ? uiStyles.filter.pillActive
                            : uiStyles.filter.pillInactive
                        )}
                      >
                        {preset === 0
                          ? t.admin.storage.filters.allDaysPreset
                          : t.admin.storage.filters.daysSuffix.replace(
                              "{days}",
                              String(preset)
                            )}
                      </button>
                    );
                  })}
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                  <div className="sm:col-span-4">
                    <FormField
                      label={t.admin.storage.filters.olderThanLabel}
                      type="number"
                      min={0}
                      max={3650}
                      value={olderThanDaysInput}
                      onChange={(e) => {
                        setOlderThanDaysInput(e.target.value);
                        if (validationError) setValidationError(null);
                      }}
                      error={validationError ?? undefined}
                      disabled={previewing || activeRunning}
                    />
                  </div>
                  <div className="sm:col-span-8">
                    <FormField
                      label={t.admin.storage.filters.searchLabel}
                      type="text"
                      value={searchInput}
                      onChange={(e) => setSearchInput(e.target.value)}
                      placeholder={t.admin.storage.filters.searchPlaceholder}
                      disabled={previewing || activeRunning}
                    />
                  </div>
                </div>
              </div>

              {/* Signature Button-in-Button Island Primary CTA */}
              <div className="pt-1">
                <button
                  type="submit"
                  disabled={previewing || activeRunning}
                  className={uiStyles.button.islandPrimary}
                >
                  <span>
                    {previewing
                      ? t.admin.storage.filters.previewing
                      : t.admin.storage.filters.previewButton}
                  </span>
                  <span className={uiStyles.button.islandIconWrap}>
                    {previewing ? (
                      <CircleNotch
                        size={16}
                        weight="light"
                        className="animate-spin"
                      />
                    ) : (
                      <ArrowUpRight size={16} weight="light" />
                    )}
                  </span>
                </button>
              </div>
            </form>
          </DoubleBezelCard>
        </div>
      </div>

      {/* Row 3: Preview Candidates (Desktop Table + Mobile Stacked Summary Cards) */}
      {preview && (
        <div className="space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-3">
            <div className="space-y-1">
              <h2 className="text-base font-semibold text-white">
                {t.admin.storage.preview.title}
              </h2>
              <p className="text-xs text-zinc-400">
                {t.admin.storage.preview.matchedSummary
                  .replace("{count}", String(preview.totalMatchedCount))
                  .replace("{cutoff}", formatDateTime(preview.cutoffUtc))}
              </p>
              {preview.totalMatchedCount > 0 && (
                <p className="text-xs text-zinc-500">
                  {t.admin.storage.preview.sampleHint.replace(
                    "{shown}",
                    String(preview.sampleItems.length)
                  )}
                </p>
              )}
            </div>

            {preview.totalMatchedCount > 0 && (
              <button
                type="button"
                disabled={activeRunning}
                onClick={() => setConfirmOpen(true)}
                className={`${uiStyles.button.dangerPill} shrink-0 self-start sm:self-auto`}
              >
                <Trash size={15} weight="light" />
                <span>
                  {t.admin.storage.preview.runCleanupButton.replace(
                    "{count}",
                    String(preview.totalMatchedCount)
                  )}
                </span>
              </button>
            )}
          </div>

          {preview.totalMatchedCount === 0 ? (
            <EmptyState
              icon={<HardDrives size={24} weight="light" />}
              title={t.admin.storage.preview.emptyTitle}
              description={t.admin.storage.preview.emptyDesc}
            />
          ) : (
            <>
              {/* Desktop Table */}
              <div className={uiStyles.table.wrapper}>
                <table className={uiStyles.table.table}>
                  <thead className={uiStyles.table.thead}>
                    <tr>
                      <th className={uiStyles.table.th}>
                        {t.admin.storage.preview.columns.document}
                      </th>
                      <th className={uiStyles.table.th}>
                        {t.admin.storage.preview.columns.owner}
                      </th>
                      <th className={uiStyles.table.th}>
                        {t.admin.storage.preview.columns.verifications}
                      </th>
                      <th className={`${uiStyles.table.th} text-right`}>
                        {t.admin.storage.preview.columns.createdAt}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {preview.sampleItems.map((item) => (
                      <tr key={item.id} className={uiStyles.table.tr}>
                        <td className={uiStyles.table.td}>
                          <div className="space-y-1 max-w-md">
                            <p className="font-medium text-white truncate">
                              {item.documentName}
                            </p>
                            <div className="flex flex-wrap items-center gap-2">
                              <span className={uiStyles.typography.monoCode}>
                                {item.documentCode}
                              </span>
                              <CopyButton
                                value={item.documentCode}
                                label={t.admin.storage.preview.copyCode}
                                copiedLabel={t.admin.storage.preview.copiedCode}
                              />
                            </div>
                            <details className="pt-0.5">
                              <summary className="cursor-pointer text-[11px] text-zinc-500 hover:text-zinc-300 select-none">
                                {t.admin.storage.preview.detailsToggle}
                              </summary>
                              <div className="mt-1.5 rounded-xl bg-white/[0.02] p-2.5 ring-1 ring-white/[0.06] font-mono text-[11px] text-zinc-400 break-all">
                                {item.storagePath}
                              </div>
                            </details>
                          </div>
                        </td>
                        <td className={uiStyles.table.td}>
                          <span
                            className="font-mono text-xs text-zinc-300"
                            title={item.userId}
                          >
                            {shortenId(item.userId)}
                          </span>
                        </td>
                        <td className={uiStyles.table.td}>
                          <span className="text-zinc-200 tabular-nums">
                            {item.totalVerifyCount}
                          </span>
                        </td>
                        <td className={`${uiStyles.table.td} text-right`}>
                          <span className="text-xs text-zinc-400">
                            {formatDate(item.createdAt)}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              {/* Mobile Stacked Summary Cards (AGENT.md §4.3) */}
              <div className="md:hidden space-y-3">
                {preview.sampleItems.map((item) => (
                  <DoubleBezelCard key={item.id}>
                    <div className="space-y-4">
                      <div className="space-y-1.5">
                        <p className="text-sm font-semibold text-white break-words">
                          {item.documentName}
                        </p>
                        <div className="flex flex-wrap items-center gap-2">
                          <span className={uiStyles.typography.monoCode}>
                            {item.documentCode}
                          </span>
                          <CopyButton
                            value={item.documentCode}
                            label={t.admin.storage.preview.copyCode}
                            copiedLabel={t.admin.storage.preview.copiedCode}
                          />
                        </div>
                      </div>

                      <div className="grid grid-cols-2 gap-2.5 text-xs">
                        <div className={uiStyles.card.metricTile}>
                          <p className="text-[11px] text-zinc-500">
                            {t.admin.storage.preview.columns.verifications}
                          </p>
                          <p className="mt-1 text-zinc-200 tabular-nums">
                            {item.totalVerifyCount}
                          </p>
                        </div>
                        <div className={uiStyles.card.metricTile}>
                          <p className="text-[11px] text-zinc-500">
                            {t.admin.storage.preview.columns.createdAt}
                          </p>
                          <p className="mt-1 text-zinc-200">
                            {formatDate(item.createdAt)}
                          </p>
                        </div>
                      </div>

                      <details className={uiStyles.detailsDrawer.root}>
                        <summary className={uiStyles.detailsDrawer.summary}>
                          <span>{t.admin.storage.preview.detailsToggle}</span>
                          <CaretDown size={14} weight="light" />
                        </summary>
                        <div className={uiStyles.detailsDrawer.body}>
                          <div className="space-y-1">
                            <p className="text-[11px] uppercase tracking-wider text-zinc-500">
                              {t.admin.storage.preview.columns.owner}
                            </p>
                            <p className="font-mono text-xs text-zinc-300 break-all">
                              {item.userId}
                            </p>
                          </div>
                          <div className="space-y-1 pt-2 border-t border-white/[0.05]">
                            <p className="text-[11px] uppercase tracking-wider text-zinc-500">
                              {t.admin.storage.preview.storagePathLabel}
                            </p>
                            <p className="font-mono text-xs text-zinc-400 break-all">
                              {item.storagePath}
                            </p>
                          </div>
                        </div>
                      </details>
                    </div>
                  </DoubleBezelCard>
                ))}
              </div>
            </>
          )}
        </div>
      )}

      {/* Confirmation Modal using unified ModalDialog (DoubleBezel + native <dialog>) */}
      <ModalDialog
        open={confirmOpen && Boolean(preview)}
        onClose={() => {
          if (!enqueueing) setConfirmOpen(false);
        }}
        title={t.admin.storage.confirmModal.title}
      >
        {preview && (
          <div className="space-y-4">
            <div className={uiStyles.alert.warning} role="status">
              <WarningCircle
                size={18}
                weight="fill"
                className="shrink-0 mt-0.5"
              />
              <span>
                {t.admin.storage.confirmModal.warning
                  .replace("{count}", String(preview.totalMatchedCount))
                  .replace("{cutoff}", formatDateTime(preview.cutoffUtc))}
              </span>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div className={uiStyles.card.metricTile}>
                <p className="text-[11px] text-zinc-500">
                  {t.admin.storage.confirmModal.targetCountLabel}
                </p>
                <p className="mt-1 text-lg font-semibold text-amber-300 tabular-nums">
                  {preview.totalMatchedCount}
                </p>
              </div>
              <div className={uiStyles.card.metricTile}>
                <p className="text-[11px] text-zinc-500">
                  {t.admin.storage.confirmModal.targetCutoffLabel}
                </p>
                <p className="mt-1 text-sm font-medium text-zinc-200">
                  {formatDateTime(preview.cutoffUtc)}
                </p>
              </div>
            </div>

            <p className="text-xs text-zinc-400 leading-relaxed">
              {t.admin.storage.confirmModal.backgroundHint}
            </p>

            <div className="flex flex-col-reverse sm:flex-row justify-end gap-2.5 pt-2">
              <button
                type="button"
                onClick={() => setConfirmOpen(false)}
                disabled={enqueueing}
                className={uiStyles.button.ghostPill}
              >
                {t.admin.storage.confirmModal.cancel}
              </button>
              <button
                type="button"
                onClick={() => void handleConfirmCleanup()}
                disabled={enqueueing}
                className={uiStyles.button.dangerPill}
              >
                {enqueueing ? (
                  <CircleNotch
                    size={15}
                    weight="light"
                    className="animate-spin"
                  />
                ) : (
                  <Trash size={15} weight="light" />
                )}
                <span>
                  {enqueueing
                    ? t.admin.storage.confirmModal.submitting
                    : t.admin.storage.confirmModal.submit}
                </span>
              </button>
            </div>
          </div>
        )}
      </ModalDialog>
    </div>
  );
}
