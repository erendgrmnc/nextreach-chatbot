package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDedupMatch_AttachesSameIntentOpenTicketInsideWindow(t *testing.T) {
	now := time.Now()
	candidates := []OpenTicket{
		{ID: "ticket-1", Intent: "pricing", Status: TicketNew, CreatedAt: now.Add(-24 * time.Hour)},
	}

	match, found := DedupMatch(candidates, "pricing", now)

	assert.True(t, found)
	assert.Equal(t, "ticket-1", match.ID)
}

func TestDedupMatch_DifferentIntentCreatesNewTicket(t *testing.T) {
	now := time.Now()
	candidates := []OpenTicket{
		{ID: "ticket-1", Intent: "support", Status: TicketNew, CreatedAt: now.Add(-time.Hour)},
	}

	_, found := DedupMatch(candidates, "pricing", now)

	assert.False(t, found)
}

func TestDedupMatch_ClosedTicketNeverAbsorbsNewRequests(t *testing.T) {
	now := time.Now()
	candidates := []OpenTicket{
		{ID: "ticket-1", Intent: "pricing", Status: TicketClosed, CreatedAt: now.Add(-time.Hour)},
	}

	_, found := DedupMatch(candidates, "pricing", now)

	assert.False(t, found)
}

func TestDedupMatch_OutsideWindowCreatesNewTicket(t *testing.T) {
	now := time.Now()
	candidates := []OpenTicket{
		{ID: "ticket-1", Intent: "pricing", Status: TicketNew, CreatedAt: now.Add(-DedupWindow - time.Hour)},
	}

	_, found := DedupMatch(candidates, "pricing", now)

	assert.False(t, found)
}

func TestDedupMatch_PicksFirstEligibleAmongMany(t *testing.T) {
	now := time.Now()
	candidates := []OpenTicket{
		{ID: "closed", Intent: "pricing", Status: TicketClosed, CreatedAt: now},
		{ID: "wrong-intent", Intent: "demo", Status: TicketNew, CreatedAt: now},
		{ID: "eligible", Intent: "pricing", Status: TicketInReview, CreatedAt: now.Add(-time.Hour)},
	}

	match, found := DedupMatch(candidates, "pricing", now)

	assert.True(t, found)
	assert.Equal(t, "eligible", match.ID)
}
