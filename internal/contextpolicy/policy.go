// Package contextpolicy makes context compression a pluggable seam instead of
// logic hardcoded in the agent loop. Facts may be compressed; rules may not.
package contextpolicy

import "devagent/internal/llm"

// Policy decides which messages survive into the next model request.
type Policy interface {
	Name() string
	Apply(messages []llm.Message) []llm.Message
}

// TrimPolicy preserves the system prompt, the original task, and the most
// recent messages — the default standard policy.
type TrimPolicy struct {
	MaxMessages int
	Marker      string
}

func NewTrimPolicy(max int) *TrimPolicy {
	if max < 4 {
		max = 4
	}
	return &TrimPolicy{
		MaxMessages: max,
		Marker:      "[Earlier conversation history was trimmed to save context. Continue from where you left off.]",
	}
}

func (p *TrimPolicy) Name() string { return "trim" }

func (p *TrimPolicy) Apply(messages []llm.Message) []llm.Message {
	if len(messages) <= p.MaxMessages {
		return messages
	}
	// Never drop the first message (system/rules) or the original task.
	keep := p.MaxMessages - 3
	if keep < 1 {
		keep = 1
	}
	result := make([]llm.Message, 0, p.MaxMessages)
	result = append(result, messages[0])
	if len(messages) > 1 {
		result = append(result, messages[1])
	}
	result = append(result, llm.Message{Role: "user", Content: p.Marker})
	result = append(result, messages[len(messages)-keep:]...)
	return result
}

// PassThroughPolicy keeps everything. Useful for short tasks and for tests
// that require full model-visible fidelity.
type PassThroughPolicy struct{}

func (PassThroughPolicy) Name() string { return "passthrough" }
func (PassThroughPolicy) Apply(m []llm.Message) []llm.Message {
	return m
}

var (
	_ Policy = (*TrimPolicy)(nil)
	_ Policy = PassThroughPolicy{}
)
