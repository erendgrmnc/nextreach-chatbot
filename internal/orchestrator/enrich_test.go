package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseEnrichment(t *testing.T) {
	testCases := []struct {
		name    string
		content string
		want    enrichment
		wantErr bool
	}{
		{
			name:    "plain json",
			content: `{"summary": "Wants a demo.", "suggested_reply": "Hi!"}`,
			want:    enrichment{Summary: "Wants a demo.", SuggestedReply: "Hi!"},
		},
		{
			name:    "json wrapped in markdown fences",
			content: "```json\n{\"summary\": \"Wants a demo.\", \"suggested_reply\": \"Hi!\"}\n```",
			want:    enrichment{Summary: "Wants a demo.", SuggestedReply: "Hi!"},
		},
		{
			name:    "json with surrounding prose",
			content: "Here are the notes: {\"summary\": \"Wants a demo.\", \"suggested_reply\": \"Hi!\"} Hope this helps.",
			want:    enrichment{Summary: "Wants a demo.", SuggestedReply: "Hi!"},
		},
		{name: "no json at all", content: "sorry, cannot help", wantErr: true},
		{name: "empty summary is rejected", content: `{"summary": " ", "suggested_reply": "Hi!"}`, wantErr: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			note, err := parseEnrichment(testCase.content)
			if testCase.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.want, note)
		})
	}
}
