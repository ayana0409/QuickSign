"use client";

import React, { useRef, useState } from "react";
import { clsx } from "clsx";
import { QrCode } from "@phosphor-icons/react";
import type {
  MarginEdgeType,
  PaperSizeType,
  SigningAppearanceDto,
  SigningPageScopeType,
} from "@/features/certificates/types/certificate.types";
import {
  clamp,
  clampCoordinateBox,
  getPaperDimensionsPt,
  getPresetCoordinateRatios,
  normalizeSigningAppearance,
  pointerToPdfRatios,
} from "@/features/certificates/utils/appearance-geometry";
import { useTranslation } from "@/i18n/language-context";
import { uiStyles } from "@/styles/ui.styles";

interface SigningAppearanceEditorProps {
  value: SigningAppearanceDto;
  onChange: (next: SigningAppearanceDto) => void;
  disabled?: boolean;
}

const PAPER_SIZES: PaperSizeType[] = [
  "A4_PORTRAIT",
  "A4_LANDSCAPE",
  "LETTER",
  "AUTO",
  "CUSTOM",
];

const MARGIN_EDGES: MarginEdgeType[] = ["BOTTOM", "TOP", "LEFT", "RIGHT"];

export function SigningAppearanceEditor({
  value,
  onChange,
  disabled = false,
}: SigningAppearanceEditorProps) {
  const { t } = useTranslation();
  const ed = t.dashboard.certificates.appearanceEditor;
  const previewRef = useRef<HTMLDivElement | null>(null);
  const [dragging, setDragging] = useState(false);

  const normalized = normalizeSigningAppearance(value);
  const coord = normalized.coordinate!;
  const margin = normalized.margin!;
  const paperDim = getPaperDimensionsPt(normalized.paperSize, normalized.customPaper);
  const previewBox = clampCoordinateBox(paperDim.widthPt, paperDim.heightPt, coord);

  const updateCoordinateFromPointer = (clientX: number, clientY: number) => {
    if (disabled || !previewRef.current) return;
    const rect = previewRef.current.getBoundingClientRect();
    const { xRatio, yRatio } = pointerToPdfRatios(
      clientX - rect.left,
      clientY - rect.top,
      rect.width,
      rect.height,
      paperDim.widthPt,
      paperDim.heightPt,
      coord.widthPt,
      coord.heightPt
    );

    onChange({
      ...normalized,
      coordinate: {
        ...coord,
        xRatio,
        yRatio,
      },
    });
  };

  const handlePreset = (preset: "bottomRight" | "bottomLeft" | "bottomCenter") => {
    if (disabled) return;
    const { xRatio, yRatio } = getPresetCoordinateRatios(
      preset,
      paperDim.widthPt,
      paperDim.heightPt,
      coord.widthPt,
      coord.heightPt
    );
    onChange({
      ...normalized,
      coordinate: { ...coord, xRatio, yRatio },
    });
  };

  const marginOffsetPercentX = (margin.offsetPt / paperDim.widthPt) * 100;
  const marginOffsetPercentY = (margin.offsetPt / paperDim.heightPt) * 100;

  return (
    <div className="space-y-4 rounded-2xl border border-white/[0.08] bg-white/[0.02] p-4">
      {/* Paper Size Reference */}
      <div className="space-y-2">
        <div className={uiStyles.input.wrapper}>
          <label className={uiStyles.input.label}>{ed.paperSizeLabel}</label>
          <select
            value={normalized.paperSize}
            disabled={disabled}
            onChange={(e) => {
              const nextPaper = e.target.value as PaperSizeType;
              onChange({
                ...normalized,
                paperSize: nextPaper,
                customPaper:
                  nextPaper === "CUSTOM"
                    ? normalized.customPaper ?? { widthPt: 595, heightPt: 842 }
                    : null,
              });
            }}
            className={uiStyles.input.fieldBase}
          >
            {PAPER_SIZES.map((ps) => (
              <option key={ps} value={ps} className="bg-[#0B0C10]">
                {ed.paperSizes[ps]}
              </option>
            ))}
          </select>
        </div>

        {normalized.paperSize === "CUSTOM" && (
          <div className="grid grid-cols-2 gap-3">
            <div className={uiStyles.input.wrapper}>
              <label className={uiStyles.input.label}>{ed.customWidth}</label>
              <input
                type="number"
                min={100}
                max={3000}
                disabled={disabled}
                value={normalized.customPaper?.widthPt ?? 595}
                onChange={(e) =>
                  onChange({
                    ...normalized,
                    customPaper: {
                      widthPt: clamp(Number(e.target.value) || 595, 100, 3000),
                      heightPt: normalized.customPaper?.heightPt ?? 842,
                    },
                  })
                }
                className={uiStyles.input.fieldBase}
              />
            </div>
            <div className={uiStyles.input.wrapper}>
              <label className={uiStyles.input.label}>{ed.customHeight}</label>
              <input
                type="number"
                min={100}
                max={3000}
                disabled={disabled}
                value={normalized.customPaper?.heightPt ?? 842}
                onChange={(e) =>
                  onChange({
                    ...normalized,
                    customPaper: {
                      widthPt: normalized.customPaper?.widthPt ?? 595,
                      heightPt: clamp(Number(e.target.value) || 842, 100, 3000),
                    },
                  })
                }
                className={uiStyles.input.fieldBase}
              />
            </div>
          </div>
        )}

        <p className="text-[11px] text-zinc-400">{ed.paperHint}</p>
      </div>

      {/* Placement Mode Tabs */}
      <div role="tablist" className={uiStyles.tabs.list}>
        <button
          type="button"
          role="tab"
          disabled={disabled}
          aria-selected={normalized.mode === "COORDINATE"}
          onClick={() => onChange({ ...normalized, mode: "COORDINATE" })}
          className={clsx(
            uiStyles.tabs.tabBase,
            normalized.mode === "COORDINATE"
              ? uiStyles.tabs.tabActive
              : uiStyles.tabs.tabInactive
          )}
        >
          {ed.modeCoordinate}
        </button>
        <button
          type="button"
          role="tab"
          disabled={disabled}
          aria-selected={normalized.mode === "MARGIN"}
          onClick={() => onChange({ ...normalized, mode: "MARGIN" })}
          className={clsx(
            uiStyles.tabs.tabBase,
            normalized.mode === "MARGIN"
              ? uiStyles.tabs.tabActive
              : uiStyles.tabs.tabInactive
          )}
        >
          {ed.modeMargin}
        </button>
      </div>

      {/* Mode-specific Controls */}
      {normalized.mode === "COORDINATE" ? (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[11px] text-zinc-400">{ed.presetsLabel}:</span>
            <button
              type="button"
              disabled={disabled}
              onClick={() => handlePreset("bottomLeft")}
              className="min-h-[44px] sm:min-h-[32px] rounded-full border border-white/10 bg-white/[0.04] px-3 text-xs text-zinc-200 hover:bg-white/[0.08] cursor-pointer"
            >
              {ed.presetBottomLeft}
            </button>
            <button
              type="button"
              disabled={disabled}
              onClick={() => handlePreset("bottomCenter")}
              className="min-h-[44px] sm:min-h-[32px] rounded-full border border-white/10 bg-white/[0.04] px-3 text-xs text-zinc-200 hover:bg-white/[0.08] cursor-pointer"
            >
              {ed.presetBottomCenter}
            </button>
            <button
              type="button"
              disabled={disabled}
              onClick={() => handlePreset("bottomRight")}
              className="min-h-[44px] sm:min-h-[32px] rounded-full border border-white/10 bg-white/[0.04] px-3 text-xs text-zinc-200 hover:bg-white/[0.08] cursor-pointer"
            >
              {ed.presetBottomRight}
            </button>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div className={uiStyles.input.wrapper}>
              <label className={uiStyles.input.label}>{ed.boxWidth}</label>
              <input
                type="number"
                min={80}
                max={500}
                disabled={disabled}
                value={coord.widthPt}
                onChange={(e) =>
                  onChange({
                    ...normalized,
                    coordinate: {
                      ...coord,
                      widthPt: clamp(Number(e.target.value) || 200, 80, 500),
                    },
                  })
                }
                className={uiStyles.input.fieldBase}
              />
            </div>
            <div className={uiStyles.input.wrapper}>
              <label className={uiStyles.input.label}>{ed.boxHeight}</label>
              <input
                type="number"
                min={24}
                max={300}
                disabled={disabled}
                value={coord.heightPt}
                onChange={(e) =>
                  onChange({
                    ...normalized,
                    coordinate: {
                      ...coord,
                      heightPt: clamp(Number(e.target.value) || 60, 24, 300),
                    },
                  })
                }
                className={uiStyles.input.fieldBase}
              />
            </div>
          </div>

          <p className="text-[11px] text-zinc-400">{ed.dragHint}</p>
        </div>
      ) : (
        <div className="space-y-3">
          <div className="space-y-1.5">
            <label className={uiStyles.input.label}>{ed.edgeLabel}</label>
            <div className="grid grid-cols-2 gap-2">
              {MARGIN_EDGES.map((edge) => (
                <button
                  key={edge}
                  type="button"
                  disabled={disabled}
                  onClick={() =>
                    onChange({
                      ...normalized,
                      margin: { ...margin, edge },
                    })
                  }
                  className={clsx(
                    "min-h-[44px] rounded-xl border px-3 py-2 text-xs font-medium transition-colors cursor-pointer",
                    margin.edge === edge
                      ? "border-emerald-400/60 bg-emerald-500/15 text-emerald-200"
                      : "border-white/10 bg-white/[0.03] text-zinc-300 hover:bg-white/[0.06]"
                  )}
                >
                  {ed.edges[edge]}
                </button>
              ))}
            </div>
          </div>

          <div className="space-y-1.5">
            <label className={uiStyles.input.label}>
              {ed.offsetLabel.replace("{pt}", String(margin.offsetPt))}
            </label>
            <input
              type="range"
              min={8}
              max={120}
              step={2}
              disabled={disabled}
              value={margin.offsetPt}
              onChange={(e) =>
                onChange({
                  ...normalized,
                  margin: {
                    ...margin,
                    offsetPt: clamp(Number(e.target.value), 8, 120),
                  },
                })
              }
              className="w-full accent-emerald-400"
            />
          </div>

          <div className={uiStyles.input.wrapper}>
            <label className={uiStyles.input.label}>{ed.pageScopeLabel}</label>
            <select
              value={margin.pageScope}
              disabled={disabled}
              onChange={(e) =>
                onChange({
                  ...normalized,
                  margin: {
                    ...margin,
                    pageScope: e.target.value as SigningPageScopeType,
                  },
                })
              }
              className={uiStyles.input.fieldBase}
            >
              <option value="ALL_PAGES" className="bg-[#0B0C10]">
                {ed.scopes.ALL_PAGES}
              </option>
              <option value="LAST_PAGE" className="bg-[#0B0C10]">
                {ed.scopes.LAST_PAGE}
              </option>
            </select>
          </div>

          <label className="flex items-center gap-2.5 text-xs text-zinc-200 cursor-pointer select-none">
            <input
              type="checkbox"
              checked={margin.showQr}
              disabled={disabled}
              onChange={(e) =>
                onChange({
                  ...normalized,
                  margin: { ...margin, showQr: e.target.checked },
                })
              }
              className="h-4 w-4 rounded border-white/20 bg-white/5 accent-emerald-400"
            />
            <span>{ed.showQrLabel}</span>
          </label>
        </div>
      )}

      {/* Interactive Paper Sheet Preview */}
      <div className="flex flex-col items-center gap-2 pt-1">
        <div
          ref={previewRef}
          onPointerDown={(e) => {
            if (normalized.mode !== "COORDINATE" || disabled) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            setDragging(true);
            updateCoordinateFromPointer(e.clientX, e.clientY);
          }}
          onPointerMove={(e) => {
            if (!dragging || normalized.mode !== "COORDINATE") return;
            updateCoordinateFromPointer(e.clientX, e.clientY);
          }}
          onPointerUp={() => setDragging(false)}
          onPointerCancel={() => setDragging(false)}
          style={{
            aspectRatio: `${paperDim.widthPt} / ${paperDim.heightPt}`,
            maxHeight: "260px",
          }}
          className={clsx(
            "relative w-full max-w-[240px] rounded-lg border border-white/20 bg-zinc-100 shadow-lg overflow-hidden select-none touch-none",
            normalized.mode === "COORDINATE" && !disabled && "cursor-crosshair"
          )}
        >
          {/* Decorative mock document lines */}
          <div className="pointer-events-none absolute inset-4 space-y-2 opacity-20">
            <div className="h-2 w-2/3 rounded bg-zinc-500" />
            <div className="h-1.5 w-full rounded bg-zinc-400" />
            <div className="h-1.5 w-11/12 rounded bg-zinc-400" />
            <div className="h-1.5 w-4/5 rounded bg-zinc-400" />
            <div className="h-1.5 w-full rounded bg-zinc-400 mt-4" />
            <div className="h-1.5 w-5/6 rounded bg-zinc-400" />
          </div>

          {normalized.mode === "COORDINATE" ? (
            <div
              style={{
                left: `${previewBox.leftPercent}%`,
                top: `${previewBox.topPercent}%`,
                width: `${previewBox.widthPercent}%`,
                height: `${previewBox.heightPercent}%`,
              }}
              className="absolute flex items-center gap-1 rounded border border-emerald-600 bg-emerald-500/20 px-1 text-[8px] font-semibold text-emerald-950 shadow-sm"
            >
              <QrCode size={14} weight="bold" className="shrink-0 text-emerald-800" />
              <span className="truncate leading-tight">{ed.previewBadge}</span>
            </div>
          ) : (
            <>
              {margin.edge === "BOTTOM" && (
                <div
                  style={{ bottom: `${clamp(marginOffsetPercentY, 1, 30)}%` }}
                  className="pointer-events-none absolute inset-x-2 flex items-center justify-center rounded bg-emerald-600/85 px-1.5 py-0.5 text-[7px] font-medium text-white"
                >
                  <span className="truncate">
                    Digitally signed · QuickSign Verify
                  </span>
                </div>
              )}
              {margin.edge === "TOP" && (
                <div
                  style={{ top: `${clamp(marginOffsetPercentY, 1, 30)}%` }}
                  className="pointer-events-none absolute inset-x-2 flex items-center justify-center rounded bg-emerald-600/85 px-1.5 py-0.5 text-[7px] font-medium text-white"
                >
                  <span className="truncate">
                    Digitally signed · QuickSign Verify
                  </span>
                </div>
              )}
              {margin.edge === "LEFT" && (
                <div
                  style={{ left: `${clamp(marginOffsetPercentX, 1, 30)}%` }}
                  className="pointer-events-none absolute inset-y-2 flex items-center justify-center rounded bg-emerald-600/85 px-0.5 text-[7px] font-medium text-white [writing-mode:vertical-rl] rotate-180"
                >
                  <span className="truncate">
                    Digitally signed · QuickSign Verify
                  </span>
                </div>
              )}
              {margin.edge === "RIGHT" && (
                <div
                  style={{ right: `${clamp(marginOffsetPercentX, 1, 30)}%` }}
                  className="pointer-events-none absolute inset-y-2 flex items-center justify-center rounded bg-emerald-600/85 px-0.5 text-[7px] font-medium text-white [writing-mode:vertical-rl]"
                >
                  <span className="truncate">
                    Digitally signed · QuickSign Verify
                  </span>
                </div>
              )}
              {margin.showQr && (
                <div className="pointer-events-none absolute bottom-2 right-2 rounded bg-white p-0.5 shadow">
                  <QrCode size={14} weight="bold" className="text-zinc-900" />
                </div>
              )}
            </>
          )}
        </div>
        <span className="text-[11px] text-zinc-500">
          {ed.previewPageLabel} · {Math.round(paperDim.widthPt)} ×{" "}
          {Math.round(paperDim.heightPt)} pt
        </span>
      </div>

      {/* Verify Link Toggle */}
      <label className="flex items-center gap-2.5 text-xs text-zinc-200 cursor-pointer select-none pt-1 border-t border-white/[0.06]">
        <input
          type="checkbox"
          checked={normalized.includeVerifyLink}
          disabled={disabled}
          onChange={(e) =>
            onChange({
              ...normalized,
              includeVerifyLink: e.target.checked,
            })
          }
          className="h-4 w-4 rounded border-white/20 bg-white/5 accent-emerald-400"
        />
        <span>{ed.includeVerifyLinkLabel}</span>
      </label>
    </div>
  );
}
