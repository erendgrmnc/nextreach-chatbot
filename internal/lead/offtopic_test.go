package lead

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Off-topic turns must not advance the email cap: begging a visitor who asked
// "2+2" three times for their work email is the bug this guards against.
func TestMustRequestEmail_IgnoresOffTopicTurns(t *testing.T) {
	testCases := []struct {
		name  string
		state SlotState
		want  bool
	}{
		{"three engaged turns spend the cap", SlotState{VisitorTurns: 3}, true},
		{"three off-topic turns do not", SlotState{VisitorTurns: 3, OffTopicTurns: 3}, false},
		{"mixed turns count only the engaged ones", SlotState{VisitorTurns: 4, OffTopicTurns: 2}, false},
		{"engaged turns past the cap despite noise", SlotState{VisitorTurns: 5, OffTopicTurns: 2}, true},
		{"captured email disables the cap", SlotState{VisitorTurns: 6, Email: "a@b.co"}, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, testCase.state.MustRequestEmail())
		})
	}
}

func TestOffTopicLockdown(t *testing.T) {
	assert.False(t, SlotState{OffTopicStreak: 2}.OffTopicLockdown(), "below the streak threshold")
	assert.True(t, SlotState{OffTopicStreak: 3}.OffTopicLockdown())
}

func TestMentionsProduct(t *testing.T) {
	testCases := []struct {
		name string
		text string
		want bool
	}{
		{"pricing keyword", "ok fine, how much does it cost?", true},
		{"turkish integration keyword", "peki entegrasyon nasıl çalışıyor", true},
		{"brand name", "tell me about NextReach", true},
		{"pure math spam", "2+2 kaç söyle", false},
		{"generic chatter", "tell me a joke", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, MentionsProduct(testCase.text))
		})
	}
}
