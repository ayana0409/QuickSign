"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  CaretDown,
  Certificate,
  CheckCircle,
  CircleNotch,
  MagnifyingGlass,
  Prohibit,
  WarningCircle,
} from "@phosphor-icons/react";
import { clsx } from "clsx";
import { CopyButton } from "@/components/ui/copy-button";
import { DoubleBezelCard } from "@/components/ui/double-bezel-card";
import { EmptyState } from "@/components/ui/empty-state";
import { FormField } from "@/components/ui/form-field";
import { ModalDialog } from "@/components/ui/modal-dialog";
import type { AdminCertificateStatusFilter } from "@/features/admin/types/admin.types";
import { isValidUuid } from "@/features/admin/utils/admin-certificate-query";
import { useAuth } from "@/features/auth/context/auth-context";
import type { CertificateResponseDto } from "@/features/certificates/types/certificate.types";
import { mapErrorMessage } from "@/i18n/map-error-message";
import { useTranslation } from "@/i18n/language-context";
import { adminService } from "@/services/admin.service";
import { certificateService } from "@/services/certificate.service";
import { uiStyles } from "@/styles/ui.styles";

const PAGE_SIZE = 10;

export function AdminCertificatesManager() {
  const { t, locale } = useTranslation();
  const { user } = useAuth();

  // List & filter state
  const [items, setItems] = useState<CertificateResponseDto[]>([]);
  const [totalCount, setTotalCount] = useState(0);
  const [statusFilter, setStatusFilter] =
    useState<AdminCertificateStatusFilter>("all");
  const [searchInput, setSearchInput] = useState("");
  const [appliedSearch, setAppliedSearch] = useState("");
  const [skipCount, setSkipCount] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [successMessage, setSuccessMessage] = useState<string | null>(null);

  // Quick lookup by GUID state
  const [quickId, setQuickId] = useState("");
  const [quickError, setQuickError] = useState<string | null>(null);
  const [quickLoading, setQuickLoading] = useState(false);

  // Emergency revoke modal state
  const [revokeTarget, setRevokeTarget] =
    useState<CertificateResponseDto | null>(null);
  const [invalidatedFrom, setInvalidatedFrom] = useState("");
  const [revokeReason, setRevokeReason] = useState("");
  const [revokeError, setRevokeError] = useState<string | null>(null);
  const [revoking, setRevoking] = useState(false);

  const loadCertificates = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true);
      setLoadError(null);
      try {
        const res = await adminService.getAllCertificates(
          {
            status: statusFilter,
            search: appliedSearch,
            skipCount,
            maxResultCount: PAGE_SIZE,
          },
          signal
        );
        setItems(res.items);
        setTotalCount(res.totalCount);
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") {
          return;
        }
        setLoadError(err);
      } finally {
        setLoading(false);
      }
    },
    [statusFilter, appliedSearch, skipCount]
  );

  useEffect(() => {
    const controller = new AbortController();
    void loadCertificates(controller.signal);
    return () => {
      controller.abort();
    };
  }, [loadCertificates]);

  const openRevokeModal = (cert: CertificateResponseDto) => {
    setRevokeError(null);
    setRevokeReason("");
    setInvalidatedFrom("");
    setRevokeTarget(cert);
  };

  const handleQuickLookup = async (e: React.FormEvent) => {
    e.preventDefault();
    setQuickError(null);
    setSuccessMessage(null);

    const trimmed = quickId.trim();
    if (!isValidUuid(trimmed)) {
      setQuickError(t.admin.certificates.quickLookup.invalidUuid);
      return;
    }

    setQuickLoading(true);
    try {
      const cert = await certificateService.getById(trimmed);
      if (cert.status === 3) {
        setQuickError(t.admin.certificates.quickLookup.alreadyRevoked);
        return;
      }
      openRevokeModal(cert);
    } catch (err) {
      setQuickError(mapErrorMessage(err, t.errors));
    } finally {
      setQuickLoading(false);
    }
  };

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setSkipCount(0);
    setAppliedSearch(searchInput.trim());
  };

  const handleClearFilters = () => {
    setSearchInput("");
    setAppliedSearch("");
    setStatusFilter("all");
    setSkipCount(0);
  };

  const handleStatusChange = (next: AdminCertificateStatusFilter) => {
    setStatusFilter(next);
    setSkipCount(0);
  };

  const handleRevokeSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!revokeTarget) return;
    setRevokeError(null);

    const trimmedReason = revokeReason.trim();
    if (trimmedReason.length < 5) {
      setRevokeError(t.admin.certificates.revokeModal.reasonRequired);
      return;
    }

    setRevoking(true);
    try {
      await adminService.revokeAnyCertificate(revokeTarget.id, {
        invalidatedFrom: invalidatedFrom
          ? new Date(invalidatedFrom).toISOString()
          : null,
        reason: trimmedReason,
      });
      setRevokeTarget(null);
      setQuickId("");
      setSuccessMessage(t.admin.certificates.revokeSuccess);
      await loadCertificates();
    } catch (err) {
      setRevokeError(mapErrorMessage(err, t.errors));
    } finally {
      setRevoking(false);
    }
  };

  const formatDate = (iso: string) =>
    new Date(iso).toLocaleDateString(locale === "vi" ? "vi-VN" : "en-US");

  const resolveOwner = (cert: CertificateResponseDto) => {
    const ownerName =
      cert.ownerUserName ||
      (cert.userId === user?.userId ? user.userName : null);
    const ownerEmail =
      cert.ownerEmail || (cert.userId === user?.userId ? user.email : null);
    const shortUserId =
      cert.userId.length > 14
        ? `${cert.userId.slice(0, 8)}…${cert.userId.slice(-4)}`
        : cert.userId;

    return { ownerName, ownerEmail, shortUserId };
  };

  const statusOptions: { key: AdminCertificateStatusFilter; label: string }[] = [
    { key: "all", label: t.admin.certificates.filters.all },
    { key: 1, label: t.admin.certificates.filters.active },
    { key: 2, label: t.admin.certificates.filters.expired },
    { key: 3, label: t.admin.certificates.filters.revoked },
  ];

  const rangeFrom = totalCount === 0 ? 0 : skipCount + 1;
  const rangeTo = Math.min(skipCount + items.length, totalCount);
  const hasPrev = skipCount > 0;
  const hasNext = skipCount + PAGE_SIZE < totalCount;

  return (
    <div className="space-y-6">
      <div className="space-y-1.5">
        <span className={uiStyles.typography.eyebrowBadge}>
          {t.admin.certificates.eyebrow}
        </span>
        <h1 className={uiStyles.typography.sectionTitle}>
          {t.admin.certificates.title}
        </h1>
        <p className={uiStyles.typography.bodyMuted}>
          {t.admin.certificates.subtitle}
        </p>
      </div>

      {successMessage && (
        <div className={uiStyles.alert.success} role="status">
          <CheckCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
          <span>{successMessage}</span>
        </div>
      )}

      {/* Quick Emergency Revoke by Certificate GUID */}
      <DoubleBezelCard>
        <form onSubmit={handleQuickLookup} className="space-y-4">
          <div className="space-y-1">
            <h2 className="text-base font-semibold text-white">
              {t.admin.certificates.quickLookup.title}
            </h2>
            <p className="text-xs text-zinc-400">
              {t.admin.certificates.quickLookup.description}
            </p>
          </div>

          {quickError && (
            <div className={uiStyles.alert.error} role="alert">
              <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
              <span>{quickError}</span>
            </div>
          )}

          <div className="flex flex-col sm:flex-row gap-3">
            <input
              type="text"
              value={quickId}
              onChange={(e) => setQuickId(e.target.value)}
              placeholder={t.admin.certificates.quickLookup.placeholder}
              disabled={quickLoading}
              className={`${uiStyles.input.fieldBase} font-mono`}
            />
            <button
              type="submit"
              disabled={quickLoading}
              className={`${uiStyles.button.dangerPill} shrink-0`}
            >
              <Prohibit size={15} weight="light" />
              <span>
                {quickLoading
                  ? t.admin.certificates.quickLookup.searching
                  : t.admin.certificates.quickLookup.button}
              </span>
            </button>
          </div>
        </form>
      </DoubleBezelCard>

      {/* Filter Pills + Search */}
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          {statusOptions.map((opt) => {
            const active = statusFilter === opt.key;
            return (
              <button
                key={String(opt.key)}
                type="button"
                onClick={() => handleStatusChange(opt.key)}
                className={clsx(
                  uiStyles.filter.pillBase,
                  active
                    ? uiStyles.filter.pillActive
                    : uiStyles.filter.pillInactive
                )}
              >
                {opt.label}
              </button>
            );
          })}
        </div>

        <form
          onSubmit={handleSearchSubmit}
          className="flex flex-col sm:flex-row gap-2.5"
        >
          <div className="relative flex-1">
            <input
              type="text"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              placeholder={t.admin.certificates.filters.searchPlaceholder}
              className={uiStyles.input.fieldBase}
            />
          </div>
          <div className="flex items-center gap-2">
            <button type="submit" className={uiStyles.button.ghostPill}>
              <MagnifyingGlass size={15} weight="light" />
              <span>{t.admin.certificates.filters.searchButton}</span>
            </button>
            {(appliedSearch || statusFilter !== "all") && (
              <button
                type="button"
                onClick={handleClearFilters}
                className={uiStyles.button.ghostPill}
              >
                <span>{t.admin.certificates.filters.clearSearch}</span>
              </button>
            )}
          </div>
        </form>
      </div>

      {loading && (
        <div className="flex items-center gap-3 py-12 text-sm text-zinc-400">
          <CircleNotch size={20} weight="light" className="animate-spin text-amber-400" />
          <span>{t.common.loading}</span>
        </div>
      )}

      {loadError !== null && (
        <div className={uiStyles.alert.error} role="alert">
          <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
          <span>{mapErrorMessage(loadError, t.errors)}</span>
        </div>
      )}

      {!loading && loadError === null && items.length === 0 && (
        <EmptyState
          icon={<Certificate size={24} weight="light" />}
          title={t.admin.certificates.emptyTitle}
          description={t.admin.certificates.emptyDesc}
        />
      )}

      {!loading && items.length > 0 && (
        <div className="space-y-4">
          <p className="text-xs text-zinc-400">
            {t.admin.certificates.summary
              .replace("{from}", String(rangeFrom))
              .replace("{to}", String(rangeTo))
              .replace("{total}", String(totalCount))}
          </p>

          {/* Desktop Table */}
          <div className={uiStyles.table.wrapper}>
            <table className={uiStyles.table.table}>
              <thead className={uiStyles.table.thead}>
                <tr>
                  <th className={uiStyles.table.th}>
                    {t.admin.certificates.columns.owner}
                  </th>
                  <th className={uiStyles.table.th}>
                    {t.admin.certificates.columns.status}
                  </th>
                  <th className={uiStyles.table.th}>
                    {t.admin.certificates.columns.algorithm}
                  </th>
                  <th className={uiStyles.table.th}>
                    {t.admin.certificates.columns.validity}
                  </th>
                  <th className={`${uiStyles.table.th} text-right`}>
                    {t.admin.certificates.columns.actions}
                  </th>
                </tr>
              </thead>
              <tbody>
                {items.map((cert) => {
                  const badgeClass =
                    cert.status === 1
                      ? uiStyles.badge.emerald
                      : cert.status === 3
                      ? uiStyles.badge.danger
                      : uiStyles.badge.amber;
                  const { ownerName, ownerEmail, shortUserId } = resolveOwner(cert);

                  return (
                    <tr key={cert.id} className={uiStyles.table.tr}>
                      <td className={uiStyles.table.td}>
                        <div className="space-y-1 max-w-sm">
                          <p className="font-medium text-white break-words">
                            {cert.subjectName}
                          </p>
                          {(ownerName || ownerEmail) ? (
                            <p className="text-xs text-zinc-300 break-words">
                              {ownerName ?? ""}
                              {ownerName && ownerEmail ? " • " : ""}
                              {ownerEmail ? (
                                <span className="text-zinc-400">{ownerEmail}</span>
                              ) : null}
                            </p>
                          ) : (
                            <p className="font-mono text-[11px] text-zinc-500">
                              {t.admin.certificates.fields.userId}: {shortUserId}
                            </p>
                          )}
                          <details className="pt-0.5">
                            <summary className="cursor-pointer text-[11px] text-zinc-500 hover:text-zinc-300 select-none">
                              {t.admin.certificates.fields.detailsToggle}
                            </summary>
                            <div className="mt-1.5 space-y-1 rounded-xl bg-white/[0.02] p-2.5 ring-1 ring-white/[0.06] font-mono text-[11px] text-zinc-400">
                              <p className="break-all">
                                {t.admin.certificates.fields.userId}: {cert.userId}
                              </p>
                              <p className="break-all">
                                {t.admin.certificates.fields.serial}: {cert.serialNumber}
                              </p>
                            </div>
                          </details>
                        </div>
                      </td>
                      <td className={uiStyles.table.td}>
                        <div className="space-y-1">
                          <span className={badgeClass}>
                            {t.dashboard.certificates.statuses[cert.status]}
                          </span>
                          {cert.revokedReason && (
                            <p className="text-[11px] text-rose-300 max-w-[200px] break-words">
                              {cert.revokedReason}
                            </p>
                          )}
                        </div>
                      </td>
                      <td className={uiStyles.table.td}>
                        <span className={uiStyles.badge.zinc}>
                          {t.dashboard.certificates.algorithms[cert.algorithm]}
                        </span>
                      </td>
                      <td className={uiStyles.table.td}>
                        <div className="text-xs text-zinc-300 space-y-0.5">
                          <p>
                            {t.admin.certificates.fields.createdAt}:{" "}
                            {formatDate(cert.createdAt)}
                          </p>
                          <p>
                            {t.admin.certificates.fields.expiresAt}:{" "}
                            {formatDate(cert.expiresAt)}
                          </p>
                          {cert.revokedAt && (
                            <p className="text-rose-300">
                              {t.admin.certificates.fields.revokedAt}:{" "}
                              {formatDate(cert.revokedAt)}
                            </p>
                          )}
                        </div>
                      </td>
                      <td className={`${uiStyles.table.td} text-right`}>
                        <div className="inline-flex items-center gap-2">
                          <CopyButton
                            value={cert.id}
                            label={t.admin.certificates.fields.copy}
                            copiedLabel={t.admin.certificates.fields.copied}
                          />
                          {cert.status === 1 && (
                            <button
                              type="button"
                              onClick={() => openRevokeModal(cert)}
                              className={uiStyles.button.dangerPill}
                            >
                              <Prohibit size={15} weight="light" />
                              <span>{t.admin.certificates.revokeAction}</span>
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {/* Mobile Stacked Summary Cards */}
          <div className="md:hidden space-y-3">
            {items.map((cert) => {
              const badgeClass =
                cert.status === 1
                  ? uiStyles.badge.emerald
                  : cert.status === 3
                  ? uiStyles.badge.danger
                  : uiStyles.badge.amber;
              const { ownerName, ownerEmail, shortUserId } = resolveOwner(cert);

              return (
                <DoubleBezelCard key={cert.id}>
                  <div className="space-y-4">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className={badgeClass}>
                        {t.dashboard.certificates.statuses[cert.status]}
                      </span>
                      <span className={uiStyles.badge.zinc}>
                        {t.dashboard.certificates.algorithms[cert.algorithm]}
                      </span>
                    </div>

                    <div className="space-y-1">
                      <h3 className="text-sm font-semibold text-white break-words">
                        {cert.subjectName}
                      </h3>
                      {(ownerName || ownerEmail) ? (
                        <p className="text-xs text-zinc-300 break-words">
                          {ownerName ?? ""}
                          {ownerName && ownerEmail ? " • " : ""}
                          {ownerEmail ? (
                            <span className="text-zinc-400">{ownerEmail}</span>
                          ) : null}
                        </p>
                      ) : (
                        <p className="font-mono text-xs text-zinc-500">
                          {t.admin.certificates.fields.userId}: {shortUserId}
                        </p>
                      )}
                    </div>

                    <div className="grid grid-cols-2 gap-2.5 text-xs">
                      <div className={uiStyles.card.metricTile}>
                        <p className="text-[11px] text-zinc-500">
                          {t.admin.certificates.fields.createdAt}
                        </p>
                        <p className="mt-1 text-zinc-200">
                          {formatDate(cert.createdAt)}
                        </p>
                      </div>
                      <div className={uiStyles.card.metricTile}>
                        <p className="text-[11px] text-zinc-500">
                          {t.admin.certificates.fields.expiresAt}
                        </p>
                        <p className="mt-1 text-zinc-200">
                          {formatDate(cert.expiresAt)}
                        </p>
                      </div>
                    </div>

                    {cert.revokedReason && (
                      <p className="text-xs text-rose-300">
                        {t.admin.certificates.fields.revokedReason}:{" "}
                        {cert.revokedReason}
                      </p>
                    )}

                    <details className={uiStyles.detailsDrawer.root}>
                      <summary className={uiStyles.detailsDrawer.summary}>
                        <span>{t.admin.certificates.fields.detailsToggle}</span>
                        <CaretDown size={14} weight="light" />
                      </summary>
                      <div className={uiStyles.detailsDrawer.body}>
                        <div className="space-y-1">
                          <p className="text-[11px] uppercase tracking-wider text-zinc-500">
                            {t.admin.certificates.fields.certId}
                          </p>
                          <div className="flex flex-col gap-2">
                            <p className="font-mono text-xs text-zinc-200 break-all">
                              {cert.id}
                            </p>
                            <CopyButton
                              value={cert.id}
                              label={t.admin.certificates.fields.copy}
                              copiedLabel={t.admin.certificates.fields.copied}
                            />
                          </div>
                        </div>

                        <div className="space-y-1 pt-2 border-t border-white/[0.05]">
                          <p className="text-[11px] uppercase tracking-wider text-zinc-500">
                            {t.admin.certificates.fields.userId}
                          </p>
                          <p className="font-mono text-xs text-zinc-300 break-all">
                            {cert.userId}
                          </p>
                        </div>

                        <div className="space-y-1 pt-2 border-t border-white/[0.05]">
                          <p className="text-[11px] uppercase tracking-wider text-zinc-500">
                            {t.admin.certificates.fields.serial}
                          </p>
                          <p className="font-mono text-xs text-zinc-300 break-all">
                            {cert.serialNumber}
                          </p>
                        </div>
                      </div>
                    </details>

                    {cert.status === 1 && (
                      <button
                        type="button"
                        onClick={() => openRevokeModal(cert)}
                        className={`${uiStyles.button.dangerPill} w-full`}
                      >
                        <Prohibit size={15} weight="light" />
                        <span>{t.admin.certificates.revokeAction}</span>
                      </button>
                    )}
                  </div>
                </DoubleBezelCard>
              );
            })}
          </div>

          {/* Pagination */}
          {(hasPrev || hasNext) && (
            <div className="flex items-center justify-between pt-2">
              <button
                type="button"
                disabled={!hasPrev}
                onClick={() => setSkipCount((prev) => Math.max(0, prev - PAGE_SIZE))}
                className={`${uiStyles.button.ghostPill} disabled:opacity-40 disabled:pointer-events-none`}
              >
                {t.admin.certificates.prevPage}
              </button>
              <button
                type="button"
                disabled={!hasNext}
                onClick={() => setSkipCount((prev) => prev + PAGE_SIZE)}
                className={`${uiStyles.button.ghostPill} disabled:opacity-40 disabled:pointer-events-none`}
              >
                {t.admin.certificates.nextPage}
              </button>
            </div>
          )}
        </div>
      )}

      {/* Emergency Revoke Confirmation Modal */}
      <ModalDialog
        open={Boolean(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
        title={t.admin.certificates.revokeModal.title}
      >
        <form onSubmit={handleRevokeSubmit} className="space-y-4">
          <div className={uiStyles.alert.warning} role="status">
            <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
            <span>{t.admin.certificates.revokeModal.warning}</span>
          </div>

          {revokeTarget && (() => {
            const { ownerName, ownerEmail } = resolveOwner(revokeTarget);
            return (
              <div className="rounded-2xl bg-white/[0.03] p-4 ring-1 ring-white/[0.08] space-y-1.5 text-xs">
                <p className="text-zinc-400">
                  {t.admin.certificates.revokeModal.targetOwner}:{" "}
                  <span className="text-white font-medium break-words">
                    {revokeTarget.subjectName}
                  </span>
                </p>
                {(ownerName || ownerEmail) && (
                  <p className="text-zinc-400">
                    {ownerName ?? ""}
                    {ownerName && ownerEmail ? " • " : ""}
                    {ownerEmail ?? ""}
                  </p>
                )}
                <p className="text-zinc-400">
                  {t.admin.certificates.revokeModal.targetUserId}:{" "}
                  <span className="font-mono text-zinc-200 break-all">
                    {revokeTarget.userId}
                  </span>
                </p>
                <p className="text-zinc-400">
                  {t.admin.certificates.revokeModal.targetSerial}:{" "}
                  <span className="font-mono text-zinc-200 break-all">
                    {revokeTarget.serialNumber}
                  </span>
                </p>
              </div>
            );
          })()}

          {revokeError && (
            <div className={uiStyles.alert.error} role="alert">
              <WarningCircle size={18} weight="fill" className="shrink-0 mt-0.5" />
              <span>{revokeError}</span>
            </div>
          )}

          <FormField
            label={t.admin.certificates.revokeModal.dateLabel}
            type="datetime-local"
            value={invalidatedFrom}
            onChange={(e) => setInvalidatedFrom(e.target.value)}
            disabled={revoking}
          />

          <FormField
            label={t.admin.certificates.revokeModal.reasonLabel}
            placeholder={t.admin.certificates.revokeModal.reasonPlaceholder}
            value={revokeReason}
            onChange={(e) => setRevokeReason(e.target.value)}
            disabled={revoking}
          />

          <div className="flex flex-col-reverse sm:flex-row justify-end gap-2.5 pt-2">
            <button
              type="button"
              onClick={() => setRevokeTarget(null)}
              className={uiStyles.button.ghostPill}
            >
              {t.admin.certificates.revokeModal.cancel}
            </button>
            <button
              type="submit"
              disabled={revoking}
              className={uiStyles.button.dangerPill}
            >
              <Prohibit size={15} weight="light" />
              <span>
                {revoking
                  ? t.admin.certificates.revokeModal.submitting
                  : t.admin.certificates.revokeModal.submit}
              </span>
            </button>
          </div>
        </form>
      </ModalDialog>
    </div>
  );
}
