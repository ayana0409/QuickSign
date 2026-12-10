import Image from "next/image";
import { clsx } from "clsx";

type BrandLogoSize = "sm" | "md" | "lg";

interface BrandLogoProps {
  /** Visual size preset for header, sidebar, or hero placements. */
  size?: BrandLogoSize;
  /** Optional additional classes merged onto the outer logo container. */
  className?: string;
}

const SIZE_CONFIG: Record<
  BrandLogoSize,
  { container: string; imagePx: number }
> = {
  sm: { container: "h-8 w-8 rounded-lg", imagePx: 26 },
  md: { container: "h-9 w-9 rounded-xl", imagePx: 30 },
  lg: { container: "h-10 w-10 rounded-2xl", imagePx: 34 },
};

/**
 * Renders the QuickSign brand mark inside a light surface container
 * so both the blue monogram and dark fountain pen remain crisp on dark backgrounds.
 */
export function BrandLogo({ size = "md", className }: BrandLogoProps) {
  const { container, imagePx } = SIZE_CONFIG[size];

  return (
    <div
      className={clsx(
        "flex shrink-0 items-center justify-center overflow-hidden bg-white/95 p-1 ring-1 ring-white/20 shadow-[0_2px_10px_-2px_rgba(0,0,0,0.45)]",
        container,
        className
      )}
    >
      <Image
        src="/quicksign-logo.png"
        alt="QuickSign logo"
        width={imagePx}
        height={imagePx}
        className="h-full w-full object-contain"
        priority
      />
    </div>
  );
}
