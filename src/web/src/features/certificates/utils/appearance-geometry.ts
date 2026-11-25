import type {
  CoordinatePlacementDto,
  MarginPlacementDto,
  PaperSizeType,
  SigningAppearanceDto,
} from "@/features/certificates/types/certificate.types";

export const DEFAULT_COORDINATE_PLACEMENT: CoordinatePlacementDto = {
  pageTarget: "LAST",
  xRatio: 0.6,
  yRatio: 0.05,
  widthPt: 200,
  heightPt: 60,
};

export const DEFAULT_MARGIN_PLACEMENT: MarginPlacementDto = {
  edge: "BOTTOM",
  offsetPt: 14,
  pageScope: "ALL_PAGES",
  showQr: false,
};

export const DEFAULT_SIGNING_APPEARANCE: SigningAppearanceDto = {
  paperSize: "A4_PORTRAIT",
  customPaper: null,
  mode: "COORDINATE",
  coordinate: { ...DEFAULT_COORDINATE_PLACEMENT },
  margin: { ...DEFAULT_MARGIN_PLACEMENT },
  includeVerifyLink: true,
};

export interface PaperDimensionsPt {
  widthPt: number;
  heightPt: number;
}

export interface ClampedCoordinatePreview {
  xPt: number;
  yPt: number;
  widthPt: number;
  heightPt: number;
  xRatio: number;
  yRatio: number;
  leftPercent: number;
  topPercent: number;
  widthPercent: number;
  heightPercent: number;
}

export const SAFE_PAGE_MARGIN_PT = 8;

export function clamp(value: number, min: number, max: number): number {
  if (!Number.isFinite(value)) return min;
  if (max < min) return min;
  return Math.min(max, Math.max(min, value));
}

export function normalizeSigningAppearance(
  raw?: SigningAppearanceDto | null
): SigningAppearanceDto {
  if (!raw) {
    return {
      ...DEFAULT_SIGNING_APPEARANCE,
      coordinate: { ...DEFAULT_COORDINATE_PLACEMENT },
      margin: { ...DEFAULT_MARGIN_PLACEMENT },
    };
  }

  return {
    paperSize: raw.paperSize ?? "A4_PORTRAIT",
    customPaper:
      raw.paperSize === "CUSTOM"
        ? {
            widthPt: clamp(raw.customPaper?.widthPt ?? 595, 100, 3000),
            heightPt: clamp(raw.customPaper?.heightPt ?? 842, 100, 3000),
          }
        : null,
    mode: raw.mode ?? "COORDINATE",
    coordinate: {
      pageTarget: "LAST",
      xRatio: clamp(raw.coordinate?.xRatio ?? 0.6, 0, 1),
      yRatio: clamp(raw.coordinate?.yRatio ?? 0.05, 0, 1),
      widthPt: clamp(raw.coordinate?.widthPt ?? 200, 80, 500),
      heightPt: clamp(raw.coordinate?.heightPt ?? 60, 24, 300),
    },
    margin: {
      edge: raw.margin?.edge ?? "BOTTOM",
      offsetPt: clamp(raw.margin?.offsetPt ?? 14, 8, 120),
      pageScope: raw.margin?.pageScope ?? "ALL_PAGES",
      showQr: Boolean(raw.margin?.showQr),
    },
    includeVerifyLink: raw.includeVerifyLink ?? true,
  };
}

export function getPaperDimensionsPt(
  paperSize: PaperSizeType,
  customPaper?: { widthPt: number; heightPt: number } | null
): PaperDimensionsPt {
  switch (paperSize) {
    case "A4_LANDSCAPE":
      return { widthPt: 842, heightPt: 595 };
    case "LETTER":
      return { widthPt: 612, heightPt: 792 };
    case "CUSTOM":
      return {
        widthPt: clamp(customPaper?.widthPt ?? 595, 100, 3000),
        heightPt: clamp(customPaper?.heightPt ?? 842, 100, 3000),
      };
    case "AUTO":
    case "A4_PORTRAIT":
    default:
      return { widthPt: 595, heightPt: 842 };
  }
}

/**
 * Mirrors backend PDF clamping so the interactive preview box always matches the signed PDF output.
 */
