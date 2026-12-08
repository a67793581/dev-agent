// Package loopplugin publishes the iteration-control strategy as a plugin.
package loopplugin

import (
	"devagent/internal/kernel"
	"devagent/internal/loop"
)

type Plugin struct {
	kernel.BasePlugin
	strategy loop.Strategy
}

func NewBudget(maxIterations int) *Plugin {
	return &Plugin{strategy: loop.NewBudget(maxIterations)}
}
func NewWithStrategy(s loop.Strategy) *Plugin { return &Plugin{strategy: s} }

func (p *Plugin) Name() string    { return "loop." + p.strategy.Name() }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	return k.Provide(kernel.ServiceLoopStrategy, p.strategy)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]string{
		"plugin": p.Name(), "max_iterations": "",
	})
}

func (p *Plugin) Strategy() loop.Strategy { return p.strategy }
