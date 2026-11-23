"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  ArrowsClockwise,
  Certificate,
  CircleNotch,
  Key,
  ShieldCheck,
  WarningCircle,
} from "@phosphor-icons/react";
import { DoubleBezelCard } from "@/components/ui/double-bezel-card";
import { computeVerificationRatios } from "@/features/admin/utils/admin-certificate-query";
import type { DashboardOverviewStatsDto } from "@/features/statistics/types/statistics.types";
import { mapErrorMessage } from "@/i18n/map-error-message";
import { useTranslation } from "@/i18n/language-context";
import { adminService } from "@/services/admin.service";
import { uiStyles } from "@/styles/ui.styles";

export function AdminStatisticsView() {
  const { t, locale } = useTranslation();
  const [stats, setStats] = useState<DashboardOverviewStatsDto | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);

  const loadStats = useCallback(async (isRefresh = false) => {
    if (isRefresh) {
      setRefreshing(true);
    } else {
      setLoading(true);
    }
    setError(null);

    try {
      const data = await adminService.getSystemOverview();
      setStats(data);
      setLastUpdated(new Date());
    } catch (err) {
      setError(err);
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void loadStats(false);
  }, [loadStats]);

  if (loading) {
    return (
      <div className="flex items-center gap-3 py-12 text-sm text-zinc-400">
        <CircleNotch size={20} weight="light" className="animate-spin text-amber-400" />
        <span>{t.common.loading}</span>
      </div>
    );
  }

  if (error) {
    return (
      <div className={uiStyles.alert.error} role="alert">
        <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
        <span>{mapErrorMessage(error, t.errors)}</span>
      </div>
    );
  }

  const totalSigned = stats?.totalSignedDocuments ?? 0;
  const totalVerifications = stats?.totalVerifications ?? 0;
  const uniqueVerifications = stats?.uniqueVerifications ?? 0;
  const tamperedAlerts = stats?.tamperedAlerts ?? 0;

  const { uniqueRatePct, tamperedRatePct } = computeVerificationRatios(
    totalVerifications,
    uniqueVerifications,
    tamperedAlerts
  );

  const kpis = [
    {
      label: t.admin.statistics.kpis.totalSigned,
      value: totalSigned,
      tone: "text-white",
    },
    {
      label: t.admin.statistics.kpis.totalVerifications,
      value: totalVerifications,
      tone: "text-white",
    },
    {
      label: t.admin.statistics.kpis.uniqueVerifications,
      value: uniqueVerifications,
      tone: "text-emerald-400",
    },
    {
      label: t.admin.statistics.kpis.tamperedAlerts,
      value: tamperedAlerts,
      tone: tamperedAlerts > 0 ? "text-rose-400" : "text-zinc-300",
    },
  ];

  const formattedTime = lastUpdated
    ? lastUpdated.toLocaleTimeString(locale === "vi" ? "vi-VN" : "en-US")
    : "";

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-4">
        <div className="space-y-1.5">
          <span className={uiStyles.typography.eyebrowBadge}>
            {t.admin.statistics.eyebrow}
          </span>
          <h1 className={uiStyles.typography.sectionTitle}>
            {t.admin.statistics.title}
          </h1>
          <p className={uiStyles.typography.bodyMuted}>
            {t.admin.statistics.subtitle}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          {formattedTime && (
            <span className="text-xs text-zinc-500">
              {t.admin.statistics.lastUpdated.replace("{time}", formattedTime)}
            </span>
          )}
          <button
            type="button"
            disabled={refreshing}
            onClick={() => void loadStats(true)}
            className={uiStyles.button.ghostPill}
          >
            <ArrowsClockwise
              size={15}
              weight="light"
              className={refreshing ? "animate-spin" : undefined}
            />
            <span>
              {refreshing
                ? t.admin.statistics.refreshing
                : t.admin.statistics.refresh}
            </span>
          </button>
        </div>
      </div>

      {/* Headline KPIs (F-Pattern Row 1) */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 sm:gap-4">
        {kpis.map((kpi) => (
          <div key={kpi.label} className={uiStyles.card.metricTile}>
            <p className="text-xs text-zinc-400">{kpi.label}</p>
            <p
              className={`mt-2 text-2xl sm:text-3xl font-semibold tracking-tight ${kpi.tone}`}
            >
              {kpi.value}
            </p>
          </div>
        ))}
      </div>

      {/* Verification Trust Indicators + Active Infrastructure (Row 2) */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <DoubleBezelCard>
          <div className="space-y-5">
            <div className="flex items-center gap-2.5">
              <ShieldCheck size={20} weight="duotone" className="text-emerald-400" />
              <h2 className="text-base font-semibold text-white">
                {t.admin.statistics.trust.title}
              </h2>
            </div>

            <div className="space-y-4">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-zinc-400">
                    {t.admin.statistics.trust.uniqueRateLabel}
                  </span>
                  <span className="font-mono font-medium text-emerald-400">
                    {uniqueRatePct}%
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-white/[0.06]">
                  <div
                    className="h-full rounded-full bg-emerald-400 transition-all duration-500"
                    style={{ width: `${uniqueRatePct}%` }}
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-zinc-400">
                    {t.admin.statistics.trust.tamperedRateLabel}
                  </span>
                  <span
                    className={`font-mono font-medium ${
                      tamperedAlerts > 0 ? "text-rose-400" : "text-zinc-300"
                    }`}
                  >
                    {tamperedRatePct}%
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-white/[0.06]">
                  <div
                    className={`h-full rounded-full transition-all duration-500 ${
                      tamperedAlerts > 0 ? "bg-rose-400" : "bg-zinc-600"
                    }`}
                    style={{ width: `${tamperedRatePct}%` }}
                  />
                </div>
              </div>
            </div>

            <p className="text-xs text-zinc-400 leading-relaxed">
              {tamperedAlerts > 0
                ? t.admin.statistics.trust.hasAlertsHint
                : t.admin.statistics.trust.noAlertsHint}
            </p>
          </div>
        </DoubleBezelCard>

        <DoubleBezelCard>
          <div className="flex h-full flex-col justify-between gap-5">
            <div className="space-y-4">
              <h2 className="text-base font-semibold text-white">
                {t.admin.statistics.infrastructure.title}
              </h2>

              <div className="grid grid-cols-2 gap-3">
                <div className={uiStyles.card.metricTile}>
                  <div className="flex items-center gap-2 text-xs text-zinc-400">
                    <Certificate size={15} weight="light" className="text-amber-400" />
                    <span>{t.admin.statistics.infrastructure.activeCerts}</span>
                  </div>
                  <p className="mt-2 text-2xl font-semibold text-white">
                    {stats?.activeCertificates ?? 0}
                  </p>
                </div>

                <div className={uiStyles.card.metricTile}>
                  <div className="flex items-center gap-2 text-xs text-zinc-400">
                    <Key size={15} weight="light" className="text-emerald-400" />
                    <span>{t.admin.statistics.infrastructure.activeApiKeys}</span>
                  </div>
                  <p className="mt-2 text-2xl font-semibold text-white">
                    {stats?.activeApiKeys ?? 0}
                  </p>
                </div>
              </div>
            </div>

            <div>
              <Link
                href="/admin/certificates"
                className={uiStyles.button.ghostPill}
              >
                <Certificate size={15} weight="light" />
                <span>{t.admin.statistics.infrastructure.manageCerts}</span>
              </Link>
            </div>
          </div>
        </DoubleBezelCard>
      </div>
    </div>
  );
}
