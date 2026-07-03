package orchestrator

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

// The PRD wants sales-actionable contact requests; support issues route to the
// support channel and must never become tickets, no matter what the LLM asks.
func TestExecuteFinalize_RefusesSupportIntent(t *testing.T) {
	orch := &Orchestrator{}
	turn := &turnContext{state: &lead.SlotState{
		Intent:       string(lead.IntentSupport),
		Problem:      "dashboard not loading",
		Email:        "customer@example.com",
		VisitorTurns: 2,
	}}

	result := orch.executeFinalize(context.Background(), turn)

	assert.Contains(t, result, `"finalized":false`)
	assert.Empty(t, turn.ticketID)
}

func TestBuildSystemPrompt_SupportConversationSkipsFinalizeNudge(t *testing.T) {
	supportState := lead.SlotState{
		Intent:       string(lead.IntentSupport),
		Problem:      "dashboard not loading",
		Email:        "customer@example.com",
		VisitorTurns: 2,
	}
	pricingState := supportState
	pricingState.Intent = string(lead.IntentPricing)

	assert.NotContains(t, buildSystemPrompt(supportState, false), finalizeNudge)
	assert.Contains(t, buildSystemPrompt(pricingState, false), finalizeNudge)
}
