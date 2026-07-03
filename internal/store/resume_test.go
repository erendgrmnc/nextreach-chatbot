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
		state        lead.SlotState
		lastActivity time.Time
		want         bool
	}{
		{"fresh lead conversation resumes", lead.SlotState{Intent: string(lead.IntentPricing)}, now.Add(-2 * time.Minute), true},
		{"conversation without intent yet resumes", lead.SlotState{}, now.Add(-2 * time.Minute), true},
		{"answered support conversation restarts", lead.SlotState{Intent: string(lead.IntentSupport)}, now.Add(-2 * time.Minute), false},
		{"idle conversation restarts", lead.SlotState{Intent: string(lead.IntentPricing)}, now.Add(-conversationIdleTimeout - time.Minute), false},
		{"conversation at the idle boundary resumes", lead.SlotState{Intent: string(lead.IntentDemo)}, now.Add(-conversationIdleTimeout), true},
		{"locked-down conversation restarts", lead.SlotState{OffTopicStreak: 3}, now.Add(-time.Minute), false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversation := Conversation{State: testCase.state}
			assert.Equal(t, testCase.want, shouldResume(conversation, testCase.lastActivity, now))
		})
	}
}
