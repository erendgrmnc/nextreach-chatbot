package orchestrator

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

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
