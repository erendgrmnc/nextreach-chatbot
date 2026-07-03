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
	EntityID    string    `json:"entity_id"`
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

// LeadFilter narrows the admin list (all filters combine server-side).
type LeadFilter struct {
	Tier      string
	Intent    string
	Status    string
	Search    string
	TodayOnly bool
	Location  *time.Location
}

// ListLeads returns the triage table, newest-hottest first. Junk is excluded
// from the default view (persist-and-tag, plan §6) unless explicitly requested.
func (s *Store) ListLeads(ctx context.Context, filter LeadFilter) ([]LeadRow, error) {
	query := `SELECT cr.id, cr.entity_id, cr.created_at, e.name, e.company, e.email,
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
	if filter.Intent != "" {
		arguments = append(arguments, filter.Intent)
		conditions = append(conditions, fmt.Sprintf("cr.intent = $%d", len(arguments)))
	}
	if filter.Status != "" {
		arguments = append(arguments, filter.Status)
		conditions = append(conditions, fmt.Sprintf("cr.status = $%d", len(arguments)))
	}
	if filter.Search != "" {
		arguments = append(arguments, "%"+filter.Search+"%")
		placeholder := len(arguments)
		conditions = append(conditions, fmt.Sprintf(
			"(e.name ILIKE $%d OR e.company ILIKE $%d OR e.email ILIKE $%d OR cr.summary ILIKE $%d)",
			placeholder, placeholder, placeholder, placeholder))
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
		if err := rows.Scan(&row.ID, &row.EntityID, &row.SubmittedAt, &row.Name, &row.Company, &row.Email,
			&row.Intent, &row.Urgency, &row.Tier, &row.Score, &row.Status, &row.Summary); err != nil {
			return nil, fmt.Errorf("scanning lead row: %w", err)
		}
		leads = append(leads, row)
	}
	return leads, rows.Err()
}

// AdminStats is the counters payload for /api/admin/stats (plan §7 P3).
type AdminStats struct {
	TodayTotal int            `json:"today_total"`
	TierCounts map[string]int `json:"tier_counts"`
	Funnel     map[string]int `json:"funnel"`
	// Timezone defines "today" - the UI renders timestamps in it so the
	// submitted column always agrees with the Today filter.
	Timezone string `json:"timezone"`
}

// AdminStatsToday aggregates today's tickets by tier plus today's funnel
// events, in the admin timezone.
func (s *Store) AdminStatsToday(ctx context.Context, location *time.Location) (AdminStats, error) {
	stats := AdminStats{TierCounts: map[string]int{}, Funnel: map[string]int{}}
	if location != nil {
		stats.Timezone = location.String()
	}
	startOfDay := startOfToday(location)

	rows, err := s.pool.Query(ctx,
		`SELECT tier, count(*) FROM contact_requests WHERE created_at >= $1 GROUP BY tier`, startOfDay)
	if err != nil {
		return AdminStats{}, fmt.Errorf("counting tickets by tier: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var tier string
		var count int
		if err := rows.Scan(&tier, &count); err != nil {
			return AdminStats{}, fmt.Errorf("scanning tier count: %w", err)
		}
		stats.TierCounts[tier] = count
		if tier != scoring.TierJunk {
			stats.TodayTotal += count
		}
	}
	if err := rows.Err(); err != nil {
		return AdminStats{}, err
	}

	eventRows, err := s.pool.Query(ctx,
		`SELECT type, count(*) FROM events WHERE created_at >= $1 GROUP BY type`, startOfDay)
	if err != nil {
		return AdminStats{}, fmt.Errorf("counting funnel events: %w", err)
	}
	defer eventRows.Close()
	for eventRows.Next() {
		var eventType string
		var count int
		if err := eventRows.Scan(&eventType, &count); err != nil {
			return AdminStats{}, fmt.Errorf("scanning funnel count: %w", err)
		}
		stats.Funnel[eventType] = count
	}
	return stats, eventRows.Err()
}

// EntityHistory is the contact history for one person (plan §3 admin API).
type EntityHistory struct {
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Company   string    `json:"company"`
	FirstSeen time.Time `json:"first_seen"`
	Tickets   []LeadRow `json:"tickets"`
}

// GetEntityHistory loads an entity and every request it ever filed.
func (s *Store) GetEntityHistory(ctx context.Context, entityID string) (EntityHistory, error) {
	var history EntityHistory
	err := s.pool.QueryRow(ctx,
		`SELECT email, name, company, created_at FROM entities WHERE id = $1`, entityID).
		Scan(&history.Email, &history.Name, &history.Company, &history.FirstSeen)
	if err != nil {
		return EntityHistory{}, fmt.Errorf("loading entity: %w", err)
	}

	rows, err := s.pool.Query(ctx,
		`SELECT cr.id, cr.entity_id, cr.created_at, e.name, e.company, e.email,
		        cr.intent, cr.urgency, cr.tier, cr.score, cr.status, cr.summary
		   FROM contact_requests cr JOIN entities e ON e.id = cr.entity_id
		  WHERE cr.entity_id = $1 ORDER BY cr.created_at DESC`, entityID)
	if err != nil {
		return EntityHistory{}, fmt.Errorf("loading entity tickets: %w", err)
	}
	defer rows.Close()

	history.Tickets = []LeadRow{}
	for rows.Next() {
		var row LeadRow
		if err := rows.Scan(&row.ID, &row.EntityID, &row.SubmittedAt, &row.Name, &row.Company, &row.Email,
			&row.Intent, &row.Urgency, &row.Tier, &row.Score, &row.Status, &row.Summary); err != nil {
			return EntityHistory{}, fmt.Errorf("scanning entity ticket: %w", err)
		}
		history.Tickets = append(history.Tickets, row)
	}
	return history, rows.Err()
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
		`SELECT cr.id, cr.entity_id, cr.created_at, e.name, e.company, e.email, cr.intent, cr.urgency,
		        cr.tier, cr.score, cr.status, cr.summary, cr.problem, cr.qualifiers,
		        COALESCE(cr.suggested_reply, ''), cr.enrich_status
		   FROM contact_requests cr JOIN entities e ON e.id = cr.entity_id
		  WHERE cr.id = $1`, ticketID)
	if err := row.Scan(&detail.Lead.ID, &detail.Lead.EntityID, &detail.Lead.SubmittedAt, &detail.Lead.Name,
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
