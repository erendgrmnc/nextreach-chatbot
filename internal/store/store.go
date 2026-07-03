// Package store is the pgx-backed persistence layer: sessions, conversations,
// messages, and the one-transaction finalize (plan §4-§5).
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nextreach/internal/lead"
	"nextreach/internal/llm"
)

// SessionLifetime matches the nr_session cookie expiry (plan §2 decisions).
const SessionLifetime = 30 * 24 * time.Hour

// Conversation statuses.
const (
	ConversationActive    = "active"
	ConversationFinalized = "finalized"
	ConversationAbandoned = "abandoned"
)

// conversationIdleTimeout bounds same-browser recovery (plan §5.1): an active
// thread idle longer than this reads as a new visit, not an accidental reload.
const conversationIdleTimeout = 30 * time.Minute

// Enrichment statuses (plan §5.6): pending is the column default at insert.
const (
	EnrichOK          = "ok"
	EnrichNeedsReview = "needs_review"
)

// Funnel event types (plan §8): session_created and finalized are written
// inside their transactions; the rest are best-effort via RecordEvent.
const (
	EventSessionCreated      = "session_created"
	EventConversationEngaged = "conversation_engaged"
	EventEmailCaptured       = "email_captured"
	EventEmailDeclined       = "email_declined"
	EventFinalized           = "finalized"
	EventFallbackUsed        = "fallback_used"
	EventOffTopicLockdown    = "offtopic_lockdown"
)

// Store wraps the connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// New wraps an existing pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Ping verifies database connectivity.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Session is one browser session (anonymous until email capture).
type Session struct {
	ID       string
	Token    string
	EntityID *string
}

// Conversation is one chat thread with its server-authoritative slot state.
type Conversation struct {
	ID               string
	SessionID        string
	EntityID         *string
	ContactRequestID *string
	Status           string
	State            lead.SlotState
}

