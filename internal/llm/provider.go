package llm

import "context"

// Provider is the pluggable model adapter contract. Any model vendor can be
// integrated by implementing this interface and publishing it as the
// `llm.provider` service — no changes to the agent loop are required.
type Provider interface {
	Chat(ctx context.Context, messages []Message) (string, Usage, error)
	ChatStream(ctx context.Context, messages []Message, onChunk func(content string)) (string, Usage, error)
	Model() string
}

// Compile-time assertion: the built-in OpenAI-compatible client is a Provider.
var _ Provider = (*Client)(nil)
