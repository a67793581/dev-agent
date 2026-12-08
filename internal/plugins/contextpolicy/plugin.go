// Package contextpolicyplugin publishes a pluggable context compression policy.
package contextpolicyplugin

import (
	"devagent/internal/contextpolicy"
	"devagent/internal/kernel"
)

type Plugin struct {
	kernel.BasePlugin
	policy contextpolicy.Policy
}

func NewTrim(max int) *Plugin {
	return &Plugin{policy: contextpolicy.NewTrimPolicy(max)}
}
func NewPassthrough() *Plugin {
	return &Plugin{policy: contextpolicy.PassThroughPolicy{}}
}
func NewWithPolicy(p contextpolicy.Policy) *Plugin { return &Plugin{policy: p} }

func (p *Plugin) Name() string    { return "context." + p.policy.Name() }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	return k.Provide(kernel.ServiceContextPolicy, p.policy)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]string{
		"plugin": p.Name(), "policy": p.policy.Name(),
	})
}

func (p *Plugin) Policy() contextpolicy.Policy { return p.policy }
