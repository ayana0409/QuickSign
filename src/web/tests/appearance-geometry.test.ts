import { describe, expect, it } from "vitest";
import {
  clampCoordinateBox,
  getPaperDimensionsPt,
  getPresetCoordinateRatios,
  normalizeSigningAppearance,
  pointerToPdfRatios,
} from "@/features/certificates/utils/appearance-geometry";

describe("appearance-geometry", () => {
  it("resolves standard and custom paper dimensions accurately", () => {
    expect(getPaperDimensionsPt("A4_PORTRAIT")).toEqual({ widthPt: 595, heightPt: 842 });
    expect(getPaperDimensionsPt("A4_LANDSCAPE")).toEqual({ widthPt: 842, heightPt: 595 });
    expect(getPaperDimensionsPt("LETTER")).toEqual({ widthPt: 612, heightPt: 792 });
    expect(getPaperDimensionsPt("CUSTOM", { widthPt: 700, heightPt: 1000 })).toEqual({
      widthPt: 700,
      heightPt: 1000,
    });
  });

  it("clamps coordinates near page boundaries to stay within safe 8pt margins", () => {
    const clamped = clampCoordinateBox(595, 842, {
      pageTarget: "LAST",
      xRatio: 0.99,
      yRatio: 0.99,
      widthPt: 200,
      heightPt: 60,
    });

    expect(clamped.xPt).toBe(595 - 200 - 8);
    expect(clamped.yPt).toBe(842 - 60 - 8);
    expect(clamped.leftPercent + clamped.widthPercent).toBeLessThan(100);
    expect(clamped.topPercent).toBeGreaterThan(0);
  });

  it("converts top-left HTML pointer events to bottom-left PDF ratios with clamping", () => {
    // Clicking near bottom-right of a 200x283 preview container
    const result = pointerToPdfRatios(195, 278, 200, 283, 595, 842, 200, 60);
    expect(result.xRatio).toBeGreaterThan(0.5);
    expect(result.xRatio).toBeLessThan(0.7);
    expect(result.yRatio).toBeGreaterThan(0);
    expect(result.yRatio).toBeLessThan(0.05);
  });

  it("computes preset coordinates safely inside page bounds", () => {
    const center = getPresetCoordinateRatios("bottomCenter", 595, 842, 200, 60);
    expect(center.xRatio).toBeCloseTo((595 - 200) / (2 * 595), 2);
    expect(center.yRatio).toBeGreaterThan(0);
  });

  it("normalizes null or partial appearance objects to full defaults", () => {
    const normalized = normalizeSigningAppearance(null);
    expect(normalized.paperSize).toBe("A4_PORTRAIT");
    expect(normalized.mode).toBe("COORDINATE");
    expect(normalized.coordinate?.pageTarget).toBe("LAST");
    expect(normalized.margin?.edge).toBe("BOTTOM");
    expect(normalized.includeVerifyLink).toBe(true);
  });
});
