package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
	"nextreach/internal/llm"
)

func TestTrimHistory(t *testing.T) {
	var long []llm.Message
	for index := 0; index < maxHistoryMessages+6; index++ {
		long = append(long, llm.Message{Role: llm.RoleUser, Content: "m"})
	}
	assert.Len(t, trimHistory(long), maxHistoryMessages)

	short := []llm.Message{{Role: llm.RoleUser, Content: "hi"}}
	assert.Len(t, trimHistory(short), 1, "short histories pass through untouched")

	// A window that starts on a tool result would orphan it - protocol error.
	orphaned := append([]llm.Message{{Role: llm.RoleTool, Content: "{}"}},
		trimHistory(long)[:maxHistoryMessages-1]...)
	trimmed := trimHistory(orphaned)
	assert.NotEqual(t, llm.RoleTool, trimmed[0].Role)
}

func TestTurnWasOffTopic(t *testing.T) {
	testCases := []struct {
		name     string
		turn     turnContext
		userText string
		want     bool
	}{
		{"model flagged it", turnContext{offTopic: true}, "2+2 kaç", true},
		{"unflagged junk caught by fallback", turnContext{}, "2+2 söyle", true},
		{"slot capture is engagement", turnContext{slotsApplied: true}, "tamam", false},
		{"kb lookup is engagement", turnContext{kbUsed: true}, "hmm", false},
		{"status check is engagement", turnContext{lookupUsed: true}, "any update on my request?", false},
		{"finalize turn is engagement", turnContext{ticketID: "t1"}, "evet", false},
		{"product keyword is engagement", turnContext{}, "peki fiyat ne kadar", false},
		{"short affirmative reply is engagement", turnContext{}, "Evet lütfen", false},
		{"short decline reply is engagement", turnContext{}, "Yok teşekkürler", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.turn.state = &lead.SlotState{}
			assert.Equal(t, testCase.want, turnWasOffTopic(&testCase.turn, testCase.userText))
		})
	}
}
