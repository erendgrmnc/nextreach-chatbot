package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stubChatCompletion = `{"choices":[{"message":{"role":"assistant","content":"hello"}}]}`

func newStubProvider(serverURL string) *OpenAIProvider {
	provider := NewOpenAI(serverURL, "test-model", "test-key")
	provider.retryBackoff = time.Millisecond
	provider.rateLimitDelay = time.Millisecond
	return provider
}

// Reasoning models sometimes leak their thinking into content; the decoder
// must strip <think> blocks so they never reach a visitor.
func TestChat_StripsLeakedThinkBlocks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"<think>user is trolling, decline</think>Sorry, I can only help with NextReach."}}]}`))
	}))
	defer server.Close()

	response, err := newStubProvider(server.URL).Chat(context.Background(), Request{})

	require.NoError(t, err)
	assert.Equal(t, "Sorry, I can only help with NextReach.", response.Content)
}

func TestChat_SendsReasoningFormatOnlyWhenConfigured(t *testing.T) {
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastBody = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Write([]byte(stubChatCompletion))
	}))
	defer server.Close()

	_, err := newStubProvider(server.URL).Chat(context.Background(), Request{})
	require.NoError(t, err)
	_, present := lastBody["reasoning_format"]
	assert.False(t, present, "unset format must be omitted for strict endpoints")

	_, err = newStubProvider(server.URL).WithReasoningFormat("hidden").Chat(context.Background(), Request{})
	require.NoError(t, err)
	assert.Equal(t, "hidden", lastBody["reasoning_format"])
}

func TestChat_RetriesRateLimitThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":{"message":"rate limit reached"}}`))
			return
		}
		w.Write([]byte(stubChatCompletion))
	}))
	defer server.Close()

	response, err := newStubProvider(server.URL).Chat(context.Background(), Request{})

	require.NoError(t, err)
	assert.Equal(t, "hello", response.Content)
	assert.Equal(t, int32(2), calls.Load())
}

// gpt-oss occasionally hallucinates a tool name; Groq rejects it with a 400
// before we ever see the call. A re-roll usually fixes it, so this specific
// 400 must be retried instead of failing the turn.
func TestChat_RetriesHallucinatedToolValidation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"Tool call validation failed: attempted to call tool 'search.run' which was not in request.tools"}}`))
			return
		}
		w.Write([]byte(stubChatCompletion))
	}))
	defer server.Close()

	response, err := newStubProvider(server.URL).Chat(context.Background(), Request{})

	require.NoError(t, err)
	assert.Equal(t, "hello", response.Content)
	assert.Equal(t, int32(2), calls.Load())
}

// A Retry-After longer than the remaining turn budget must fail fast with the
// real error - sleeping into the deadline reports a useless "context
// deadline exceeded" and wastes the visitor's time.
func TestChat_FailsFastWhenRetryAfterExceedsDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"message":"rate limit reached, try again in 60m"}}`))
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	started := time.Now()
	_, err := newStubProvider(server.URL).Chat(ctx, Request{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "rate limit reached", "the real cause must survive, not ctx.Err()")
	assert.Less(t, time.Since(started), 2*time.Second, "must not sleep toward the deadline")
}

func TestChat_DoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"failed to call a function"}}`))
	}))
	defer server.Close()

	_, err := newStubProvider(server.URL).Chat(context.Background(), Request{})

	require.Error(t, err)
	assert.Equal(t, int32(1), calls.Load())
}

func TestChat_GivesUpAfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":{"message":"upstream unavailable"}}`))
	}))
	defer server.Close()

	_, err := newStubProvider(server.URL).Chat(context.Background(), Request{})

	require.Error(t, err)
	assert.Equal(t, int32(1+maxTransientRetries), calls.Load())
}
