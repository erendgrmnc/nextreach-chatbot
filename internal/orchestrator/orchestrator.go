// Package orchestrator runs the LLM tool loop with Go holding authority over
// state transitions: slot merges, the ENOUGH rule, grounding guardrails and
// finalize authorization (plan §5).
package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"nextreach/internal/lead"
	"nextreach/internal/llm"
	"nextreach/internal/store"
)

const (
	// maxToolIterations caps tool rounds per visitor turn (plan §5 guardrails).
	maxToolIterations = 3
	// textChunkRunes sizes SSE text deltas; token-level streaming is a P3 upgrade.
	textChunkRunes = 40
	// summaryMaxRunes bounds the deterministic P1 ticket summary.
	summaryMaxRunes = 140
	// maxVisitorTurns hard-caps one conversation's LLM spend: history is
	// replayed every turn, so an endless thread grows quadratically.
	maxVisitorTurns = 40
	// maxHistoryMessages bounds the history replayed to the LLM per call.
	// Slot state carries the durable facts, so older small talk is dead
	// weight - and on free tiers a long history alone can exceed the
	// tokens-per-minute budget in a single turn.
	maxHistoryMessages = 24
)

// Emitter receives SSE events as the turn progresses (plan §3 SSE contract).
type Emitter func(event string, payload any)

// TurnResult is what a completed visitor turn produced.
type TurnResult struct {
	ConversationStatus string
	TicketID           string
}

// Orchestrator wires the provider, the store and the loop rules together.
type Orchestrator struct {
	provider llm.Provider
	store    *store.Store
	logger   *slog.Logger
}

// New builds an orchestrator.
func New(provider llm.Provider, storage *store.Store, logger *slog.Logger) *Orchestrator {
	return &Orchestrator{provider: provider, store: storage, logger: logger}
}

// HandleMessage processes one visitor message: persist it, run the tool loop,
// stream the reply, persist state, and report the outcome. language is the
// widget's UI language for this turn ("en" | "tr").
func (o *Orchestrator) HandleMessage(ctx context.Context, conversation store.Conversation, userText, language string, emit Emitter) (TurnResult, error) {
	state := conversation.State
	state.Language = lead.NormalizeLanguage(language)
	state.VisitorTurns++

	userMessage := llm.Message{Role: llm.RoleUser, Content: userText}
	if err := o.store.AppendMessage(ctx, conversation.ID, userMessage); err != nil {
		return TurnResult{}, err
	}

	if state.VisitorTurns > maxVisitorTurns {
		turn := &turnContext{conversation: conversation, state: &state}
		if err := o.emitFinalText(ctx, turn, handoffReplyFor(state.Language), emit); err != nil {
			return TurnResult{}, err
		}
		if err := o.store.SaveState(ctx, conversation.ID, state); err != nil {
			return TurnResult{}, err
		}
		return TurnResult{ConversationStatus: store.ConversationActive}, nil
	}

	// Off-topic lockdown: after a streak of unrelated turns the LLM stops
	// being called at all (spend guard); a product keyword re-opens the door.
	if state.OffTopicLockdown() && !lead.MentionsProduct(userText) {
		turn := &turnContext{conversation: conversation, state: &state}
		if err := o.emitFinalText(ctx, turn, offTopicReplyFor(state.Language), emit); err != nil {
			return TurnResult{}, err
		}
		if err := o.store.SaveState(ctx, conversation.ID, state); err != nil {
			return TurnResult{}, err
		}
		return TurnResult{ConversationStatus: store.ConversationActive}, nil
	}

	history, err := o.store.History(ctx, conversation.ID)
	if err != nil {
		return TurnResult{}, err
	}

	emailDeclinedBefore := state.Declined[lead.SlotEmail]
	turn := &turnContext{conversation: conversation, state: &state}
	// The widget's returning-visitor greeting is client-rendered; on the
	// opening turn the model must be told what the visitor is replying to,
	// and the slots the server already knows must be pre-filled so an
	// identified visitor is never asked for their own email again.
	if state.VisitorTurns == 1 {
		if entityID, identified := o.resolveVisitorEntity(ctx, turn); identified {
			turn.returningOpenRequest = o.entityHasOpenRequest(ctx, entityID)
			o.hydrateStateFromEntity(ctx, &state, entityID)
		}
	}
	if err := o.runToolLoop(ctx, turn, trimHistory(history), emit); err != nil {
		return TurnResult{}, err
	}

	if turnWasOffTopic(turn, userText) {
		state.OffTopicTurns++
		state.OffTopicStreak++
		if state.OffTopicLockdown() {
			o.store.RecordEvent(ctx, conversation.SessionID, store.EventOffTopicLockdown)
		}
	} else {
		state.OffTopicStreak = 0
	}
	if state.VisitorTurns == 1 {
		o.store.RecordEvent(ctx, conversation.SessionID, store.EventConversationEngaged)
	}
	if turn.emailCapturedThisTurn {
		o.store.RecordEvent(ctx, conversation.SessionID, store.EventEmailCaptured)
	}
	if !emailDeclinedBefore && state.Declined[lead.SlotEmail] {
		o.store.RecordEvent(ctx, conversation.SessionID, store.EventEmailDeclined)
	}

	if err := o.store.SaveState(ctx, conversation.ID, state); err != nil {
		return TurnResult{}, err
	}

	result := TurnResult{ConversationStatus: store.ConversationActive}
	if turn.ticketID != "" {
		result.ConversationStatus = store.ConversationFinalized
		result.TicketID = turn.ticketID
	}
	return result, nil
}

