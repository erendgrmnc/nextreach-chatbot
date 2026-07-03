// Package scoring implements the deterministic lead scorer (plan §6).
// Deterministic and explainable by design: the same slots always produce the
// same score, and every point is traceable to a reason.
package scoring

import (
	"fmt"
	"strings"

	"nextreach/internal/lead"
)

// Tier labels shown to the sales team.
const (
	TierHot  = "Hot"
	TierWarm = "Warm"
	TierCold = "Cold"
	TierJunk = "Junk"
)

// Score weights per plan §6: Reachability 30 · Intent 25 · ICP-fit 20 ·
// Urgency 15 · Completeness 10.
const (
	reachabilityWorkEmailPoints = 30
	reachabilityFreeMailPoints  = 15

	icpCompanyKnownPoints   = 8
	icpSizeKnownPoints      = 6
	icpEcommerceHintPoints  = 6

	urgencyHighPoints   = 15
	urgencyMediumPoints = 8
	urgencyLowPoints    = 3

	completenessMaxPoints = 10

	hotThreshold  = 70
	warmThreshold = 45
)

var intentPoints = map[lead.Intent]int{
	lead.IntentPricing:     25,
	lead.IntentDemo:        25,
	lead.IntentIntegration: 20,
	lead.IntentPartnership: 15,
	lead.IntentSupport:     10,
	lead.IntentOther:       5,
}

// Result is the scored outcome with the reasons a rep can read.
type Result struct {
	Score   int      `json:"score"`
	Tier    string   `json:"tier"`
	Reasons []string `json:"reasons"`
}

// Score rates a completed slot state. A disposable email overrides everything
// to Junk (persisted but hidden from the default admin view).
func Score(slots lead.SlotState) Result {
	if lead.DisposableEmail(slots.Email) {
		return Result{Score: 0, Tier: TierJunk, Reasons: []string{"disposable email domain"}}
	}

	var total int
	var reasons []string
	addPoints := func(points int, reason string) {
		if points <= 0 {
			return
		}
		total += points
		reasons = append(reasons, fmt.Sprintf("+%d %s", points, reason))
	}

	if slots.Email != "" {
		if lead.FreeMailEmail(slots.Email) {
			addPoints(reachabilityFreeMailPoints, "free-mail address")
		} else {
			addPoints(reachabilityWorkEmailPoints, "work email")
		}
	}

	addPoints(intentPoints[lead.Intent(slots.Intent)], "intent: "+slots.Intent)

	// ICP fit: unknown contributes 0 - never guessed (plan §6).
	if slots.Company != "" {
		addPoints(icpCompanyKnownPoints, "company known")
	}
	if slots.CompanySize != "" {
		addPoints(icpSizeKnownPoints, "company size known")
	}
	if mentionsEcommerce(slots) {
		addPoints(icpEcommerceHintPoints, "e-commerce fit")
	}

	switch slots.Urgency {
	case lead.UrgencyHigh:
		addPoints(urgencyHighPoints, "high urgency")
	case lead.UrgencyMedium:
		addPoints(urgencyMediumPoints, "medium urgency")
	case lead.UrgencyLow:
		addPoints(urgencyLowPoints, "low urgency")
	}

	addPoints(completenessPoints(slots), "completeness")

	return Result{Score: total, Tier: tierFor(total), Reasons: reasons}
}

var ecommerceHints = []string{"e-commerce", "ecommerce", "shopify", "woocommerce", "store", "shop", "webshop"}

func mentionsEcommerce(slots lead.SlotState) bool {
	haystack := strings.ToLower(slots.Problem + " " + slots.Company)
	for _, hint := range ecommerceHints {
		if strings.Contains(haystack, hint) {
			return true
		}
	}
	return false
}

func completenessPoints(slots lead.SlotState) int {
	filled := 0
	for _, value := range []string{slots.Intent, slots.Problem, slots.Company, slots.CompanySize, slots.Urgency, slots.Name} {
		if value != "" {
			filled++
		}
	}
	const trackedSlots = 6
	return filled * completenessMaxPoints / trackedSlots
}

func tierFor(score int) string {
	switch {
	case score >= hotThreshold:
		return TierHot
	case score >= warmThreshold:
		return TierWarm
	default:
		return TierCold
	}
}
