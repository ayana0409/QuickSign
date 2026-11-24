"use client";

import React, { useState } from "react";
import { clsx } from "clsx";
import { CopyButton } from "@/components/ui/copy-button";
import type { DecodedJwsPayload } from "@/features/verification/utils/jws-input";
import { useTranslation } from "@/i18n/language-context";
import { uiStyles } from "@/styles/ui.styles";

interface VerifiedJwsPayloadBoxProps {
  payload: DecodedJwsPayload;
}

export function VerifiedJwsPayloadBox({ payload }: VerifiedJwsPayloadBoxProps) {
  const { t } = useTranslation();
  const hasTableEntries = Boolean(payload.entries && payload.entries.length > 0);
  const [viewMode, setViewMode] = useState<"table" | "json">(
    hasTableEntries ? "table" : "json"
  );

  const displayJsonText = payload.formattedJson ?? payload.rawText;

  return (
    <div className="rounded-2xl bg-black/30 p-4 ring-1 ring-emerald-500/20 space-y-3">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
        <div className="space-y-0.5">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-emerald-300">
            {t.verify.result.signedPayload.title}
          </h3>
          <p className="text-xs text-zinc-400">
            {t.verify.result.signedPayload.subtitle}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {hasTableEntries && (
            <div className="inline-flex rounded-full bg-white/[0.04] p-0.5 ring-1 ring-white/10">
              <button
                type="button"
                onClick={() => setViewMode("table")}
                className={clsx(
                  "min-h-[36px] rounded-full px-3 py-1 text-xs font-medium transition-colors cursor-pointer",
                  viewMode === "table"
                    ? "bg-emerald-500/20 text-emerald-200"
                    : "text-zinc-400 hover:text-white"
                )}
              >
                {t.verify.result.signedPayload.tableView}
              </button>
              <button
                type="button"
                onClick={() => setViewMode("json")}
                className={clsx(
                  "min-h-[36px] rounded-full px-3 py-1 text-xs font-medium transition-colors cursor-pointer",
                  viewMode === "json"
                    ? "bg-emerald-500/20 text-emerald-200"
                    : "text-zinc-400 hover:text-white"
                )}
              >
                {t.verify.result.signedPayload.jsonView}
              </button>
            </div>
          )}

          <CopyButton
            value={displayJsonText}
            label={t.verify.result.signedPayload.copy}
            copiedLabel={t.verify.result.signedPayload.copied}
          />
        </div>
      </div>

      {hasTableEntries && viewMode === "table" ? (
        <div className="max-h-72 overflow-y-auto grid grid-cols-1 sm:grid-cols-2 gap-2">
          {payload.entries!.map((item) => (
            <div key={item.key} className={uiStyles.card.metricTile}>
              <p className="font-mono text-[11px] text-zinc-400 break-all">
                {item.key}
              </p>
              <p className="mt-1 text-sm font-medium text-white break-words">
                {item.value}
              </p>
            </div>
          ))}
        </div>
      ) : (
        <pre className="max-h-72 overflow-y-auto rounded-xl bg-black/40 p-3 font-mono text-xs text-zinc-200 whitespace-pre-wrap break-words ring-1 ring-white/[0.06]">
          {displayJsonText}
        </pre>
      )}
    </div>
  );
}