// turnContext carries per-turn loop state.
type turnContext struct {
	conversation store.Conversation
	state        *lead.SlotState
	kbUsed       bool
	// emailCapturedThisTurn blocks finalize until the visitor confirms on a
	// later turn — handing over the email is not the confirmation (plan §3).
	emailCapturedThisTurn bool
	// offTopic is set when the model flags this turn as unrelated to
	// NextReach via update_lead.
	offTopic bool
	// slotsApplied is set when any update_lead merge landed a value this turn.
	slotsApplied bool
	// lookupUsed is set when get_my_tickets ran - a status check is
	// engagement, not an off-topic turn.
	lookupUsed bool
	// returningOpenRequest marks an identified visitor answering the
	// widget's "welcome back" greeting on their opening turn.
	returningOpenRequest bool
	ticketID             string
}

// turnWasOffTopic combines the model's flag with a deterministic fallback:
// a turn that landed no slots, touched no KB, produced no ticket and never
// mentioned the product is junk even if the model forgot to flag it.
func turnWasOffTopic(turn *turnContext, userText string) bool {
	if turn.offTopic {
		return true
	}
	return !turn.slotsApplied && !turn.kbUsed && !turn.lookupUsed &&
		turn.ticketID == "" && !lead.MentionsProduct(userText) &&
		!lead.IsConversationalReply(userText)
}

func (o *Orchestrator) runToolLoop(ctx context.Context, turn *turnContext, history []llm.Message, emit Emitter) error {
	request := llm.Request{
		System:   buildSystemPrompt(*turn.state, turn.returningOpenRequest),
		Messages: history,
		Tools:    toolDefinitions(),
	}

	for iteration := 0; iteration <= maxToolIterations; iteration++ {
		response, err := o.provider.Chat(ctx, request)
		if err != nil {
			if turn.ticketID != "" {
				// The ticket already committed - close the turn with the
				// deterministic confirmation instead of erroring it away.
				o.logger.Warn("LLM failed after finalize; using scripted confirmation", "error", err, "ticket", turn.ticketID)
				return o.emitFinalText(ctx, turn, finalizedReplyFor(turn.state.Language), emit)
			}
			return fmt.Errorf("LLM call failed: %w", err)
		}

		if len(response.ToolCalls) == 0 {
			return o.emitFinalText(ctx, turn, response.Content, emit)
		}
		if iteration == maxToolIterations {
			// The model kept requesting tools past the cap - abstain safely.
			return o.emitFinalText(ctx, turn, handoffReplyFor(turn.state.Language), emit)
		}

		assistantCall := llm.Message{Role: llm.RoleAssistant, ToolCalls: response.ToolCalls}
		if err := o.store.AppendMessage(ctx, turn.conversation.ID, assistantCall); err != nil {
			return err
		}
		request.Messages = append(request.Messages, assistantCall)

		for _, call := range response.ToolCalls {
			emit("tool", map[string]string{"name": call.Name, "status": "start"})
			resultContent := o.executeTool(ctx, turn, call)
			emit("tool", map[string]string{"name": call.Name, "status": "done"})

			toolResult := llm.Message{
				Role:       llm.RoleTool,
				Content:    resultContent,
				ToolCallID: call.ID,
				ToolName:   call.Name,
			}
			if err := o.store.AppendMessage(ctx, turn.conversation.ID, toolResult); err != nil {
				return err
			}
			request.Messages = append(request.Messages, toolResult)
		}
		// State may have changed (email captured, cap spent) - rebuild the prompt.
		request.System = buildSystemPrompt(*turn.state, turn.returningOpenRequest)
	}
	return nil
}

