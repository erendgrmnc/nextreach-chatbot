package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	openAIRequestTimeout = 60 * time.Second
	// maxTransientRetries bounds retries on 429/5xx/network failures - free-tier
	// rate limits (e.g. Groq tokens-per-minute) recover within seconds.
	maxTransientRetries = 3
	// defaultRetryBackoff is the base wait between attempts (doubled each retry);
	// a Retry-After header wins when it asks for longer.
	defaultRetryBackoff = 2 * time.Second
	// rateLimitFloor is the minimum wait after a 429: sliding token-per-minute
	// windows refill slowly, and the server's Retry-After is often optimistic
	// when the caller's own turn saturated the window.
	rateLimitFloor = 12 * time.Second
	// chatTemperature keeps replies focused; provider-default sampling (1.0)
	// produced degenerate repeated/garbled text on some Groq models.
	chatTemperature = 0.6
)

// OpenAIProvider talks to any OpenAI-compatible chat-completions endpoint.
type OpenAIProvider struct {
	baseURL        string
	model          string
	apiKey         string
	httpClient     *http.Client
	retryBackoff   time.Duration
	rateLimitDelay time.Duration
	// reasoningFormat is a Groq extension for reasoning models (gpt-oss,
	// qwen3): "hidden" keeps the thinking channel out of the visible reply.
	reasoningFormat string
}

// WithReasoningFormat sets the Groq reasoning_format request field; empty
// omits it (required for endpoints that reject unknown parameters).
func (p *OpenAIProvider) WithReasoningFormat(format string) *OpenAIProvider {
	p.reasoningFormat = format
	return p
}

// NewOpenAI builds a provider for the configured endpoint.
func NewOpenAI(baseURL, model, apiKey string) *OpenAIProvider {
	return &OpenAIProvider{
		baseURL:        baseURL,
		model:          model,
		apiKey:         apiKey,
		httpClient:     &http.Client{Timeout: openAIRequestTimeout},
		retryBackoff:   defaultRetryBackoff,
		rateLimitDelay: rateLimitFloor,
	}
}

// Name identifies the provider in logs.
func (p *OpenAIProvider) Name() string { return "openai:" + p.model }

// Wire types for the chat-completions API.
type openAIMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type openAIRequest struct {
	Model           string          `json:"model"`
	Temperature     float64         `json:"temperature"`
	ReasoningFormat string          `json:"reasoning_format,omitempty"`
	Messages        []openAIMessage `json:"messages"`
	Tools           []openAITool    `json:"tools,omitempty"`
}

