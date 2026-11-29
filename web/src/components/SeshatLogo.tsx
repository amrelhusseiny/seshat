import { useInstance } from "@/contexts/InstanceContext";
import { getCustomLogoUrl, PRODUCT_NAME } from "@/lib/branding";
import { cn } from "@/lib/utils";
import IdentityLabel from "./IdentityLabel";
import { SeshatMark } from "./SeshatMark";

interface Props {
  className?: string;
  collapsed?: boolean;
  as?: "div" | "h1";
  /** Navigation uses header/md; auth pages use lg and About uses hero. */
  size?: keyof typeof LOGO_SCALE;
}

/** `text` sizes the wordmark; `title` sizes a custom instance title, which is a sans title. */
const LOGO_SCALE = {
  sm: { mark: 20, text: "sm", title: "sm" },
  header: { mark: 24, text: "md", title: "sm" },
  md: { mark: 28, text: "md", title: "md" },
  lg: { mark: 32, text: "lg", title: "lg" },
  hero: { mark: 48, text: "hero", title: "hero" },
} as const;

function SeshatLogo({ collapsed, size = "md", as: Component = "div", className }: Props) {
  const scale = LOGO_SCALE[size];
  const { generalSetting: instanceGeneralSetting } = useInstance();
  const title = instanceGeneralSetting.customProfile?.title || PRODUCT_NAME;
  // A custom instance title is the operator's own name, not the brand's lettering.
  const wordmark = title === PRODUCT_NAME;
  const logoUrl = getCustomLogoUrl(instanceGeneralSetting.customProfile?.logoUrl);
  // A custom logo is square: in the header it takes a row's 20px slot.
  const railLogo = Boolean(logoUrl) && size === "header";
  const logoSize = railLogo ? 20 : scale.mark;

  return (
    <Component className={cn("seshat-logo w-fit min-w-0 max-w-full", className)}>
      <IdentityLabel
        label={title}
        size={wordmark ? scale.text : scale.title}
        wordmark={wordmark}
        collapsed={collapsed}
        className={railLogo ? "gap-1" : undefined}
        wrap={size === "lg" || size === "hero"}
        mark={
          logoUrl ? (
            <img
              src={logoUrl}
              width={logoSize}
              height={logoSize}
              style={{ width: logoSize, height: logoSize }}
              className="shrink-0 select-none object-contain"
              alt={collapsed ? title : ""}
              draggable={false}
              decoding="async"
            />
          ) : (
            <SeshatMark size={scale.mark} label={collapsed ? title : undefined} />
          )
        }
      />
    </Component>
  );
}

export default SeshatLogo;
