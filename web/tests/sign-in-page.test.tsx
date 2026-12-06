import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import SignIn from "@/pages/SignIn";

const state = vi.hoisted(() => ({
  generalSetting: {
    disallowPasswordAuth: false,
  },
}));

vi.mock("@/contexts/InstanceContext", () => ({
  useInstance: () => ({
    generalSetting: state.generalSetting,
    profile: { accessMode: 1 },
  }),
}));

vi.mock("@/components/PasswordSignInForm", () => ({
  default: () => <div data-testid="password-sign-in" />,
}));

vi.mock("@/utils/i18n", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/i18n")>()),
  useTranslate: () => (key: string) => key,
}));

const renderPage = () =>
  render(
    <MemoryRouter>
      <SignIn />
    </MemoryRouter>,
  );

describe("<SignIn>", () => {
  beforeEach(() => {
    state.generalSetting.disallowPasswordAuth = false;
  });

  it("offers the password form for the one account", () => {
    renderPage();

    expect(screen.getByTestId("password-sign-in")).toBeInTheDocument();
    expect(screen.queryByText("auth.signin-unavailable-title")).not.toBeInTheDocument();
  });

  it("points at admin recovery when password sign-in is disabled", () => {
    state.generalSetting.disallowPasswordAuth = true;
    renderPage();

    expect(screen.getByText("auth.signin-unavailable-title")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "auth.admin-sign-in" })).toHaveAttribute("href", "/auth/admin");
    expect(screen.queryByTestId("password-sign-in")).not.toBeInTheDocument();
  });
});
