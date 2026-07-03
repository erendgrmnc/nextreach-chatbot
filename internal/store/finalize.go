package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"nextreach/internal/lead"
	"nextreach/internal/scoring"
)

// DedupWindow: a new request attaches to the visitor's open ticket only when
// that ticket is younger than this (plan §5.6).
const DedupWindow = 7 * 24 * time.Hour

// Ticket statuses.
const (
	TicketNew      = "new"
	TicketInReview = "in_review"
	TicketClosed   = "closed"
)

// ValidTicketStatus guards the admin PATCH input.
func ValidTicketStatus(status string) bool {
	return status == TicketNew || status == TicketInReview || status == TicketClosed
}

// OpenTicket is a candidate row read under FOR UPDATE during finalize.
type OpenTicket struct {
	ID        string
	Intent    string
	Status    string
	CreatedAt time.Time
}

// DedupMatch is the pure dedup gate: same intent + not closed + inside the
// window. Kept free of SQL so the decision is unit-testable.
func DedupMatch(candidates []OpenTicket, intent string, now time.Time) (OpenTicket, bool) {
	for _, candidate := range candidates {
		if candidate.Status == TicketClosed {
			continue
		}
		if candidate.Intent != intent {
			continue
		}
		if now.Sub(candidate.CreatedAt) > DedupWindow {
			continue
		}
		return candidate, true
	}
	return OpenTicket{}, false
}

// FinalizeResult reports what the transaction produced.
type FinalizeResult struct {
	TicketID string
	Attached bool // true when deduped onto an existing ticket
}

// Finalize runs the one-transaction pipeline (plan §5.6): merge entity ->
// lock open tickets FOR UPDATE -> dedup -> attach or create -> deterministic
// score + summary -> commit. LLM enrichment is intentionally outside (P3).
func (s *Store) Finalize(ctx context.Context, conversation Conversation, slots lead.SlotState, summary string) (FinalizeResult, error) {
	if slots.Email == "" {
		return FinalizeResult{}, fmt.Errorf("finalize requires a captured email")
	}

	var result FinalizeResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		entityID, err := upsertEntity(ctx, tx, slots)
		if err != nil {
			return err
		}
		if err := bindEntity(ctx, tx, conversation, entityID); err != nil {
			return err
		}

		// FOR UPDATE before the dedup read - serializes concurrent finalizes
		// for this entity so two racing submits converge on one ticket.
		candidates, err := lockOpenTickets(ctx, tx, entityID)
		if err != nil {
			return err
		}

		if match, found := DedupMatch(candidates, slots.Intent, time.Now()); found {
			result = FinalizeResult{TicketID: match.ID, Attached: true}
			_, err = tx.Exec(ctx, `UPDATE contact_requests SET updated_at = now() WHERE id = $1`, match.ID)
			if err != nil {
				return fmt.Errorf("touching deduped ticket: %w", err)
			}
		} else {
			ticketID, err := insertTicket(ctx, tx, entityID, slots, summary)
			if err != nil {
				return err
			}
			result = FinalizeResult{TicketID: ticketID}
		}

		_, err = tx.Exec(ctx,
			`UPDATE conversations SET contact_request_id = $1, status = $2 WHERE id = $3`,
			result.TicketID, ConversationFinalized, conversation.ID)
		if err != nil {
			return fmt.Errorf("linking conversation to ticket: %w", err)
		}

		_, err = tx.Exec(ctx, `INSERT INTO events (session_id, type) VALUES ($1, 'finalized')`, conversation.SessionID)
		return err
	})
	if err != nil {
		return FinalizeResult{}, fmt.Errorf("finalize transaction: %w", err)
	}
	return result, nil
}

func upsertEntity(ctx context.Context, tx pgx.Tx, slots lead.SlotState) (string, error) {
	// COALESCE keeps previously known values when the new capture left them blank.
	var entityID string
	err := tx.QueryRow(ctx,
		`INSERT INTO entities (email, name, company, company_size)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (email) DO UPDATE SET
		     name         = COALESCE(NULLIF(EXCLUDED.name, ''), entities.name),
		     company      = COALESCE(NULLIF(EXCLUDED.company, ''), entities.company),
		     company_size = COALESCE(NULLIF(EXCLUDED.company_size, ''), entities.company_size)
		 RETURNING id`,
		slots.Email, slots.Name, slots.Company, slots.CompanySize).Scan(&entityID)
	if err != nil {
		return "", fmt.Errorf("upserting entity: %w", err)
	}
	return entityID, nil
}

func bindEntity(ctx context.Context, tx pgx.Tx, conversation Conversation, entityID string) error {
	if _, err := tx.Exec(ctx, `UPDATE conversations SET entity_id = $1 WHERE id = $2`, entityID, conversation.ID); err != nil {
		return fmt.Errorf("binding conversation to entity: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET entity_id = $1 WHERE id = $2`, entityID, conversation.SessionID); err != nil {
		return fmt.Errorf("binding session to entity: %w", err)
	}
	return nil
}

func lockOpenTickets(ctx context.Context, tx pgx.Tx, entityID string) ([]OpenTicket, error) {
	rows, err := tx.Query(ctx,
		`SELECT id, intent, status, created_at FROM contact_requests
		  WHERE entity_id = $1 AND status <> $2 AND created_at > now() - $3::interval
		  FOR UPDATE`,
		entityID, TicketClosed, DedupWindow.String())
	if err != nil {
		return nil, fmt.Errorf("locking open tickets: %w", err)
	}
	defer rows.Close()

	var tickets []OpenTicket
	for rows.Next() {
		var ticket OpenTicket
		if err := rows.Scan(&ticket.ID, &ticket.Intent, &ticket.Status, &ticket.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning open ticket: %w", err)
		}
		tickets = append(tickets, ticket)
	}
	return tickets, rows.Err()
}

func insertTicket(ctx context.Context, tx pgx.Tx, entityID string, slots lead.SlotState, summary string) (string, error) {
	scored := scoring.Score(slots)
	qualifiers, err := json.Marshal(map[string]any{
		"company":      slots.Company,
		"company_size": slots.CompanySize,
		"name":         slots.Name,
		"declined":     declinedList(slots),
		"reasons":      scored.Reasons,
	})
	if err != nil {
		return "", fmt.Errorf("encoding qualifiers: %w", err)
	}

	var ticketID string
	err = tx.QueryRow(ctx,
		`INSERT INTO contact_requests (entity_id, intent, problem, urgency, qualifiers, score, tier, summary)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		entityID, slots.Intent, slots.Problem, slots.Urgency, qualifiers, scored.Score, scored.Tier, summary).Scan(&ticketID)
	if err != nil {
		return "", fmt.Errorf("inserting ticket: %w", err)
	}
	return ticketID, nil
}

func declinedList(slots lead.SlotState) []string {
	var declined []string
	for slot := range slots.Declined {
		declined = append(declined, slot)
	}
	return declined
}
