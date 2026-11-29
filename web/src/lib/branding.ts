/** The product's own name; custom instance titles replace it, the engine keeps the protocol's names. */
export const PRODUCT_NAME = "Seshat";

// The mark reads on light and dark browser chrome, so it needs no colour-scheme variant.
export const DEFAULT_FAVICON = "/favicon.svg?v=seshat";

// Earlier versions persisted /logo.webp when restoring the default profile.
// Treat built-in URLs as defaults so those instances also get the themeable SVG.
export const getCustomLogoUrl = (logoUrl?: string): string | undefined =>
  !logoUrl || logoUrl === "/logo.webp" || logoUrl === "/logo.svg" ? undefined : logoUrl;
