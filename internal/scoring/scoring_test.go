package scoring

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"nextreach/internal/lead"
)

func TestScore_DisposableEmailIsJunk(t *testing.T) {
	result := Score(lead.SlotState{
		Email:  "someone@mailinator.com",
		Intent: string(lead.IntentPricing),
	})
	assert.Equal(t, TierJunk, result.Tier)
	assert.Equal(t, 0, result.Score)
}

func TestScore_FullyQualifiedWorkEmailLeadIsHot(t *testing.T) {
	result := Score(lead.SlotState{
		Email:       "cto@acme-commerce.com",
		Intent:      string(lead.IntentPricing),
		Problem:     "our Shopify store analytics are a mess",
		Company:     "Acme Commerce",
		CompanySize: "120",
		Urgency:     lead.UrgencyHigh,
		Name:        "Deniz",
	})
	// 30 work email + 25 pricing + 8 company + 6 size + 6 ecommerce + 15 urgency + 10 completeness
	assert.Equal(t, 100, result.Score)
	assert.Equal(t, TierHot, result.Tier)
	assert.NotEmpty(t, result.Reasons, "reps must always see why a lead is Hot")
}

func TestScore_FreeMailScoresLowerThanWorkEmail(t *testing.T) {
	base := lead.SlotState{Intent: string(lead.IntentDemo), Problem: "need dashboards"}

	workEmail := base
	workEmail.Email = "founder@company.io"
	freeMail := base
	freeMail.Email = "founder@gmail.com"

	assert.Greater(t, Score(workEmail).Score, Score(freeMail).Score)
}

func TestScore_UnknownICPFieldsContributeZero(t *testing.T) {
	// "unknown -> 0, never guessed" (plan §6)
	minimal := Score(lead.SlotState{Email: "a@b-corp.com", Intent: string(lead.IntentSupport)})
	withCompany := Score(lead.SlotState{Email: "a@b-corp.com", Intent: string(lead.IntentSupport), Company: "B Corp"})
	assert.Greater(t, withCompany.Score, minimal.Score)
}

func TestScore_TierThresholds(t *testing.T) {
	testCases := []struct {
		name  string
		slots lead.SlotState
		tier  string
	}{
		{
			name:  "cold: intent only, no contactability bonus",
			slots: lead.SlotState{Email: "x@gmail.com", Intent: string(lead.IntentOther)},
			tier:  TierCold,
		},
		{
			name: "cold: work email but low-value intent and nothing else",
			slots: lead.SlotState{
				Email:   "x@somecorp.com",
				Intent:  string(lead.IntentSupport),
				Problem: "billing question",
			},
			tier: TierCold, // 30 + 10 + 3 completeness = 43, just under Warm
		},
		{
			name: "warm: same lead once urgency is known",
			slots: lead.SlotState{
				Email:   "x@somecorp.com",
				Intent:  string(lead.IntentSupport),
				Problem: "billing question",
				Urgency: lead.UrgencyMedium,
			},
			tier: TierWarm, // 30 + 10 + 8 + 5 completeness = 53
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.tier, Score(testCase.slots).Tier)
		})
	}
}