export function clampCoordinateBox(
  pageW: number,
  pageH: number,
  coord: CoordinatePlacementDto
): ClampedCoordinatePreview {
  const safeW = Math.max(100, pageW);
  const safeH = Math.max(100, pageH);

  const maxW = Math.min(500, Math.max(40, safeW - 2 * SAFE_PAGE_MARGIN_PT));
  const maxH = Math.min(300, Math.max(24, safeH - 2 * SAFE_PAGE_MARGIN_PT));

  const widthPt = clamp(coord.widthPt, Math.min(80, maxW), maxW);
  const heightPt = clamp(coord.heightPt, Math.min(24, maxH), maxH);

  const maxX = Math.max(SAFE_PAGE_MARGIN_PT, safeW - widthPt - SAFE_PAGE_MARGIN_PT);
  const maxY = Math.max(SAFE_PAGE_MARGIN_PT, safeH - heightPt - SAFE_PAGE_MARGIN_PT);

  const xPt = clamp(coord.xRatio * safeW, SAFE_PAGE_MARGIN_PT, maxX);
  const yPt = clamp(coord.yRatio * safeH, SAFE_PAGE_MARGIN_PT, maxY);

  // Convert PDF bottom-left origin (xPt, yPt) into HTML top-left percentage coordinates
  const topPt = Math.max(0, safeH - yPt - heightPt);

  return {
    xPt,
    yPt,
    widthPt,
    heightPt,
    xRatio: Number((xPt / safeW).toFixed(4)),
    yRatio: Number((yPt / safeH).toFixed(4)),
    leftPercent: (xPt / safeW) * 100,
    topPercent: (topPt / safeH) * 100,
    widthPercent: (widthPt / safeW) * 100,
    heightPercent: (heightPt / safeH) * 100,
  };
}

/**
 * Maps a pointer position inside the preview container (top-left HTML coordinates)
 * into clamped PDF bottom-left ratios centered on the signature box.
 */
export function pointerToPdfRatios(
  pointerX: number,
  pointerY: number,
  containerWidth: number,
  containerHeight: number,
  pageW: number,
  pageH: number,
  boxWidthPt: number,
  boxHeightPt: number
): { xRatio: number; yRatio: number } {
  if (containerWidth <= 0 || containerHeight <= 0) {
    return { xRatio: 0.6, yRatio: 0.05 };
  }

  const clickXPt = (pointerX / containerWidth) * pageW;
  // Invert Y axis: HTML top is 0, PDF bottom is 0
  const clickYPt = (1 - pointerY / containerHeight) * pageH;

  const targetXPt = clickXPt - boxWidthPt / 2;
  const targetYPt = clickYPt - boxHeightPt / 2;

  const clamped = clampCoordinateBox(pageW, pageH, {
    pageTarget: "LAST",
    xRatio: targetXPt / pageW,
    yRatio: targetYPt / pageH,
    widthPt: boxWidthPt,
    heightPt: boxHeightPt,
  });

  return {
    xRatio: clamped.xRatio,
    yRatio: clamped.yRatio,
  };
}

export function getPresetCoordinateRatios(
  preset: "bottomRight" | "bottomLeft" | "bottomCenter",
  pageW: number,
  pageH: number,
  boxWidthPt: number,
  boxHeightPt: number
): { xRatio: number; yRatio: number } {
  const bottomYRatio = 24 / Math.max(100, pageH);
  let targetXRatio = 0.6;
  if (preset === "bottomLeft") {
    targetXRatio = 24 / Math.max(100, pageW);
  } else if (preset === "bottomCenter") {
    targetXRatio = (pageW - boxWidthPt) / (2 * Math.max(100, pageW));
  } else {
    targetXRatio = (pageW - boxWidthPt - 24) / Math.max(100, pageW);
  }

  const clamped = clampCoordinateBox(pageW, pageH, {
    pageTarget: "LAST",
    xRatio: targetXRatio,
    yRatio: bottomYRatio,
    widthPt: boxWidthPt,
    heightPt: boxHeightPt,
  });

  return { xRatio: clamped.xRatio, yRatio: clamped.yRatio };
}
