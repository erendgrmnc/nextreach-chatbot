package llm

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectIntent(t *testing.T) {
	testCases := []struct {
		name string
		text string
		want string
	}{
		{"pricing keyword", "how much does the Growth plan cost?", "pricing"},
		{"integration keyword", "does it integrate with Shopify?", "integration"},
		{"support keyword", "I have a problem with my dashboard", "support"},
		{"no keyword", "hello there", ""},
		{"turkish pricing", "fiyatlar nedir?", "pricing"},
		{"broken integration is support, not a sales pitch", "our shopify integration is not working, can you fix it?", "support"},
		{"turkish outage is support", "nextreach entegrasyonumuz çalışmıyor, çözüp bize dönüş yapabilir misiniz", "support"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, detectIntent(testCase.text))
		})
	}
}

// Support turns end at the grounded contact-details answer — the mock must
// not append a qualifier question that pulls toward filing a sales lead.
func TestChat_SupportTurnAnswersWithoutFollowUpQuestion(t *testing.T) {
	const supportAnswer = "Support is available at support@nextreach.io."
	request := Request{Messages: []Message{
		{Role: RoleUser, Content: "our integration is not working, please fix it"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "search_kb"}}},
		{Role: RoleTool, ToolName: "search_kb", Content: `{"found":true,"content":"` + supportAnswer + `"}`},
		{Role: RoleTool, ToolName: "update_lead", Content: `{"missing":["email"],"enough":false}`},
	}}

	response, err := NewMock().Chat(context.Background(), request)

	require.NoError(t, err)
	assert.Equal(t, supportAnswer, response.Content)
}

// Enrichment requests must get strict JSON back so the keyless demo exercises
// the post-commit CRM-note pipeline end to end.
func TestChat_EnrichmentRequestReturnsStrictJSON(t *testing.T) {
	request := Request{
		System:   "You write internal CRM notes for the NextReach sales team.",
		Messages: []Message{{Role: RoleUser, Content: "Captured lead fields: {}\n\nTranscript:\nuser: hi"}},
	}

	response, err := NewMock().Chat(context.Background(), request)

	require.NoError(t, err)
	var note struct {
		Summary        string `json:"summary"`
		SuggestedReply string `json:"suggested_reply"`
	}
	require.NoError(t, json.Unmarshal([]byte(response.Content), &note))
	assert.NotEmpty(t, note.Summary)
	assert.NotEmpty(t, note.SuggestedReply)
}

// Handing over the email is not the confirmation (plan §3): the turn that
// captures it must end in a confirmation question, not a finalize call.
func TestChat_EmailCaptureAsksConfirmationInsteadOfFinalizing(t *testing.T) {
	request := Request{Messages: []Message{
		{Role: RoleUser, Content: "sure, my email is visitor@example.com"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "update_lead"}}},
		{Role: RoleTool, ToolName: "update_lead", Content: `{"applied":["email"],"missing":[],"enough":true}`},
	}}

	response, err := NewMock().Chat(context.Background(), request)

	require.NoError(t, err)
	assert.Empty(t, response.ToolCalls)
	assert.Equal(t, mockLocales["en"].confirm, response.Content)
}

func TestChat_AffirmativeAfterConfirmationFinalizes(t *testing.T) {
	request := Request{Messages: []Message{
		{Role: RoleUser, Content: "yes please send it"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c2", Name: "update_lead"}}},
		{Role: RoleTool, ToolName: "update_lead", Content: `{"applied":[],"missing":[],"enough":true}`},
	}}

	response, err := NewMock().Chat(context.Background(), request)

	require.NoError(t, err)
	require.Len(t, response.ToolCalls, 1)
	assert.Equal(t, "finalize_lead", response.ToolCalls[0].Name)
}

// Text matching several intents' keywords must resolve the same way every
// time — map-order iteration here once made dedup miss nondeterministically.
func TestDetectIntent_MultiKeywordTextIsDeterministic(t *testing.T) {
	const mixedIntentText = "one more pricing question - does the price include support?"
	for range 100 {
		assert.Equal(t, "pricing", detectIntent(mixedIntentText))
	}
}
