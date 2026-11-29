import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import SeshatLogo from "@/components/SeshatLogo";
import { SeshatMark } from "@/components/SeshatMark";
import standardSource from "../public/logo.svg?raw";

const mockInstance = {
  generalSetting: {} as { customProfile?: { title?: string; logoUrl?: string } },
};

vi.mock("@/contexts/InstanceContext", () => ({
  useInstance: () => mockInstance,
}));

describe("<SeshatLogo>", () => {
  beforeEach(() => {
    mockInstance.generalSetting = {};
  });

  it.each([undefined, "", "/logo.webp", "/logo.svg"])("uses the inline logo for the built-in URL %s", (logoUrl) => {
    mockInstance.generalSetting = { customProfile: { logoUrl } };
    const { container } = render(<SeshatLogo />);

    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("svg.seshat-mark")).not.toBeNull();
    expect(screen.getByText("Seshat")).toBeInTheDocument();
  });

  it.each(["/custom-logo.png", "/custom-logo.svg", "https://example.com/logo.webp"])("preserves custom branding at %s", (logoUrl) => {
    mockInstance.generalSetting = { customProfile: { title: "Team Notes", logoUrl } };
    const { container } = render(<SeshatLogo />);

    expect(container.querySelector("img")).toHaveAttribute("src", logoUrl);
    expect(container.querySelector(".seshat-mark")).toBeNull();
    expect(screen.getByText("Team Notes")).toBeInTheDocument();
  });

  it("names the standalone mark when the title is collapsed", () => {
    render(<SeshatLogo collapsed />);

    expect(screen.getByRole("img", { name: "Seshat" })).toBeInTheDocument();
  });

  it("names a custom standalone logo when the title is collapsed", () => {
    mockInstance.generalSetting = { customProfile: { title: "Team Notes", logoUrl: "/custom-logo.svg" } };
    render(<SeshatLogo collapsed />);

    expect(screen.getByRole("img", { name: "Team Notes" })).toHaveAttribute("src", "/custom-logo.svg");
  });
});

describe("<SeshatMark>", () => {
  // The public SVGs are what the favicon and the install prompt show; keep the inline mark
  // (star and scribe's baseline) on the same geometry so the two never drift.
  it.each([16, 20, 24, 32, 48, 64])("matches the public mark at %ipx", (size) => {
    const source = new DOMParser().parseFromString(standardSource, "image/svg+xml");
    const { container } = render(<SeshatMark size={size} />);
    const svg = container.querySelector("svg");

    expect(svg).toHaveAttribute("viewBox", "0 0 32 32");
    expect(svg).toHaveAttribute("width", String(size));
    expect(svg).toHaveAttribute("height", String(size));
    // Compare geometry, not the string formatting of the two sources.
    const coordinates = (value?: string | null) =>
      (value ?? "")
        .split(/[\s,]+/)
        .filter(Boolean)
        .map(Number);
    expect(coordinates(container.querySelector("polygon")?.getAttribute("points"))).toEqual(
      coordinates(source.querySelector("polygon")?.getAttribute("points")),
    );

    const baseline = [...container.querySelectorAll("rect")].at(-1);
    expect(baseline).toHaveAttribute("x", source.querySelectorAll("rect")[1]?.getAttribute("x"));
    expect(baseline).toHaveAttribute("fill", "var(--seshat-mark-baseline, #3DDC97)");
  });

  it("stays out of the accessibility tree when the wordmark is visible", () => {
    const { container } = render(<SeshatMark />);
    expect(container.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
  });
});
