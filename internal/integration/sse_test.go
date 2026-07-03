//go:build integration

package integration

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nextreach/internal/httpapi"
	"nextreach/internal/llm"
	"nextreach/internal/orchestrator"
)

const (
	testAdminToken     = "test-token"
	pricingQuestion    = `{"content": "How much does the Growth plan cost?", "language": "en"}`
	starterPlanPrice   = "$99"
	sessionCookieName  = "nr_session"
	contentTypeJSON    = "application/json"
	eventStreamContent = "text/event-stream"
)

// sseEvent is one parsed server-sent event.
type sseEvent struct {
	Name string
	Data string
}

// TestSSEHandler runs one full pricing turn through the real HTTP handler,
// store and keyless mock provider, and asserts the plan §3 SSE contract:
// tool events around the tool loop, text deltas carrying a grounded price,
// and a terminal done event.
func TestSSEHandler(t *testing.T) {
	resetMutableTables(t)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	agentOrchestrator := orchestrator.New(llm.NewMock(), testStore, logger)
	apiServer := httpapi.New(httpapi.Config{
		Store:        testStore,
		Orchestrator: agentOrchestrator,
		AdminToken:   testAdminToken,
		AdminZone:    time.UTC,
		Logger:       logger,
		Static:       http.NotFoundHandler(),
	})
	testServer := httptest.NewServer(apiServer.Handler())
	defer testServer.Close()

	sessionID, sessionCookie := createChatSession(t, testServer)
	events := sendChatMessage(t, testServer, sessionID, sessionCookie)
	require.NotEmpty(t, events, "the SSE stream must carry events")

	assertToolEventPresent(t, events)
	assertGroundedTextDeltas(t, events)
	assertTerminalDone(t, events)
}

func createChatSession(t *testing.T, testServer *httptest.Server) (string, *http.Cookie) {
	t.Helper()
	response, err := testServer.Client().Post(testServer.URL+"/api/chat/sessions", contentTypeJSON, nil)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusCreated, response.StatusCode)

	var created struct {
		SessionID string `json:"session_id"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&created))
	require.NotEmpty(t, created.SessionID)

	for _, cookie := range response.Cookies() {
		if cookie.Name == sessionCookieName {
			return created.SessionID, cookie
		}
	}
	t.Fatalf("create-session response set no %s cookie", sessionCookieName)
	return "", nil
}

func sendChatMessage(t *testing.T, testServer *httptest.Server, sessionID string, sessionCookie *http.Cookie) []sseEvent {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost,
		testServer.URL+"/api/chat/sessions/"+sessionID+"/messages",
		strings.NewReader(pricingQuestion))
	require.NoError(t, err)
	request.Header.Set("Content-Type", contentTypeJSON)
	request.AddCookie(sessionCookie)

	response, err := testServer.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Contains(t, response.Header.Get("Content-Type"), eventStreamContent)

	return parseSSE(t, response.Body)
}

// parseSSE reads a complete SSE body into (event, data) pairs.
func parseSSE(t *testing.T, body io.Reader) []sseEvent {
	t.Helper()
	var (
		events  []sseEvent
		current sseEvent
	)
	scanner := bufio.NewScanner(body)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			current.Name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			current.Data = strings.TrimPrefix(line, "data: ")
		case line == "":
			if current.Name != "" {
				events = append(events, current)
				current = sseEvent{}
			}
		}
	}
	require.NoError(t, scanner.Err(), "reading SSE stream")
	return events
}

func assertToolEventPresent(t *testing.T, events []sseEvent) {
	t.Helper()
	for _, event := range events {
		if event.Name == "tool" {
			return
		}
	}
	t.Errorf("expected at least one tool event, got %v", eventNames(events))
}

func assertGroundedTextDeltas(t *testing.T, events []sseEvent) {
	t.Helper()
	var reply strings.Builder
	textEvents := 0
	for _, event := range events {
		if event.Name != "text" {
			continue
		}
		textEvents++
		var payload struct {
			Delta string `json:"delta"`
		}
		require.NoError(t, json.Unmarshal([]byte(event.Data), &payload), "text event data: %s", event.Data)
		reply.WriteString(payload.Delta)
	}
	require.NotZero(t, textEvents, "expected at least one text event, got %v", eventNames(events))
	assert.NotEmpty(t, reply.String(), "text deltas must concatenate to a reply")
	assert.Contains(t, reply.String(), starterPlanPrice,
		"a pricing question must be answered from the grounded KB template")
}

func assertTerminalDone(t *testing.T, events []sseEvent) {
	t.Helper()
	last := events[len(events)-1]
	require.Equal(t, "done", last.Name, "the stream must end with a done event, got %v", eventNames(events))

	var payload struct {
		ConversationStatus string `json:"conversation_status"`
	}
	require.NoError(t, json.Unmarshal([]byte(last.Data), &payload))
	assert.Equal(t, "active", payload.ConversationStatus,
		"a first pricing turn leaves the conversation active (no email captured yet)")
}

func eventNames(events []sseEvent) []string {
	names := make([]string, len(events))
	for index, event := range events {
		names[index] = event.Name
	}
	return names
}
