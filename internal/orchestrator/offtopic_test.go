package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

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
		{"finalize turn is engagement", turnContext{ticketID: "t1"}, "evet", false},
		{"product keyword is engagement", turnContext{}, "peki fiyat ne kadar", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.turn.state = &lead.SlotState{}
			assert.Equal(t, testCase.want, turnWasOffTopic(&testCase.turn, testCase.userText))
		})
	}
}