// StoredMessage is a persisted turn, used for both loop replay and transcripts.
type StoredMessage struct {
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolName   string          `json:"tool_name,omitempty"`
	Args       json.RawMessage `json:"args,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

// CreateSession opens an anonymous session plus its first conversation.
func (s *Store) CreateSession(ctx context.Context, ipHash string) (Session, Conversation, error) {
	var session Session
	var conversation Conversation

	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		expiresAt := time.Now().Add(SessionLifetime)
		row := tx.QueryRow(ctx,
			`INSERT INTO sessions (ip_hash, expires_at) VALUES ($1, $2) RETURNING id, session_token`,
			ipHash, expiresAt)
		if err := row.Scan(&session.ID, &session.Token); err != nil {
			return fmt.Errorf("inserting session: %w", err)
		}

		row = tx.QueryRow(ctx,
			`INSERT INTO conversations (session_id) VALUES ($1) RETURNING id`, session.ID)
		if err := row.Scan(&conversation.ID); err != nil {
			return fmt.Errorf("inserting conversation: %w", err)
		}
		conversation.SessionID = session.ID
		conversation.Status = ConversationActive

		_, err := tx.Exec(ctx, `INSERT INTO events (session_id, type) VALUES ($1, 'session_created')`, session.ID)
		return err
	})
	if err != nil {
		return Session{}, Conversation{}, err
	}
	return session, conversation, nil
}

// SessionByToken loads a session by its cookie token.
func (s *Store) SessionByToken(ctx context.Context, token string) (Session, error) {
	var session Session
	row := s.pool.QueryRow(ctx,
		`SELECT id, session_token, entity_id FROM sessions WHERE session_token = $1 AND expires_at > now()`, token)
	if err := row.Scan(&session.ID, &session.Token, &session.EntityID); err != nil {
		return Session{}, fmt.Errorf("loading session by token: %w", err)
	}
	return session, nil
}

// ActiveConversation returns the session's open conversation, creating one if
// the previous thread was finalized (same-browser recovery, plan §5.1).
func (s *Store) ActiveConversation(ctx context.Context, sessionID string) (Conversation, error) {
	conversation, err := s.scanConversation(s.pool.QueryRow(ctx,
		`SELECT id, session_id, entity_id, contact_request_id, status, state
		   FROM conversations WHERE session_id = $1 AND status = $2
		   ORDER BY created_at DESC LIMIT 1`, sessionID, ConversationActive))
	if err == nil {
		return conversation, nil
	}
	if err != pgx.ErrNoRows {
		return Conversation{}, fmt.Errorf("loading active conversation: %w", err)
	}
	return s.newConversation(ctx, sessionID)
}

// shouldResume decides whether a rehydrating widget picks an active thread
// back up. Threads with nothing worth recovering restart fresh: answered
// support questions (they never file a ticket, plan §5), locked-down
// off-topic threads, conversations the visitor said goodbye to, used threads
// that captured no lead progress, and anything idle past the timeout.
func shouldResume(conversation Conversation, createdAt, lastActivity, now time.Time) bool {
	state := conversation.State
	if state.Intent == string(lead.IntentSupport) {
		return false
	}
	if state.OffTopicLockdown() || state.Concluded {
		return false
	}
	// lastActivity beyond createdAt means messages exist; a fresh empty
	// conversation must resume or every refresh would churn a new row.
	if lastActivity.After(createdAt) && !state.HasCapture() {
		return false
	}
	return now.Sub(lastActivity) <= conversationIdleTimeout
}

// ResumableConversation returns the conversation a refreshed widget should
// show: the active thread while it is worth recovering, otherwise a fresh one
// (the settled or stale thread is marked abandoned). Message sends keep using
// ActiveConversation — an open widget never restarts mid-chat.
func (s *Store) ResumableConversation(ctx context.Context, sessionID string) (Conversation, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT c.id, c.session_id, c.entity_id, c.contact_request_id, c.status, c.state,
		        c.created_at,
		        GREATEST(c.created_at, COALESCE(
		            (SELECT max(m.created_at) FROM messages m WHERE m.conversation_id = c.id),
		            c.created_at))
		   FROM conversations c
		  WHERE c.session_id = $1 AND c.status = $2
		  ORDER BY c.created_at DESC LIMIT 1`, sessionID, ConversationActive)

	var conversation Conversation
	var stateJSON []byte
	var createdAt, lastActivity time.Time
	err := row.Scan(&conversation.ID, &conversation.SessionID, &conversation.EntityID,
		&conversation.ContactRequestID, &conversation.Status, &stateJSON, &createdAt, &lastActivity)
	if err == pgx.ErrNoRows {
		return s.newConversation(ctx, sessionID)
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("loading resumable conversation: %w", err)
	}
	if len(stateJSON) > 0 {
		if err := json.Unmarshal(stateJSON, &conversation.State); err != nil {
			return Conversation{}, fmt.Errorf("decoding conversation state: %w", err)
		}
	}

	if shouldResume(conversation, createdAt, lastActivity, time.Now()) {
		return conversation, nil
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE conversations SET status = $1 WHERE id = $2`,
		ConversationAbandoned, conversation.ID); err != nil {
		return Conversation{}, fmt.Errorf("abandoning settled conversation: %w", err)
	}
	return s.newConversation(ctx, sessionID)
}

func (s *Store) newConversation(ctx context.Context, sessionID string) (Conversation, error) {
	row := s.pool.QueryRow(ctx,
		`INSERT INTO conversations (session_id) VALUES ($1)
		 RETURNING id, session_id, entity_id, contact_request_id, status, state`, sessionID)
	conversation, err := s.scanConversation(row)
	if err != nil {
		return Conversation{}, fmt.Errorf("creating conversation: %w", err)
	}
	return conversation, nil
}

// ConversationByID loads one conversation and verifies session ownership.
func (s *Store) ConversationByID(ctx context.Context, conversationID, sessionID string) (Conversation, error) {
	conversation, err := s.scanConversation(s.pool.QueryRow(ctx,
		`SELECT id, session_id, entity_id, contact_request_id, status, state
		   FROM conversations WHERE id = $1 AND session_id = $2`, conversationID, sessionID))
	if err != nil {
		return Conversation{}, fmt.Errorf("loading conversation: %w", err)
	}
	return conversation, nil
}

func (s *Store) scanConversation(row pgx.Row) (Conversation, error) {
	var conversation Conversation
	var stateJSON []byte
	if err := row.Scan(&conversation.ID, &conversation.SessionID, &conversation.EntityID,
		&conversation.ContactRequestID, &conversation.Status, &stateJSON); err != nil {
		return Conversation{}, err
	}
	if len(stateJSON) > 0 {
		if err := json.Unmarshal(stateJSON, &conversation.State); err != nil {
			return Conversation{}, fmt.Errorf("decoding conversation state: %w", err)
		}
	}
	return conversation, nil
}

// CoarseTicket is the visitor-facing view of a previous request: coarse
// status only - never summaries or transcripts, because the email that
// identified the visitor is unverified (plan §8).
type CoarseTicket struct {
	Intent      string    `json:"intent"`
	Status      string    `json:"status"`
	SubmittedAt time.Time `json:"submitted_at"`
}

// coarseTicketLimit bounds how much history a status question surfaces.
const coarseTicketLimit = 5

// CoarseTicketsForEntity lists an entity's most recent requests for the
// get_my_tickets tool. The entity id is always resolved server-side.
func (s *Store) CoarseTicketsForEntity(ctx context.Context, entityID string) ([]CoarseTicket, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT intent, status, created_at FROM contact_requests
		  WHERE entity_id = $1 ORDER BY created_at DESC LIMIT $2`, entityID, coarseTicketLimit)
	if err != nil {
		return nil, fmt.Errorf("listing coarse tickets: %w", err)
	}
	defer rows.Close()

	tickets := []CoarseTicket{}
	for rows.Next() {
		var ticket CoarseTicket
		if err := rows.Scan(&ticket.Intent, &ticket.Status, &ticket.SubmittedAt); err != nil {
			return nil, fmt.Errorf("scanning coarse ticket: %w", err)
		}
		tickets = append(tickets, ticket)
	}
	return tickets, rows.Err()
}

