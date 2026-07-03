package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUngroundedPriceClaim(t *testing.T) {
	testCases := []struct {
		name    string
		reply   string
		kbUsed  bool
		blocked bool
	}{
		{"dollar amount without KB", "The Growth plan is $299 per month.", false, true},
		{"currency code without KB", "It costs 299 USD.", false, true},
		{"per-month shorthand without KB", "Roughly 300/mo for your size.", false, true},
		{"percentage without KB", "Annual billing saves 20%.", false, true},
		{"same claim grounded by KB", "The Growth plan is $299 per month.", true, false},
		{"plain answer without numbers", "We integrate natively with Shopify.", false, false},
		{"numbers that are not prices", "You mentioned 5 stores - that fits the Growth plan.", false, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.blocked, UngroundedPriceClaim(testCase.reply, testCase.kbUsed))
		})
	}
}
