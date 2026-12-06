import type { SVGProps } from "react";
import { MARK_DARK, MARK_LIGHT } from "@/lib/branding";
import { cn } from "@/lib/utils";

// Seshat is the scribe of the gods: writing, measurement and accounting. The mark is
// the goddess in profile with her seven-pointed star crown, drawn as a two-tone
// transparent engraving. It is raster art, so the light and dark renditions are separate
// files; index.css picks one from the active `data-theme`. The favicon under `public/`
// embeds the same two renditions and follows the browser's colour scheme.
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
      <image href={MARK_LIGHT} width="32" height="32" preserveAspectRatio="xMidYMid meet" className="seshat-mark-on-light" />
      <image href={MARK_DARK} width="32" height="32" preserveAspectRatio="xMidYMid meet" className="seshat-mark-on-dark" />
    </svg>
  );
}
