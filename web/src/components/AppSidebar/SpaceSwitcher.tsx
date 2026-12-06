import { Link } from "react-router-dom";
import SeshatLogo from "@/components/SeshatLogo";
import { cn } from "@/lib/utils";
import { ROUTES } from "@/router/routes";
import { sidebarSurfaceVariants } from "./sidebar-layout";

/**
 * The sidebar title is the notebook's brand. Home is the only place, so the
 * title is a plain link back to it rather than the old place switcher.
 */
function SpaceSwitcher({
  className,
  size = "md",
  compact = false,
}: {
  className?: string;
  size?: "md" | "header";
  /** The minimized rail shows the square mark alone. */
  compact?: boolean;
}) {
  return (
    <Link
      to={ROUTES.HOME}
      title="Seshat"
      aria-label="Seshat"
      className={cn(
        "seshat-brand-trigger text-start transition-colors hover:bg-mu-hover/65 border border-transparent mu-focus focus-visible:border-mu-focus",
        sidebarSurfaceVariants({
          role: compact ? "minimizedBrand" : size === "header" ? "headerBrand" : "mobileBrand",
        }),
        className,
      )}
    >
      <SeshatLogo size={size} collapsed={compact} />
    </Link>
  );
}

export default SpaceSwitcher;