// KnownEntity is what the server already knows about an identified visitor.
type KnownEntity struct {
	Email       string
	Name        string
	Company     string
	CompanySize string
}

// EntityByID loads an identified visitor's known fields.
func (s *Store) EntityByID(ctx context.Context, entityID string) (KnownEntity, error) {
	var entity KnownEntity
	err := s.pool.QueryRow(ctx,
		`SELECT email, name, company, company_size FROM entities WHERE id = $1`, entityID).
		Scan(&entity.Email, &entity.Name, &entity.Company, &entity.CompanySize)
	if err != nil {
		return KnownEntity{}, fmt.Errorf("loading entity: %w", err)
	}
	return entity, nil
}

// EntityIDByEmail resolves an entity by email, reporting whether one exists.
func (s *Store) EntityIDByEmail(ctx context.Context, email string) (string, bool, error) {
	var entityID string
	err := s.pool.QueryRow(ctx,
		`SELECT id FROM entities WHERE email = lower($1)`, strings.TrimSpace(email)).Scan(&entityID)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("resolving entity by email: %w", err)
	}
	return entityID, true, nil
}

// EntityIDForSession returns the session's bound entity, if identity was
// established in an earlier conversation (same-browser recovery, plan §5.1).
func (s *Store) EntityIDForSession(ctx context.Context, sessionID string) (string, bool, error) {
	var entityID *string
	err := s.pool.QueryRow(ctx,
		`SELECT entity_id FROM sessions WHERE id = $1`, sessionID).Scan(&entityID)
	if err != nil {
		return "", false, fmt.Errorf("resolving session entity: %w", err)
	}
	if entityID == nil {
		return "", false, nil
	}
	return *entityID, true, nil
}

// SaveState persists the slot state after a merge (server-authoritative).
func (s *Store) SaveState(ctx context.Context, conversationID string, state lead.SlotState) error {
	stateJSON, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encoding conversation state: %w", err)
	}
	_, err = s.pool.Exec(ctx, `UPDATE conversations SET state = $1 WHERE id = $2`, stateJSON, conversationID)
	if err != nil {
		return fmt.Errorf("saving conversation state: %w", err)
	}
	return nil
}

