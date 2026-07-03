package llm

import (
	"context"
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
	return provider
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