// trimHistory keeps the newest maxHistoryMessages, then drops leading tool
// results whose assistant tool-call message fell outside the window - an
// orphan tool message is a protocol violation OpenAI-compatible APIs reject.
func trimHistory(history []llm.Message) []llm.Message {
	if len(history) > maxHistoryMessages {
		history = history[len(history)-maxHistoryMessages:]
	}
	for len(history) > 0 && history[0].Role == llm.RoleTool {
		history = history[1:]
	}
	return history
}

// executeTool dispatches one tool call; malformed arguments degrade to an
// error result the model can recover from, never a crash.
func (o *Orchestrator) executeTool(ctx context.Context, turn *turnContext, call llm.ToolCall) string {
	switch call.Name {
	case "update_lead":
		return o.executeUpdateLead(turn, call.Args)
	case "search_kb":
		return o.executeSearchKB(ctx, turn, call.Args)
	case "get_my_tickets":
		return o.executeGetMyTickets(ctx, turn)
	case "finalize_lead":
		return o.executeFinalize(ctx, turn)
	default:
		return toolError("unknown tool")
	}
}

func (o *Orchestrator) executeUpdateLead(turn *turnContext, args json.RawMessage) string {
	var update lead.Update
	if err := json.Unmarshal(args, &update); err != nil {
		return toolError("invalid update_lead arguments")
	}
	if update.OffTopic {
		turn.offTopic = true
	}
	// A goodbye while a complete, consented request sits unsubmitted is the
	// model misreading "nothing to add" as leaving - the lead outranks the
	// farewell. Refuse the conclusion and demand the finalize instead.
	if update.ConversationOver && turn.ticketID == "" &&
		turn.state.Email != "" && turn.state.Enough() &&
		turn.state.Intent != string(lead.IntentSupport) {
		update.ConversationOver = false
		mergeResult := turn.state.Merge(update)
		encoded, _ := json.Marshal(map[string]any{
			"applied": mergeResult.Applied, "rejected": mergeResult.Rejected,
			"missing": mergeResult.Missing, "enough": mergeResult.Enough,
			"note": "REFUSED conversation_over: the visitor has a complete, unsubmitted request. Their 'nothing to add' answers YOUR submit question - call finalize_lead NOW, then say goodbye.",
		})
		return string(encoded)
	}
	mergeResult := turn.state.Merge(update)
	if len(mergeResult.Applied) > 0 {
		turn.slotsApplied = true
	}
	for _, slot := range mergeResult.Applied {
		if slot == lead.SlotEmail {
			turn.emailCapturedThisTurn = true
		}
	}
	encoded, err := json.Marshal(mergeResult)
	if err != nil {
		return toolError("failed to encode merge result")
	}
	return string(encoded)
}

