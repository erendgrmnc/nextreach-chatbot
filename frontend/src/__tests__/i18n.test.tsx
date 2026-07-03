import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nProvider, LanguageToggle, useI18n } from "../i18n";

const LANGUAGE_STORAGE_KEY = "nextreach.language";

function LanguageProbe() {
  const { language } = useI18n();
  return <span data-testid="language">{language}</span>;
}

function stubNavigatorLanguage(browserLanguage: string) {
  Object.defineProperty(window.navigator, "language", {
    value: browserLanguage,
    configurable: true,
  });
}

function renderWithProvider() {
  return render(
    <I18nProvider>
      <LanguageProbe />
      <LanguageToggle />
    </I18nProvider>,
  );
}

describe("I18nProvider language detection", () => {
  it("defaults to English when the browser language is not Turkish", () => {
    stubNavigatorLanguage("en-US");
    renderWithProvider();
    expect(screen.getByTestId("language")).toHaveTextContent("en");
  });

  it("defaults to Turkish when the browser language is Turkish", () => {
    stubNavigatorLanguage("tr-TR");
    renderWithProvider();
    expect(screen.getByTestId("language")).toHaveTextContent("tr");
  });

  it("prefers a stored language choice over browser detection", () => {
    stubNavigatorLanguage("en-US");
    localStorage.setItem(LANGUAGE_STORAGE_KEY, "tr");
    renderWithProvider();
    expect(screen.getByTestId("language")).toHaveTextContent("tr");
  });
});

describe("LanguageToggle", () => {
  it("switches the active language and persists the choice to localStorage", async () => {
    stubNavigatorLanguage("en-US");
    const user = userEvent.setup();
    renderWithProvider();

    await user.click(screen.getByRole("button", { name: "TR" }));

    expect(screen.getByTestId("language")).toHaveTextContent("tr");
    expect(localStorage.getItem(LANGUAGE_STORAGE_KEY)).toBe("tr");

    await user.click(screen.getByRole("button", { name: "EN" }));

    expect(screen.getByTestId("language")).toHaveTextContent("en");
    expect(localStorage.getItem(LANGUAGE_STORAGE_KEY)).toBe("en");
  });
});
