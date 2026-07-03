//go:build integration

package integration

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nextreach/internal/lead"
	"nextreach/internal/store"
)

const testIPHash = "integration-test-ip-hash"

// TestFinalizeDedupRace drives two concurrent finalizes for the same visitor
// (same email, same intent) from separate sessions and asserts the FOR UPDATE
// + entity-upsert serialization converges them onto exactly one ticket
// (plan §5.6: attach-or-create must stay race-safe).
func TestFinalizeDedupRace(t *testing.T) {
	resetMutableTables(t)
	ctx := context.Background()

	const (
		racingFinalizers = 2
		sharedEmail      = "race@acme-corp.com"
	)
	slots := lead.SlotState{
		Intent:  string(lead.IntentPricing),
		Problem: "we need funnel analytics across two storefronts",
		Email:   sharedEmail,
	}

	conversations := make([]store.Conversation, racingFinalizers)
	for index := range conversations {
		_, conversation, err := testStore.CreateSession(ctx, testIPHash)
		require.NoError(t, err, "creating session %d", index)
		conversations[index] = conversation
	}

	var (
		waitGroup sync.WaitGroup
		barrier   = make(chan struct{})
		results   = make([]store.FinalizeResult, racingFinalizers)
		errors    = make([]error, racingFinalizers)
	)
	for index := range conversations {
		waitGroup.Add(1)
		go func(index int) {
			defer waitGroup.Done()
			<-barrier // both goroutines enter Finalize as close together as possible
			results[index], errors[index] = testStore.Finalize(ctx, conversations[index], slots, "pricing question")
		}(index)
	}
	close(barrier)
	waitGroup.Wait()

	for index, err := range errors {
		require.NoError(t, err, "finalize %d must succeed", index)
	}

	var ticketCount int
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT count(*) FROM contact_requests cr
		  JOIN entities e ON e.id = cr.entity_id
		 WHERE e.email = $1`, sharedEmail).Scan(&ticketCount))
	assert.Equal(t, 1, ticketCount, "concurrent finalizes must converge on one ticket")

	assert.Equal(t, results[0].TicketID, results[1].TicketID, "both finalizes must report the same ticket")
	attachedCount := 0
	for _, result := range results {
		if result.Attached {
			attachedCount++
		}
	}
	assert.Equal(t, 1, attachedCount, "exactly one finalize creates, the other attaches")
}

// TestEmailMergeCollision pins the entity merge semantics of
// store/finalize.go upsertEntity for a second finalize with the same email.
//
// Plan §5.4 resolves the entity by email as "current truth"; the actual SQL
// is COALESCE(NULLIF(EXCLUDED.value, ''), entities.value) - i.e. NOT
// blank-fill-only: a later non-blank value DOES overwrite the stored one
// (newest non-blank wins), while a blank value never clobbers what is known.
// This test documents that real behavior: B's non-blank name replaces A's,
// and B's blank company leaves A's company intact.
func TestEmailMergeCollision(t *testing.T) {
	resetMutableTables(t)
	ctx := context.Background()

	const sharedEmail = "ada@acme-corp.com"

	_, conversationA, err := testStore.CreateSession(ctx, testIPHash)
	require.NoError(t, err)
	slotsA := lead.SlotState{
		Intent:  string(lead.IntentPricing),
		Problem: "comparing plan prices",
		Email:   sharedEmail,
		Name:    "Ada",
		Company: "Acme",
	}
	_, err = testStore.Finalize(ctx, conversationA, slotsA, "pricing question")
	require.NoError(t, err, "finalize A")

	_, conversationB, err := testStore.CreateSession(ctx, testIPHash)
	require.NoError(t, err)
	slotsB := lead.SlotState{
		Intent:  string(lead.IntentDemo),
		Problem: "wants a walkthrough",
		Email:   sharedEmail,
		Name:    "Grace", // non-blank: overwrites (newest non-blank wins)
		Company: "",      // blank: must NOT clobber the known company
	}
	_, err = testStore.Finalize(ctx, conversationB, slotsB, "demo request")
	require.NoError(t, err, "finalize B")

	var entityCount int
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT count(*) FROM entities WHERE email = $1`, sharedEmail).Scan(&entityCount))
	assert.Equal(t, 1, entityCount, "one email resolves to one entity row")

	var name, company string
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT name, company FROM entities WHERE email = $1`, sharedEmail).Scan(&name, &company))
	assert.Equal(t, "Grace", name, "a later non-blank name overwrites (COALESCE(NULLIF(...)) semantics)")
	assert.Equal(t, "Acme", company, "a blank value never clobbers a previously known one")
}