func (o *Orchestrator) executeSearchKB(ctx context.Context, turn *turnContext, args json.RawMessage) string {
	var query struct {
		Intent string `json:"intent"`
		Query  string `json:"query"`
	}
	if err := json.Unmarshal(args, &query); err != nil || !lead.ValidIntent(query.Intent) {
		return toolError("invalid search_kb arguments")
	}

	turn.kbUsed = true
	// Curated template first (deterministic per-intent answer), then
	// full-text retrieval for the specific question (plan §5.3). "content"
	// stays the primary answer for provider compatibility.
	template, _, err := o.store.TemplateAnswer(ctx, query.Intent, turn.state.Language)
	if err != nil {
		o.logger.Error("template lookup failed", "error", err)
		return toolError("lookup failed")
	}

	var documents []store.KBDocument
	if query.Query != "" {
		if documents, err = o.store.SearchKB(ctx, query.Query, turn.state.Language); err != nil {
			o.logger.Error("kb search failed", "error", err)
			documents = nil // template alone can still ground the answer
		}
	}

	content := template
	if content == "" && len(documents) > 0 {
		content = documents[0].Content
	}
	result := map[string]any{
		"found":     content != "",
		"content":   content,
		"documents": documents,
	}
	encoded, _ := json.Marshal(result)
	return string(encoded)
}

// executeGetMyTickets answers "any update on my request?" with coarse status
// only. Identity is resolved server-side - the bound conversation or session
// entity first, then the email captured this conversation - never from a tool
// parameter, so cross-entity probing is structurally impossible (plan §5.3).
func (o *Orchestrator) executeGetMyTickets(ctx context.Context, turn *turnContext) string {
	turn.lookupUsed = true

	entityID, identified := o.resolveVisitorEntity(ctx, turn)
	if !identified {
		encoded, _ := json.Marshal(map[string]any{
			"identified": false,
			"hint":       "ask which work email they used for the request, record it via update_lead, then call get_my_tickets again",
		})
		return string(encoded)
	}

	tickets, err := o.store.CoarseTicketsForEntity(ctx, entityID)
	if err != nil {
		o.logger.Error("coarse ticket lookup failed", "error", err)
		return toolError("lookup failed")
	}
	encoded, _ := json.Marshal(map[string]any{"identified": true, "tickets": tickets})
	return string(encoded)
}

// entityHasOpenRequest reports whether the identified visitor has an
// unfinished request.
func (o *Orchestrator) entityHasOpenRequest(ctx context.Context, entityID string) bool {
	tickets, err := o.store.CoarseTicketsForEntity(ctx, entityID)
	if err != nil {
		o.logger.Error("open request lookup failed", "error", err)
		return false
	}
	for _, ticket := range tickets {
		if ticket.Status != "closed" {
			return true
		}
	}
	return false
}

// hydrateStateFromEntity pre-fills identity slots the server already knows,
// so a returning visitor is never re-asked for them. Values captured in the
// conversation always win over the stored ones.
func (o *Orchestrator) hydrateStateFromEntity(ctx context.Context, state *lead.SlotState, entityID string) {
	entity, err := o.store.EntityByID(ctx, entityID)
	if err != nil {
		o.logger.Error("entity hydration failed", "error", err)
		return
	}
	if state.Email == "" {
		state.Prefill(lead.SlotEmail, entity.Email) // stale once a new company is stated
	}
	if state.Name == "" {
		state.Prefill(lead.SlotName, entity.Name)
	}
	if state.Company == "" {
		state.Prefill(lead.SlotCompany, entity.Company)
	}
	if state.CompanySize == "" {
		state.Prefill(lead.SlotCompanySize, entity.CompanySize)
	}
}

func (o *Orchestrator) resolveVisitorEntity(ctx context.Context, turn *turnContext) (string, bool) {
	// The email stated in THIS conversation is the most current identity
	// claim - a returning visitor may be writing for a different company
	// than the one bound to their browser session.
	if lead.ValidEmail(turn.state.Email) {
		if entityID, exists, err := o.store.EntityIDByEmail(ctx, turn.state.Email); err == nil && exists {
			return entityID, true
		}
	}
	if turn.conversation.EntityID != nil {
		return *turn.conversation.EntityID, true
	}
	if entityID, bound, err := o.store.EntityIDForSession(ctx, turn.conversation.SessionID); err == nil && bound {
		return entityID, true
	}
	return "", false
}

