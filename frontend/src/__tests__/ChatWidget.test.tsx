import { beforeEach, describe, expect, it, vi, Mock } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ChatWidget } from "../components/ChatWidget";
import { I18nProvider } from "../i18n";
import { MAX_MESSAGE_CHARS } from "../api";

const SESSION_STORAGE_KEY = "nextreach.session_id";

function jsonResponse(payload: unknown): Response {
  return {
    ok: true,
    json: () => Promise.resolve(payload),
  } as Response;
}

let fetchMock: Mock;

async function renderOpenWidget() {
  render(
    <I18nProvider>
      <ChatWidget open onClose={() => {}} />
    </I18nProvider>,
  );
  // ensureSession runs on open; wait for it so no state update lands mid-assert.
  await waitFor(() =>
    expect(fetchMock).toHaveBeenCalledWith("/api/chat/sessions", { method: "POST" }),
  );
}

beforeEach(() => {
  localStorage.removeItem(SESSION_STORAGE_KEY);
  fetchMock = vi
    .fn()
    .mockResolvedValue(jsonResponse({ session_id: "s1", conversation_id: "c1" }));
  vi.stubGlobal("fetch", fetchMock);
});

describe("ChatWidget composer", () => {
  it("creates a session on open and stores its id", async () => {
    await renderOpenWidget();
    await waitFor(() => expect(localStorage.getItem(SESSION_STORAGE_KEY)).toBe("s1"));
  });

  it("caps the textarea at the shared message limit of 900 characters", async () => {
    await renderOpenWidget();
    const composer = screen.getByRole("textbox", { name: "Your message" });
    expect(composer).toHaveAttribute("maxlength", String(MAX_MESSAGE_CHARS));
  });

  it("shows the N/900 character counter once the draft has content", async () => {
    const user = userEvent.setup();
    await renderOpenWidget();

    const composer = screen.getByRole("textbox", { name: "Your message" });
    expect(screen.queryByText(`/${MAX_MESSAGE_CHARS}`, { exact: false })).not.toBeInTheDocument();

    await user.type(composer, "hello");
    expect(screen.getByText(`5/${MAX_MESSAGE_CHARS}`)).toBeInTheDocument();
  });

  it("disables the send button while the draft is empty or whitespace-only", async () => {
    const user = userEvent.setup();
    await renderOpenWidget();

    const sendButton = screen.getByRole("button", { name: "Send" });
    const composer = screen.getByRole("textbox", { name: "Your message" });

    expect(sendButton).toBeDisabled();

    await user.type(composer, "   ");
    expect(sendButton).toBeDisabled();

    await user.type(composer, "we need pricing for 3 stores");
    expect(sendButton).toBeEnabled();
  });
});
