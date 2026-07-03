//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nextreach/internal/lead"
)

// kbLabeledQuery is one labeled retrieval case (plan §9: the abstention
// threshold is pinned against a labeled set checked into the repo).
type kbLabeledQuery struct {
	query    string
	language string
}

// shouldAnswerQueries must return at least one KB document. Paraphrases are
// deliberately included - none of these are verbatim document titles.
var shouldAnswerQueries = []kbLabeledQuery{
	{"how quickly can I get up and running", lead.LanguageEnglish},
	{"do you integrate with my webshop", lead.LanguageEnglish},
	{"can I stop paying whenever I want", lead.LanguageEnglish},
	{"is my card required for the trial", lead.LanguageEnglish},
	{"how much does nextreach cost per month", lead.LanguageEnglish},
	{"where do you keep my data", lead.LanguageEnglish},
	{"verilerim güvende mi", lead.LanguageTurkish},
	{"kurulum ne kadar sürüyor", lead.LanguageTurkish},
	{"yıllık ödemede indirim var mı", lead.LanguageTurkish},
	{"gdpr uyumlu musunuz", lead.LanguageTurkish},
}

// shouldAbstainQueries must return no documents: an empty result is the
// abstain signal that keeps the bot from fabricating answers (plan §5.3).
var shouldAbstainQueries = []kbLabeledQuery{
	{"what is the weather in london", lead.LanguageEnglish},
	{"best pizza recipe", lead.LanguageEnglish},
	{"who won the world cup", lead.LanguageEnglish},
	{"tell me a joke", lead.LanguageEnglish},
	{"translate hello to french", lead.LanguageEnglish},
	{"write me a poem about cats", lead.LanguageEnglish},
	{"what time is it in tokyo", lead.LanguageEnglish},
	{"2+2 kaç eder", lead.LanguageTurkish},
	{"bugün hava nasıl", lead.LanguageTurkish},
	{"en iyi kebap tarifi", lead.LanguageTurkish},
}

// TestKBSearchLabeledSet pins store.SearchKB's ranking + abstention behavior
// (kbRankThreshold / kbTrigramThreshold in internal/store/kb.go) against the
// labeled set: paraphrased product questions must ground, off-domain
// questions must abstain.
func TestKBSearchLabeledSet(t *testing.T) {
	ctx := context.Background()

	for _, labeled := range shouldAnswerQueries {
		t.Run("answers/"+labeled.language+"/"+labeled.query, func(t *testing.T) {
			documents, err := testStore.SearchKB(ctx, labeled.query, labeled.language)
			require.NoError(t, err)
			assert.NotEmpty(t, documents, "expected the KB to ground %q (%s)", labeled.query, labeled.language)
		})
	}

	for _, labeled := range shouldAbstainQueries {
		t.Run("abstains/"+labeled.language+"/"+labeled.query, func(t *testing.T) {
			documents, err := testStore.SearchKB(ctx, labeled.query, labeled.language)
			require.NoError(t, err)
			assert.Empty(t, documents, "expected the KB to abstain on %q (%s)", labeled.query, labeled.language)
		})
	}
}