type openAIResponse struct {
	Choices []struct {
		Message openAIMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Chat performs one completion round-trip, retrying transient failures
// (rate limits, upstream 5xx, network errors) with a doubling backoff.
func (p *OpenAIProvider) Chat(ctx context.Context, request Request) (Response, error) {
	body, err := json.Marshal(p.buildWireRequest(request))
	if err != nil {
		return Response{}, fmt.Errorf("encoding chat request: %w", err)
	}

	var lastErr error
	var serverWait time.Duration
	var rateLimited bool
	for attempt := 0; attempt <= maxTransientRetries; attempt++ {
		if attempt > 0 {
			delay := max(p.retryBackoff<<(attempt-1), serverWait)
			if rateLimited {
				delay = max(delay, p.rateLimitDelay)
			}
			// Sleeping past the turn deadline would surface a useless
			// "context deadline exceeded" - fail fast with the real error.
			if deadline, hasDeadline := ctx.Deadline(); hasDeadline && time.Until(deadline) < delay {
				return Response{}, lastErr
			}
			select {
			case <-ctx.Done():
				return Response{}, ctx.Err()
			case <-time.After(delay):
			}
		}

		response, outcome, err := p.roundTrip(ctx, body)
		if err == nil {
			return response, nil
		}
		if !outcome.retryable {
			return Response{}, err
		}
		lastErr = err
		serverWait = outcome.retryAfter
		rateLimited = outcome.rateLimited
	}
	return Response{}, lastErr
}

// attemptOutcome describes how one failed HTTP attempt should be handled.
type attemptOutcome struct {
	retryable   bool
	rateLimited bool
	// retryAfter carries the server's Retry-After wish (0 when absent).
	retryAfter time.Duration
}

// roundTrip performs one HTTP attempt.
func (p *OpenAIProvider) roundTrip(ctx context.Context, body []byte) (response Response, outcome attemptOutcome, err error) {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Response{}, attemptOutcome{}, fmt.Errorf("building chat request: %w", err)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+p.apiKey)

	httpResponse, err := p.httpClient.Do(httpRequest)
	if err != nil {
		return Response{}, attemptOutcome{retryable: true}, fmt.Errorf("calling LLM API: %w", err)
	}
	defer httpResponse.Body.Close()

	responseBody, err := io.ReadAll(httpResponse.Body)
	if err != nil {
		return Response{}, attemptOutcome{retryable: true}, fmt.Errorf("reading LLM response: %w", err)
	}

	rateLimited := httpResponse.StatusCode == http.StatusTooManyRequests
	failure := attemptOutcome{
		retryable:   rateLimited || httpResponse.StatusCode >= http.StatusInternalServerError,
		rateLimited: rateLimited,
		retryAfter:  parseRetryAfter(httpResponse.Header.Get("Retry-After")),
	}

	var parsed openAIResponse
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		return Response{}, failure, fmt.Errorf("decoding LLM response (status %d): %w", httpResponse.StatusCode, err)
	}
	if parsed.Error != nil {
		// A hallucinated tool name fails Groq's request validation with a
		// 400; a re-roll usually produces a valid call, so retry it.
		if httpResponse.StatusCode == http.StatusBadRequest &&
			strings.Contains(strings.ToLower(parsed.Error.Message), "tool call validation failed") {
			failure.retryable = true
		}
		return Response{}, failure, fmt.Errorf("LLM API error (status %d): %s", httpResponse.StatusCode, parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, failure, fmt.Errorf("LLM API returned no choices (status %d)", httpResponse.StatusCode)
	}

	return decodeWireMessage(parsed.Choices[0].Message), attemptOutcome{}, nil
}

// parseRetryAfter reads a Retry-After header given in (possibly fractional)
// seconds; the HTTP-date form is not sent by the LLM providers we target.
func parseRetryAfter(headerValue string) time.Duration {
	if headerValue == "" {
		return 0
	}
	seconds, err := strconv.ParseFloat(headerValue, 64)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

func (p *OpenAIProvider) buildWireRequest(request Request) openAIRequest {
	wire := openAIRequest{Model: p.model, Temperature: chatTemperature, ReasoningFormat: p.reasoningFormat}

	if request.System != "" {
		wire.Messages = append(wire.Messages, openAIMessage{Role: RoleSystem, Content: request.System})
	}
	for _, message := range request.Messages {
		wire.Messages = append(wire.Messages, encodeWireMessage(message))
	}
	for _, tool := range request.Tools {
		var wireTool openAITool
		wireTool.Type = "function"
		wireTool.Function.Name = tool.Name
		wireTool.Function.Description = tool.Description
		wireTool.Function.Parameters = tool.Parameters
		wire.Tools = append(wire.Tools, wireTool)
	}
	return wire
}

func encodeWireMessage(message Message) openAIMessage {
	wire := openAIMessage{
		Role:       message.Role,
		Content:    message.Content,
		ToolCallID: message.ToolCallID,
	}
	for _, call := range message.ToolCalls {
		var wireCall openAIToolCall
		wireCall.ID = call.ID
		wireCall.Type = "function"
		wireCall.Function.Name = call.Name
		wireCall.Function.Arguments = string(call.Args)
		wire.ToolCalls = append(wire.ToolCalls, wireCall)
	}
	return wire
}

// thinkBlockPattern matches inline reasoning some models leak into content.
var thinkBlockPattern = regexp.MustCompile(`(?s)<think>.*?</think>\s*`)

func decodeWireMessage(wire openAIMessage) Response {
	response := Response{Content: strings.TrimSpace(thinkBlockPattern.ReplaceAllString(wire.Content, ""))}
	for _, wireCall := range wire.ToolCalls {
		response.ToolCalls = append(response.ToolCalls, ToolCall{
			ID:   wireCall.ID,
			Name: wireCall.Function.Name,
			Args: json.RawMessage(wireCall.Function.Arguments),
		})
	}
	return response
}
