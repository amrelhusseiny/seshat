import type { SVGProps } from "react";
import { cn } from "@/lib/utils";

// Seshat is the scribe of the gods: writing, measurement and accounting. Her mark is a
// seven-pointed star; the green baseline is the scribe's ground line and the brand's accent.
// Drawn as one solid star so it still reads at favicon size. The public SVGs under `public/`
// carry the same geometry; tests/seshat-logo.test.tsx keeps the two in step.
const STAR_POINTS =
  "16,4.7 17.56,10.36 22.96,8.05 19.51,12.8 24.68,15.58 18.81,15.84 19.86,21.62 16,17.2 12.14,21.62 13.19,15.84 7.32,15.58 12.49,12.8 9.04,8.05 14.44,10.36";

// The tile stays dark in both themes, the way a printed colophon does; the star and the
// baseline carry the colour. Set the CSS variables to recolour the mark for a custom surface.
const GROUND = "var(--seshat-mark-ground, #0A0C11)";
const STAR = "var(--seshat-mark-star, #FFFFFF)";
const BASELINE = "var(--seshat-mark-baseline, #3DDC97)";

type SeshatMarkProps = SVGProps<SVGSVGElement> & {
  size?: number;
  label?: string;
};

export function SeshatMark({ size = 32, label, className, ...props }: SeshatMarkProps) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 32 32"
      width={size}
      height={size}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      focusable="false"
      className={cn("seshat-mark shrink-0", className)}
      {...props}
    >
      {label ? <title>{label}</title> : null}
      <rect width="32" height="32" fill={GROUND} />
      <polygon points={STAR_POINTS} fill={STAR} />
      <rect x="8" y="25.2" width="16" height="3" fill={BASELINE} />
    </svg>
  );
}
