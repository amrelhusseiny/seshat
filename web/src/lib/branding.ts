/** The product's own name; custom instance titles replace it, the engine keeps the protocol's names. */
export const PRODUCT_NAME = "Seshat";

// The mark is transparent artwork: a dark rendition for dark themes and an inverted
// light one for light themes. The adaptive SVG favicon carries both inside it.
export const MARK_LIGHT = "/seshat-mark-light.png?v=seshat";
export const MARK_DARK = "/seshat-mark-dark.png?v=seshat";

export const DEFAULT_FAVICON = "/favicon.svg?v=seshat";

// Earlier versions persisted /logo.webp when restoring the default profile.
// Treat built-in URLs as defaults so those instances also get the themeable SVG.
export const getCustomLogoUrl = (logoUrl?: string): string | undefined =>
  !logoUrl || logoUrl === "/logo.webp" || logoUrl === "/logo.svg" ? undefined : logoUrl;
