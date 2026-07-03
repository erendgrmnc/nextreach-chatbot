package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"nextreach/internal/lead"
	"nextreach/internal/llm"
)

// enrichTimeout bounds the background enrichment call; the ticket is already
// committed, so slow is fine and failure is only a downgrade.
const enrichTimeout = 90 * time.Second

// enrichSystemPrompt turns the transcript into rep-facing CRM notes. The
// "internal CRM notes" phrase doubles as the mock adapter's marker.
const enrichSystemPrompt = `You write internal CRM notes for the NextReach sales team. NextReach sells analytics dashboards to mid-size e-commerce firms.

Given the captured lead fields and the chat transcript, reply with STRICT JSON only (no markdown fences, no commentary):
{"summary": "...", "suggested_reply": "..."}

- summary: 2-4 sentences for the sales rep: who the customer is, why they reached out, any relevant context or constraints from the conversation, and the concrete next step the rep should take. Write it in the same language as the conversation.
- suggested_reply: a short, warm email draft (3-6 sentences) the rep can send as-is, written in the visitor's language and referencing their specific situation. Sign it [REP NAME]. Never invent product facts that are not in the transcript.`

// enrichment is the JSON contract of the enrichment call.
type enrichment struct {
	Summary        string `json:"summary"`
	SuggestedReply string `json:"suggested_reply"`
}

// EnrichTicketAsync writes the LLM summary and suggested reply after the
// finalize transaction committed (plan §5.6): the tx is never held open
// across a network call, and failure degrades to enrich_status=needs_review -
// a lead with no AI note is still a lead.
func (o *Orchestrator) EnrichTicketAsync(ticketID, conversationID string, state lead.SlotState) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), enrichTimeout)
		defer cancel()

		if err := o.enrichTicket(ctx, ticketID, conversationID, state); err != nil {
			o.logger.Warn("ticket enrichment failed", "ticket", ticketID, "error", err)
			if markErr := o.store.MarkEnrichNeedsReview(ctx, ticketID); markErr != nil {
				o.logger.Error("marking enrich_status failed", "ticket", ticketID, "error", markErr)
			}
		}
	}()
}

func (o *Orchestrator) enrichTicket(ctx context.Context, ticketID, conversationID string, state lead.SlotState) error {
	// The transcript of the finalizing conversation; on a dedup attach this
	// refreshes the note with the latest conversation's context.
	history, err := o.store.History(ctx, conversationID)
	if err != nil {
		return fmt.Errorf("loading history for enrichment: %w", err)
	}

	stateJSON, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encoding lead state: %w", err)
	}

	request := llm.Request{
		System: buildEnrichPrompt(state.Language),
		Messages: []llm.Message{{
			Role:    llm.RoleUser,
			Content: "Captured lead fields: " + string(stateJSON) + "\n\nTranscript:\n" + renderTranscript(history),
		}},
	}
	response, err := o.provider.Chat(ctx, request)
	if err != nil {
		return fmt.Errorf("enrichment LLM call: %w", err)
	}

	note, err := parseEnrichment(response.Content)
	if err != nil {
		return err
	}
	return o.store.SaveEnrichment(ctx, ticketID, note.Summary, note.SuggestedReply)
}

func buildEnrichPrompt(language string) string {
	if language == lead.LanguageTurkish {
		// The exact phrase is the mock adapter's Turkish marker too.
		return enrichSystemPrompt + "\n\nThe conversation language is Turkish. Respond in Turkish (Türkçe)."
	}
	return enrichSystemPrompt
}

func renderTranscript(history []llm.Message) string {
	var lines []string
	for _, message := range history {
		if (message.Role == llm.RoleUser || message.Role == llm.RoleAssistant) && message.Content != "" {
			lines = append(lines, message.Role+": "+message.Content)
		}
	}
	return strings.Join(lines, "\n")
}

// parseEnrichment tolerates markdown fences and prose around the JSON object.
func parseEnrichment(content string) (enrichment, error) {
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start == -1 || end <= start {
		return enrichment{}, fmt.Errorf("no JSON object in enrichment response")
	}

	var note enrichment
	if err := json.Unmarshal([]byte(content[start:end+1]), &note); err != nil {
		return enrichment{}, fmt.Errorf("decoding enrichment response: %w", err)
	}
	if strings.TrimSpace(note.Summary) == "" {
		return enrichment{}, fmt.Errorf("enrichment response has an empty summary")
	}
	return note, nil
}
