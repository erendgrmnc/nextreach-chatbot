package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"nextreach/internal/lead"
	"nextreach/internal/orchestrator"
	"nextreach/internal/store"
)

const (
	sessionCookieName = "nr_session"
	maxMessageBytes   = 4 << 10 // generous for a chat message, hostile to abuse
	// turnTimeout bounds one visitor turn end to end. Without it, the LLM
	// retry ladder can stretch a turn for minutes while the widget shows
	// typing dots with no way out.
	turnTimeout = 2 * time.Minute
)

// handleCreateSession opens an anonymous session: no modal, no email - the
// gate moved to the commitment point (plan §5.1).
func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	session, conversation, err := s.store.CreateSession(r.Context(), hashIP(s.clientIP(r)))
	if err != nil {
		s.logger.Error("create session failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create session")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    session.Token,
		Path:     "/",
		MaxAge:   int(store.SessionLifetime.Seconds()),
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusCreated, map[string]string{
		"session_id":      session.ID,
		"conversation_id": conversation.ID,
	})
}

// handleGetSession rehydrates the widget after a refresh. Resume rules apply
// here only: settled or stale threads restart fresh (store.shouldResume).
func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	session, ok := s.authorizeSession(w, r)
	if !ok {
		return
	}
	conversation, err := s.store.ResumableConversation(r.Context(), session.ID)
	if err != nil {
		s.logger.Error("load conversation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not load conversation")
		return
	}
	history, err := s.store.History(r.Context(), conversation.ID)
	if err != nil {
		s.logger.Error("load history failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not load history")
		return
	}

	type visibleMessage struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	visible := []visibleMessage{}
	for _, message := range history {
		if (message.Role == "user" || message.Role == "assistant") && message.Content != "" {
			visible = append(visible, visibleMessage{Role: message.Role, Content: message.Content})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":       session.ID,
		"conversation_id":  conversation.ID,
		"status":           conversation.Status,
		"messages":         visible,
		"has_open_request": s.hasOpenRequest(r.Context(), session),
	})
}

// hasOpenRequest reports whether a returning, identified visitor has an
// unfinished request - the widget greets them accordingly (plan §5.1).
func (s *Server) hasOpenRequest(ctx context.Context, session store.Session) bool {
	if session.EntityID == nil {
		return false
	}
	tickets, err := s.store.CoarseTicketsForEntity(ctx, *session.EntityID)
	if err != nil {
		s.logger.Error("open request lookup failed", "error", err)
		return false
	}
	for _, ticket := range tickets {
		if ticket.Status != "closed" {
			return true
		}
	}
	return false
}

// handleSendMessage runs one visitor turn and streams the SSE contract
// (text / tool / done / error - plan §3).
func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	session, ok := s.authorizeSession(w, r)
	if !ok {
		return
	}

	var body struct {
		Content  string `json:"content"`
		Language string `json:"language"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessageBytes)).Decode(&body); err != nil || body.Content == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be {\"content\": \"...\", \"language\"?: \"en|tr\"}")
		return
	}

	conversation, err := s.store.ActiveConversation(r.Context(), session.ID)
	if err != nil {
		s.logger.Error("load conversation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not load conversation")
		return
	}

	stream, err := newSSEStream(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "server cannot stream")
		return
	}

	turnCtx, cancelTurn := context.WithTimeout(r.Context(), turnTimeout)
	defer cancelTurn()

	result, err := s.orchestrator.HandleMessage(turnCtx, conversation, body.Content, lead.NormalizeLanguage(body.Language), stream.emit)
	if err != nil {
		s.logger.Error("turn failed", "error", err, "conversation", conversation.ID)
		// The widget's fallback form path triggers on this event (plan §5.7).
		stream.emit("error", map[string]string{"code": "llm_error", "message": "assistant unavailable"})
		return
	}

	donePayload := map[string]string{"conversation_status": result.ConversationStatus}
	if result.TicketID != "" {
		donePayload["ticket_id"] = result.TicketID
	}
	stream.emit("done", donePayload)
}

// handleFallbackFinalize is the plain email + message form used only on
// LLM/stream errors (plan §5.7) - it creates a low-completeness ticket.
func (s *Server) handleFallbackFinalize(w http.ResponseWriter, r *http.Request) {
	session, ok := s.authorizeSession(w, r)
	if !ok {
		return
	}

	var body struct {
		Email   string `json:"email"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessageBytes)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be {\"email\", \"message\"}")
		return
	}
	if !lead.ValidEmail(body.Email) {
		writeError(w, http.StatusBadRequest, "invalid_email", "a valid email is required")
		return
	}

	conversation, err := s.store.ActiveConversation(r.Context(), session.ID)
	if err != nil {
		s.logger.Error("load conversation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not load conversation")
		return
	}

	// A repeated Idempotency-Key replays the stored response instead of
	// creating a second ticket (plan §3; retry-safe form submits).
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey != "" {
		stored, replay, err := s.store.IdempotentResponse(r.Context(), session.ID, idempotencyKey)
		if err != nil {
			s.logger.Error("idempotency lookup failed", "error", err)
		} else if replay {
			w.Header().Set("Idempotency-Replayed", "true")
			writeJSON(w, http.StatusCreated, json.RawMessage(stored))
			return
		}
	}

	slots := conversation.State
	slots.Email = body.Email
	if slots.Intent == "" {
		slots.Intent = string(lead.IntentOther)
	}
	if slots.Problem == "" {
		slots.Problem = body.Message
	}

	finalizeResult, err := s.store.Finalize(r.Context(), conversation, slots, orchestrator.BuildSummary(slots))
	if err != nil {
		s.logger.Error("fallback finalize failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not submit request")
		return
	}
	s.store.RecordEvent(r.Context(), session.ID, store.EventFallbackUsed)
	s.orchestrator.EnrichTicketAsync(finalizeResult.TicketID, conversation.ID, slots)

	payload := map[string]any{
		"ticket_id": finalizeResult.TicketID,
		"attached":  finalizeResult.Attached,
	}
	if idempotencyKey != "" {
		if err := s.store.SaveIdempotentResponse(r.Context(), session.ID, idempotencyKey, payload); err != nil {
			s.logger.Error("idempotency save failed", "error", err)
		}
	}
	writeJSON(w, http.StatusCreated, payload)
}

// authorizeSession checks that the cookie token owns the {id} in the path -
// session state stays server-authoritative.
func (s *Server) authorizeSession(w http.ResponseWriter, r *http.Request) (store.Session, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "no_session", "missing session cookie")
		return store.Session{}, false
	}
	session, err := s.store.SessionByToken(r.Context(), cookie.Value)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_session", "session expired or unknown")
		return store.Session{}, false
	}
	if pathID := r.PathValue("id"); pathID != "" && pathID != session.ID {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return store.Session{}, false
	}
	return session, true
}

func hashIP(address string) string {
	digest := sha256.Sum256([]byte(address))
	return hex.EncodeToString(digest[:])
}