// AppendMessage persists one turn (user text, assistant text, assistant tool
// call, or tool result).
func (s *Store) AppendMessage(ctx context.Context, conversationID string, message llm.Message) error {
	var args []byte
	if len(message.ToolCalls) > 0 {
		encoded, err := json.Marshal(message.ToolCalls)
		if err != nil {
			return fmt.Errorf("encoding tool calls: %w", err)
		}
		args = encoded
	}
	toolCallID := message.ToolCallID
	toolName := message.ToolName
	if len(message.ToolCalls) == 1 {
		toolCallID = message.ToolCalls[0].ID
		toolName = message.ToolCalls[0].Name
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO messages (conversation_id, role, content, tool_call_id, tool_name, args)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		conversationID, message.Role, message.Content, toolCallID, toolName, args)
	if err != nil {
		return fmt.Errorf("appending message: %w", err)
	}
	return nil
}

// History replays the conversation as LLM messages (tool calls included).
func (s *Store) History(ctx context.Context, conversationID string) ([]llm.Message, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT role, content, tool_call_id, tool_name, args
		   FROM messages WHERE conversation_id = $1 ORDER BY created_at, id`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("loading history: %w", err)
	}
	defer rows.Close()

	var history []llm.Message
	for rows.Next() {
		var message llm.Message
		var args []byte
		if err := rows.Scan(&message.Role, &message.Content, &message.ToolCallID, &message.ToolName, &args); err != nil {
			return nil, fmt.Errorf("scanning message: %w", err)
		}
		if message.Role == llm.RoleAssistant && len(args) > 0 {
			if err := json.Unmarshal(args, &message.ToolCalls); err != nil {
				return nil, fmt.Errorf("decoding tool calls: %w", err)
			}
		}
		history = append(history, message)
	}
	return history, rows.Err()
}

// RecordEvent appends a funnel event.
func (s *Store) RecordEvent(ctx context.Context, sessionID, eventType string) {
	// Funnel events are best-effort; they never fail a user-facing request.
	_, _ = s.pool.Exec(ctx, `INSERT INTO events (session_id, type) VALUES ($1, $2)`, sessionID, eventType)
}

// IdempotentResponse returns the stored response for a session-scoped
// Idempotency-Key, if this exact request was already processed.
func (s *Store) IdempotentResponse(ctx context.Context, sessionID, key string) (json.RawMessage, bool, error) {
	var response json.RawMessage
	err := s.pool.QueryRow(ctx,
		`SELECT response FROM idempotency_keys WHERE session_id = $1 AND key = $2`,
		sessionID, key).Scan(&response)
	if err == pgx.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("loading idempotent response: %w", err)
	}
	return response, true, nil
}

// SaveIdempotentResponse stores a response for replay; a concurrent duplicate
// keeps the first write.
func (s *Store) SaveIdempotentResponse(ctx context.Context, sessionID, key string, response any) error {
	encoded, err := json.Marshal(response)
	if err != nil {
		return fmt.Errorf("encoding idempotent response: %w", err)
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO idempotency_keys (session_id, key, response) VALUES ($1, $2, $3)
		 ON CONFLICT (session_id, key) DO NOTHING`, sessionID, key, encoded)
	if err != nil {
		return fmt.Errorf("saving idempotent response: %w", err)
	}
	return nil
}

// TemplateAnswer returns the curated answer for an intent (P1 search_kb) in
// the requested language, falling back to English when no localized row exists.
func (s *Store) TemplateAnswer(ctx context.Context, intent, language string) (string, bool, error) {
	var content string
	err := s.pool.QueryRow(ctx,
		`SELECT content FROM answer_templates
		  WHERE intent = $1 AND language IN ($2, 'en')
		  ORDER BY (language = $2) DESC LIMIT 1`, intent, language).Scan(&content)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("loading answer template: %w", err)
	}
	return content, true, nil
}
