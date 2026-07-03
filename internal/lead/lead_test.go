package lead

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMerge_CapturedValueIsNeverOverwritten(t *testing.T) {
	state := SlotState{Company: "Acme"}

	result := state.Merge(Update{Company: "Globex"})

	assert.Equal(t, "Acme", state.Company, "human-stated value must win over later extraction")
	assert.Contains(t, result.Rejected, SlotCompany)
}

func TestMerge_EmailCanBeCorrected(t *testing.T) {
	state := SlotState{Email: "typo@acme.com"}

	state.Merge(Update{Email: "real@acme.com"})

	assert.Equal(t, "real@acme.com", state.Email)
}

func TestMerge_InvalidEnumValuesAreRejected(t *testing.T) {
	var state SlotState

	result := state.Merge(Update{Intent: "buy-now", Urgency: "yesterday"})

	assert.Empty(t, state.Intent)
	assert.Empty(t, state.Urgency)
	assert.ElementsMatch(t, []string{SlotIntent, SlotUrgency}, result.Rejected)
}

func TestMerge_InvalidEmailIsRejected(t *testing.T) {
	var state SlotState

	result := state.Merge(Update{Email: "not-an-email"})

	assert.Empty(t, state.Email)
	assert.Contains(t, result.Rejected, SlotEmail)
}

func TestMerge_DeclinedSlotsAreRecordedAndLeaveMissing(t *testing.T) {
	var state SlotState

	result := state.Merge(Update{Declined: []string{SlotCompany}})

	assert.True(t, state.Declined[SlotCompany])
	assert.NotContains(t, result.Missing, SlotCompany, "declined slots are never re-asked")
}

func TestEnough_RequiresIntentAndSubstanceAndATurn(t *testing.T) {
	testCases := []struct {
		name   string
		state  SlotState
		enough bool
	}{
		{"empty state", SlotState{}, false},
		{"intent alone is not enough", SlotState{Intent: "pricing", VisitorTurns: 2}, false},
		{"intent + problem + turn", SlotState{Intent: "pricing", Problem: "messy analytics", VisitorTurns: 1}, true},
		{"intent + qualifier + turn", SlotState{Intent: "demo", Company: "Acme", VisitorTurns: 1}, true},
		{"intent + decline counts as substance", SlotState{Intent: "demo", Declined: map[string]bool{SlotProblem: true}, VisitorTurns: 1}, true},
		{"substance without a full turn", SlotState{Intent: "demo", Problem: "x", VisitorTurns: 0}, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.enough, testCase.state.Enough())
		})
	}
}

func TestHardStop_AtMaxVisitorTurns(t *testing.T) {
	assert.False(t, (&SlotState{VisitorTurns: MaxVisitorTurns - 1}).HardStop())
	assert.True(t, (&SlotState{VisitorTurns: MaxVisitorTurns}).HardStop())
}

func TestMustRequestEmail_AfterCapWithoutEmail(t *testing.T) {
	assert.False(t, (&SlotState{VisitorTurns: PreEmailQuestionCap - 1}).MustRequestEmail())
	assert.True(t, (&SlotState{VisitorTurns: PreEmailQuestionCap}).MustRequestEmail())
	assert.False(t, (&SlotState{VisitorTurns: PreEmailQuestionCap, Email: "a@b.co"}).MustRequestEmail(),
		"cap only applies while email is missing")
}

func TestNormalizeLanguage(t *testing.T) {
	assert.Equal(t, LanguageTurkish, NormalizeLanguage("tr"))
	assert.Equal(t, LanguageEnglish, NormalizeLanguage("en"))
	assert.Equal(t, LanguageEnglish, NormalizeLanguage(""), "default is English")
	assert.Equal(t, LanguageEnglish, NormalizeLanguage("de"), "unsupported languages fall back to English")
}

func TestEmailClassification(t *testing.T) {
	assert.True(t, ValidEmail("cto@acme.com"))
	assert.False(t, ValidEmail("nope"))
	assert.True(t, DisposableEmail("x@yopmail.com"))
	assert.False(t, DisposableEmail("x@acme.com"))
	assert.True(t, FreeMailEmail("x@gmail.com"))
	assert.False(t, FreeMailEmail("x@acme.com"))
}
