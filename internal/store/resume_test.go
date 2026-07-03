package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

func TestShouldResume(t *testing.T) {
	now := time.Now()
	created := now.Add(-10 * time.Minute)
	testCases := []struct {
		name         string
		state        lead.SlotState
		lastActivity time.Time
		want         bool
	}{
		{"fresh lead conversation resumes", lead.SlotState{Intent: string(lead.IntentPricing)}, now.Add(-2 * time.Minute), true},
		{"answered support conversation restarts", lead.SlotState{Intent: string(lead.IntentSupport)}, now.Add(-2 * time.Minute), false},
		{"idle conversation restarts", lead.SlotState{Intent: string(lead.IntentPricing)}, now.Add(-conversationIdleTimeout - time.Minute), false},
		{"conversation at the idle boundary resumes", lead.SlotState{Intent: string(lead.IntentDemo)}, now.Add(-conversationIdleTimeout), true},
		{"locked-down conversation restarts", lead.SlotState{OffTopicStreak: 3}, now.Add(-time.Minute), false},
		{"concluded conversation restarts", lead.SlotState{Intent: string(lead.IntentDemo), Concluded: true}, now.Add(-time.Minute), false},
		{"used conversation that captured nothing restarts", lead.SlotState{}, now.Add(-2 * time.Minute), false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversation := Conversation{State: testCase.state}
			assert.Equal(t, testCase.want, shouldResume(conversation, created, testCase.lastActivity, now))
		})
	}
}

// A brand-new conversation (no messages yet: lastActivity == createdAt) has
// no capture either, but must resume - restarting it would churn empty rows.
func TestShouldResume_FreshEmptyConversationResumes(t *testing.T) {
	now := time.Now()
	created := now.Add(-time.Minute)
	assert.True(t, shouldResume(Conversation{State: lead.SlotState{}}, created, created, now))
}
