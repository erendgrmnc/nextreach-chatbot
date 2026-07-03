import { FormEvent, KeyboardEvent, useEffect, useRef, useState } from "react";
import {
  ChatMessage,
  MAX_EMAIL_CHARS,
  MAX_MESSAGE_CHARS,
  ensureSession,
  streamMessage,
  submitFallbackForm,
} from "../api";
import { useI18n } from "../i18n";

// The counter turns to the warning style once this few characters are left.
const CHAR_WARN_THRESHOLD = 120;
// The composer grows with the draft up to this height, then scrolls.
const COMPOSER_MAX_HEIGHT_PX = 132;

type WidgetPhase = "chat" | "fallback" | "submitted";

interface ChatWidgetProps {
  open: boolean;
  onClose: () => void;
}

export function ChatWidget({ open, onClose }: ChatWidgetProps) {
  const { t, language } = useI18n();
  const [sessionId, setSessionId] = useState<string>("");
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [draft, setDraft] = useState("");
  const [streamingReply, setStreamingReply] = useState("");
  const [toolStatus, setToolStatus] = useState("");
  const [busy, setBusy] = useState(false);
  const [phase, setPhase] = useState<WidgetPhase>("chat");
  const [finalizedTicket, setFinalizedTicket] = useState("");
  const [fallbackError, setFallbackError] = useState("");
  const scrollAnchor = useRef<HTMLDivElement>(null);
  const composerRef = useRef<HTMLTextAreaElement>(null);

  const [returningVisitor, setReturningVisitor] = useState(false);
  const greeting: ChatMessage = {
    role: "assistant",
    content: t(returningVisitor ? "greetingReturning" : "greeting"),
  };

  useEffect(() => {
    if (!open || sessionId) return;
    ensureSession()
      .then((session) => {
        setSessionId(session.session_id);
        if (session.messages && session.messages.length > 0) {
          setMessages(session.messages);
        }
        // The returning greeting only makes sense on a fresh thread; a
        // resumed transcript speaks for itself.
        setReturningVisitor(
          Boolean(session.has_open_request) && (session.messages ?? []).length === 0,
        );
        if (session.status === "finalized") {
          setPhase("submitted");
        }
      })
      .catch(() => setPhase("fallback"));
  }, [open, sessionId]);

  useEffect(() => {
    scrollAnchor.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages, streamingReply, toolStatus]);

  useEffect(() => {
    resizeComposer();
  }, [draft]);

  const remainingChars = MAX_MESSAGE_CHARS - draft.length;

  // The composer grows with its content up to a cap, then scrolls inside.
  // Overflow stays hidden below the cap - otherwise browsers render a
  // permanent scrollbar track over the rounded corner.
  function resizeComposer() {
    const composer = composerRef.current;
    if (!composer) return;
    composer.style.height = "auto";
    composer.style.height = `${Math.min(composer.scrollHeight, COMPOSER_MAX_HEIGHT_PX)}px`;
    composer.style.overflowY = composer.scrollHeight > COMPOSER_MAX_HEIGHT_PX ? "auto" : "hidden";
  }

  function handleComposerKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      void handleSend(event);
    }
  }

  async function handleSend(event: FormEvent) {
    event.preventDefault();
    const content = draft.trim();
    if (!content || content.length > MAX_MESSAGE_CHARS || busy || !sessionId) return;

    setDraft("");
    setBusy(true);
    setMessages((existing) => [...existing, { role: "user", content }]);

    let reply = "";
    await streamMessage(sessionId, content, language, {
      onText: (delta) => {
        reply += delta;
        setStreamingReply(reply);
        setToolStatus("");
      },
      onTool: (name, status) => {
        if (status === "start") {
          setToolStatus(toolLabel(name));
        } else if (name === "finalize_lead") {
          // The ticket is already filed; the model is still writing its
          // closing line. Say so instead of dropping back to bare dots.
          setToolStatus(t("toolFinalized"));
        }
        // Other tools keep their label until text streams in - the gaps
        // between tool rounds are LLM latency, not idle time.
      },
      onDone: (conversationStatus, ticketId) => {
        if (conversationStatus === "finalized" && ticketId) {
          setFinalizedTicket(ticketId);
          setPhase("submitted");
        }
      },
      onError: () => setPhase("fallback"),
    });

    if (reply) {
      setMessages((existing) => [...existing, { role: "assistant", content: reply }]);
    }
    setStreamingReply("");
    setToolStatus("");
    setBusy(false);
  }

  function toolLabel(name: string): string {
    switch (name) {
      case "search_kb":
        return t("toolSearching");
      case "finalize_lead":
        return t("toolFinalizing");
      default:
        return t("toolWorking");
    }
  }

  // The server starts a fresh conversation on the next message once the
  // previous one finalized, so a restart only clears widget-local state.
  function handleRestart() {
    setMessages([]);
    setStreamingReply("");
    setToolStatus("");
    setFinalizedTicket("");
    setPhase("chat");
  }

  async function handleFallbackSubmit(event: FormEvent) {
    event.preventDefault();
    const form = event.currentTarget as HTMLFormElement;
    const email = (form.elements.namedItem("email") as HTMLInputElement).value.trim();
    const message = (form.elements.namedItem("message") as HTMLTextAreaElement).value.trim();
    if (!email || !message) return;
    try {
      const ticketId = await submitFallbackForm(sessionId, email, message);
      setFinalizedTicket(ticketId);
      setPhase("submitted");
    } catch (error) {
      setFallbackError(error instanceof Error ? error.message : "error");
    }
  }

  if (!open) return null;

  return (
    <div className="widget-panel" role="dialog" aria-label="Chat with NextReach">
      <header className="widget-header">
        <div>
          <span className="widget-title">Nex</span>
          <span className="widget-subtitle">{t("widgetSubtitle")}</span>
        </div>
        <button className="widget-close" onClick={onClose} aria-label={t("closeChat")}>
          ×
        </button>
      </header>

      {phase === "chat" && (
        <>
          <div className="widget-messages">
            {[greeting, ...messages].map((message, index) => (
              <div key={index} className={`bubble bubble-${message.role}`}>
                {message.content}
              </div>
            ))}
            {streamingReply && <div className="bubble bubble-assistant">{streamingReply}</div>}
            {toolStatus && !streamingReply && <div className="tool-status">{toolStatus}</div>}
            {busy && !streamingReply && <TypingDots />}
            <div ref={scrollAnchor} />
          </div>
          <form className="widget-composer" onSubmit={handleSend}>
            <textarea
              ref={composerRef}
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              onKeyDown={handleComposerKeyDown}
              placeholder={t("composerPlaceholder")}
              aria-label="Your message"
              maxLength={MAX_MESSAGE_CHARS}
              rows={1}
              disabled={busy}
            />
            {draft.length > 0 && (
              <span
                className={`char-hint ${
                  remainingChars <= 0
                    ? "char-hint-limit"
                    : remainingChars <= CHAR_WARN_THRESHOLD
                      ? "char-hint-warn"
                      : ""
                }`}
                aria-live="polite"
              >
                {draft.length}/{MAX_MESSAGE_CHARS}
              </span>
            )}
            <button type="submit" disabled={busy || !draft.trim()}>
              {t("send")}
            </button>
          </form>
        </>
      )}

      {phase === "fallback" && (
        <form className="widget-fallback" onSubmit={handleFallbackSubmit}>
          <p>{t("fallbackIntro")}</p>
          <input
            name="email"
            type="email"
            placeholder={t("fallbackEmail")}
            maxLength={MAX_EMAIL_CHARS}
            autoComplete="email"
            required
          />
          <textarea
            name="message"
            placeholder={t("fallbackMessage")}
            rows={4}
            maxLength={MAX_MESSAGE_CHARS}
            required
          />
          {fallbackError && <p className="form-error">{fallbackError}</p>}
          <button type="submit">{t("fallbackSubmit")}</button>
        </form>
      )}

      {phase === "submitted" && (
        <div className="widget-done">
          <div className="done-mark">✓</div>
          <p>
            {t("doneMessage")}
            {finalizedTicket && (
              <span className="ticket-ref">
                {" "}
                {t("ticketRef")} {finalizedTicket.slice(0, 8)}
              </span>
            )}
          </p>
          <button className="widget-restart" onClick={handleRestart}>
            {t("newChat")}
          </button>
        </div>
      )}
    </div>
  );
}

function TypingDots() {
  return (
    <div className="typing-dots" aria-label="Nex is typing">
      <span /><span /><span />
    </div>
  );
}
