package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"nextreach/internal/scoring"
)

// LeadRow is one line of the admin table.
type LeadRow struct {
	ID          string    `json:"id"`
	SubmittedAt time.Time `json:"submitted_at"`
	Name        string    `json:"name"`
	Company     string    `json:"company"`
	Email       string    `json:"email"`
	Intent      string    `json:"intent"`
	Urgency     string    `json:"urgency"`
	Tier        string    `json:"tier"`
	Score       int       `json:"score"`
	Status      string    `json:"status"`
	Summary     string    `json:"summary"`
}

// LeadFilter narrows the admin list.
type LeadFilter struct {
	Tier      string
	TodayOnly bool
	Location  *time.Location
}

// ListLeads returns the triage table, newest-hottest first. Junk is excluded
// from the default view (persist-and-tag, plan §6) unless explicitly requested.
func (s *Store) ListLeads(ctx context.Context, filter LeadFilter) ([]LeadRow, error) {
	query := `SELECT cr.id, cr.created_at, e.name, e.company, e.email,
	                 cr.intent, cr.urgency, cr.tier, cr.score, cr.status, cr.summary
	            FROM contact_requests cr JOIN entities e ON e.id = cr.entity_id`
	var conditions []string
	var arguments []any

	if filter.Tier != "" {
		arguments = append(arguments, filter.Tier)
		conditions = append(conditions, fmt.Sprintf("cr.tier = $%d", len(arguments)))
	} else {
		arguments = append(arguments, scoring.TierJunk)
		conditions = append(conditions, fmt.Sprintf("cr.tier <> $%d", len(arguments)))
	}
	if filter.TodayOnly {
		startOfDay := startOfToday(filter.Location)
		arguments = append(arguments, startOfDay)
		conditions = append(conditions, fmt.Sprintf("cr.created_at >= $%d", len(arguments)))
	}

	for index, condition := range conditions {
		if index == 0 {
			query += " WHERE " + condition
		} else {
			query += " AND " + condition
		}
	}
	query += " ORDER BY cr.score DESC, cr.created_at DESC"

	rows, err := s.pool.Query(ctx, query, arguments...)
	if err != nil {
		return nil, fmt.Errorf("listing leads: %w", err)
	}
	defer rows.Close()

	leads := []LeadRow{}
	for rows.Next() {
		var row LeadRow
		if err := rows.Scan(&row.ID, &row.SubmittedAt, &row.Name, &row.Company, &row.Email,
			&row.Intent, &row.Urgency, &row.Tier, &row.Score, &row.Status, &row.Summary); err != nil {
			return nil, fmt.Errorf("scanning lead row: %w", err)
		}
		leads = append(leads, row)
	}
	return leads, rows.Err()
}

func startOfToday(location *time.Location) time.Time {
	if location == nil {
		location = time.UTC
	}
	now := time.Now().In(location)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
}

// TranscriptMessage is one visible line of a conversation transcript.
type TranscriptMessage struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// LeadDetail is the admin drawer payload.
type LeadDetail struct {
	Lead           LeadRow             `json:"lead"`
	Problem        string              `json:"problem"`
	Qualifiers     json.RawMessage     `json:"qualifiers"`
	SuggestedReply string              `json:"suggested_reply"`
	EnrichStatus   string              `json:"enrich_status"`
	Transcript     []TranscriptMessage `json:"transcript"`
}

// GetLeadDetail loads one ticket with its qualifier snapshot and transcript.
func (s *Store) GetLeadDetail(ctx context.Context, ticketID string) (LeadDetail, error) {
	var detail LeadDetail
	row := s.pool.QueryRow(ctx,
		`SELECT cr.id, cr.created_at, e.name, e.company, e.email, cr.intent, cr.urgency,
		        cr.tier, cr.score, cr.status, cr.summary, cr.problem, cr.qualifiers,
		        COALESCE(cr.suggested_reply, ''), cr.enrich_status
		   FROM contact_requests cr JOIN entities e ON e.id = cr.entity_id
		  WHERE cr.id = $1`, ticketID)
	if err := row.Scan(&detail.Lead.ID, &detail.Lead.SubmittedAt, &detail.Lead.Name,
		&detail.Lead.Company, &detail.Lead.Email, &detail.Lead.Intent, &detail.Lead.Urgency,
		&detail.Lead.Tier, &detail.Lead.Score, &detail.Lead.Status, &detail.Lead.Summary,
		&detail.Problem, &detail.Qualifiers, &detail.SuggestedReply, &detail.EnrichStatus); err != nil {
		return LeadDetail{}, fmt.Errorf("loading lead detail: %w", err)
	}

	// All conversations attached to the ticket (N:1) in one chronological feed;
	// tool-call plumbing rows are excluded from the human-facing transcript.
	rows, err := s.pool.Query(ctx,
		`SELECT m.role, m.content, m.created_at
		   FROM messages m JOIN conversations c ON c.id = m.conversation_id
		  WHERE c.contact_request_id = $1 AND m.role IN ('user', 'assistant') AND m.content <> ''
		  ORDER BY m.created_at, m.id`, ticketID)
	if err != nil {
		return LeadDetail{}, fmt.Errorf("loading transcript: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var message TranscriptMessage
		if err := rows.Scan(&message.Role, &message.Content, &message.CreatedAt); err != nil {
			return LeadDetail{}, fmt.Errorf("scanning transcript message: %w", err)
		}
		detail.Transcript = append(detail.Transcript, message)
	}
	return detail, rows.Err()
}

// SaveEnrichment writes the post-commit LLM note onto the ticket (plan §5.6),
// replacing the deterministic P1 summary with the rep-facing one.
func (s *Store) SaveEnrichment(ctx context.Context, ticketID, summary, suggestedReply string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE contact_requests
		    SET summary = $1, suggested_reply = $2, enrich_status = $3, updated_at = now()
		  WHERE id = $4`, summary, suggestedReply, EnrichOK, ticketID)
	if err != nil {
		return fmt.Errorf("saving enrichment: %w", err)
	}
	return nil
}

// MarkEnrichNeedsReview downgrades a ticket whose enrichment failed - the
// deterministic summary stays, the rep just gets no AI note.
func (s *Store) MarkEnrichNeedsReview(ctx context.Context, ticketID string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE contact_requests SET enrich_status = $1, updated_at = now() WHERE id = $2`,
		EnrichNeedsReview, ticketID)
	if err != nil {
		return fmt.Errorf("marking enrichment for review: %w", err)
	}
	return nil
}

// UpdateLeadStatus moves a ticket through the status workflow.
func (s *Store) UpdateLeadStatus(ctx context.Context, ticketID, status string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE contact_requests SET status = $1, updated_at = now() WHERE id = $2`, status, ticketID)
	if err != nil {
		return fmt.Errorf("updating lead status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("lead %s not found", ticketID)
	}
	return nil
}
