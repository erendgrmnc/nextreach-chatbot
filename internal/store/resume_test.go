package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

func TestShouldResume(t *testing.T) {
	now := time.Now()
	testCases := []struct {
		name         string
		intent       string
		lastActivity time.Time
		want         bool
	}{
		{"fresh lead conversation resumes", string(lead.IntentPricing), now.Add(-2 * time.Minute), true},
		{"conversation without intent yet resumes", "", now.Add(-2 * time.Minute), true},
		{"answered support conversation restarts", string(lead.IntentSupport), now.Add(-2 * time.Minute), false},
		{"idle conversation restarts", string(lead.IntentPricing), now.Add(-conversationIdleTimeout - time.Minute), false},
		{"conversation at the idle boundary resumes", string(lead.IntentDemo), now.Add(-conversationIdleTimeout), true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversation := Conversation{State: lead.SlotState{Intent: testCase.intent}}
			assert.Equal(t, testCase.want, shouldResume(conversation, testCase.lastActivity, now))
		})
	}
}
