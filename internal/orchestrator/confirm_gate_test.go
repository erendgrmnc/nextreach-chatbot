package orchestrator

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

// A lead without the company is a "who is this?" ticket - the finalize gate
// demands one attempt at the company name, then yields (try, never force).
func TestExecuteFinalize_NudgesForCompanyExactlyOnce(t *testing.T) {
	orch := &Orchestrator{}
	state := &lead.SlotState{
		Intent:       string(lead.IntentDemo),
		Problem:      "wants a demo",
		Email:        "visitor@example.com",
		VisitorTurns: 3,
	}

	firstAttempt := orch.executeFinalize(context.Background(), &turnContext{state: state})
	assert.Contains(t, firstAttempt, `"finalized":false`)
	assert.Contains(t, firstAttempt, "company")
	assert.True(t, state.CompanyPrompted)

	// The visitor ignored the question - the second attempt must submit
	// rather than nag. (No store wired: reaching Finalize panics, which the
	// gate refusals would have prevented.)
	assert.Panics(t, func() {
		orch.executeFinalize(context.Background(), &turnContext{state: state})
	}, "second attempt should pass every gate and reach the store")
}

func TestExecuteFinalize_NoCompanyNudgeWhenDeclinedOrKnown(t *testing.T) {
	orch := &Orchestrator{}
	declined := &lead.SlotState{
		Intent:       string(lead.IntentDemo),
		Problem:      "wants a demo",
		Email:        "visitor@example.com",
		Declined:     map[string]bool{lead.SlotCompany: true},
		VisitorTurns: 3,
	}
	assert.Panics(t, func() {
		orch.executeFinalize(context.Background(), &turnContext{state: declined})
	}, "declined company must not be re-asked")

	known := &lead.SlotState{
		Intent:       string(lead.IntentDemo),
		Problem:      "wants a demo",
		Company:      "Acme",
		Email:        "visitor@example.com",
		VisitorTurns: 3,
	}
	assert.Panics(t, func() {
		orch.executeFinalize(context.Background(), &turnContext{state: known})
	}, "known company must not be asked again")
}

// Plan §3: finalize requires ENOUGH ∧ email ∧ visitor confirmation. Handing
// over the email is not the confirmation — a finalize on the same turn the
// email arrived must be refused so the model asks before submitting.
func TestExecuteFinalize_RefusesSameTurnEmailCapture(t *testing.T) {
	orch := &Orchestrator{}
	turn := &turnContext{state: &lead.SlotState{
		Intent:       string(lead.IntentDemo),
		Problem:      "wants a demo for their store",
		VisitorTurns: 2,
	}}

	updateArgs, err := json.Marshal(map[string]string{"email": "visitor@example.com"})
	assert.NoError(t, err)
	orch.executeUpdateLead(turn, updateArgs)

	result := orch.executeFinalize(context.Background(), turn)

	assert.Contains(t, result, `"finalized":false`)
	assert.Empty(t, turn.ticketID)
}
