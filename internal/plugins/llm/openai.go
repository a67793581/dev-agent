// Package llmplugin provides the default OpenAI-compatible model adapter.
// It is a plugin: the agent loop depends only on llm.Provider, never on this
// concrete adapter, so swapping vendors is a one-line change in main.
package llmplugin

import (
	"devagent/internal/kernel"
	"devagent/internal/llm"
)

// Plugin publishes an OpenAI-compatible provider as `llm.provider`.
type Plugin struct {
	kernel.BasePlugin
	provider llm.Provider
}

// New builds the default standard model-adapter plugin.
func New(cfg llm.Config) *Plugin {
	return &Plugin{provider: llm.NewClient(cfg)}
}

// NewWithProvider lets tests and alternative vendors inject any provider.
func NewWithProvider(p llm.Provider) *Plugin {
	return &Plugin{provider: p}
}

func (p *Plugin) Name() string    { return "llm.openai" }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	return k.Provide(kernel.ServiceLLMProvider, p.provider)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]string{
		"plugin": p.Name(), "model": p.provider.Model(),
	})
}

func (p *Plugin) Provider() llm.Provider { return p.provider }