// executeFinalize is where Go authority gates the LLM's finalize request:
// ENOUGH and a captured email are verified server-side before anything commits.
func (o *Orchestrator) executeFinalize(ctx context.Context, turn *turnContext) string {
	state := turn.state
	// PRD alignment: the chat produces sales-actionable contact requests;
	// support issues belong to the support channel and are never filed here.
	if state.Intent == string(lead.IntentSupport) {
		return finalizeRefusal("support issues are never filed from this chat - share the support contact details (search_kb intent \"support\") and direct the visitor there instead")
	}
	if state.Email == "" {
		return finalizeRefusal("work email is not captured yet")
	}
	if turn.emailCapturedThisTurn {
		return finalizeRefusal("the email was captured just now - before submitting, briefly recap and ask whether the visitor wants to add anything; call finalize_lead only after they confirm")
	}
	// One attempt at the company name before submitting - sales' top complaint
	// is "who is this?" leads. Asked once; a decline or ignore is respected.
	if state.Company == "" && !state.Declined[lead.SlotCompany] && !state.CompanyPrompted {
		state.CompanyPrompted = true
		return finalizeRefusal("ask which company the visitor is with (one short question) before submitting; if they decline or ignore it, call finalize_lead again and it will go through")
	}
	if !state.Enough() && !state.HardStop() {
		return finalizeRefusal("not enough lead information yet: missing " + strings.Join(state.MissingSlots(), ", "))
	}

	summary := buildSummary(state)
	finalizeResult, err := o.store.Finalize(ctx, turn.conversation, *state, summary)
	if err != nil {
		o.logger.Error("finalize failed", "error", err)
		return finalizeRefusal("internal error while submitting; apologize and offer to retry")
	}

	turn.ticketID = finalizeResult.TicketID
	o.EnrichTicketAsync(finalizeResult.TicketID, turn.conversation.ID, *state)
	encoded, _ := json.Marshal(map[string]any{
		"finalized": true,
		"ticket_id": finalizeResult.TicketID,
		"attached_to_existing": finalizeResult.Attached,
	})
	return string(encoded)
}

// emitFinalText applies the grounding guard, streams the reply in chunks and
// persists the assistant message.
func (o *Orchestrator) emitFinalText(ctx context.Context, turn *turnContext, text string, emit Emitter) error {
	if UngroundedPriceClaim(text, turn.kbUsed) {
		o.logger.Warn("blocked ungrounded price claim", "conversation", turn.conversation.ID)
		text = handoffReplyFor(turn.state.Language)
	}
	if text == "" {
		text = clarifyReplyFor(turn.state.Language)
	}

	for _, chunk := range chunkText(text, textChunkRunes) {
		emit("text", map[string]string{"delta": chunk})
	}
	return o.store.AppendMessage(ctx, turn.conversation.ID, llm.Message{Role: llm.RoleAssistant, Content: text})
}

// BuildSummary exposes the deterministic P1 summary for the fallback form path.
func BuildSummary(state lead.SlotState) string { return buildSummary(&state) }

func buildSummary(state *lead.SlotState) string {
	source := state.Problem
	if source == "" {
		source = "Contact request (" + state.Intent + ")"
	}
	return truncateRunes(source, summaryMaxRunes)
}

func truncateRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit-1]) + "…"
}

func chunkText(text string, chunkSize int) []string {
	runes := []rune(text)
	var chunks []string
	for start := 0; start < len(runes); start += chunkSize {
		end := min(start+chunkSize, len(runes))
		chunks = append(chunks, string(runes[start:end]))
	}
	return chunks
}

func toolError(message string) string {
	encoded, _ := json.Marshal(map[string]string{"error": message})
	return string(encoded)
}

func finalizeRefusal(reason string) string {
	encoded, _ := json.Marshal(map[string]any{"finalized": false, "reason": reason})
	return string(encoded)
}
