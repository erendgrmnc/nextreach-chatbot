// Package llm defines the provider-agnostic chat interface (plan §2): any
// OpenAI-compatible endpoint via config, and a deterministic keyless mock.
package llm

import (
	"context"
	"encoding/json"
)

// Message roles on the wire.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// ToolCall is one function invocation requested by the model.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage
}

// Message is one turn of conversation history.
type Message struct {
	Role       string
	Content    string
	ToolCalls  []ToolCall // set on assistant messages that request tools
	ToolCallID string     // set on tool-result messages
	ToolName   string     // set on tool-result messages
}

// ToolDef describes a callable tool (JSON Schema parameters).
type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// Request is a single chat completion request.
type Request struct {
	System   string
	Messages []Message
	Tools    []ToolDef
}

// Response is the model's reply: either text content or tool calls.
type Response struct {
	Content   string
	ToolCalls []ToolCall
}

// Provider abstracts the LLM backend.
type Provider interface {
	Chat(ctx context.Context, request Request) (Response, error)
	Name() string
}
