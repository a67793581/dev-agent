// Package evaluatorplugin publishes the independent completion gate.
package evaluatorplugin

import (
	"devagent/internal/evaluator"
	"devagent/internal/kernel"
	"devagent/internal/tools"
)

type Plugin struct {
	kernel.BasePlugin
	evaluator evaluator.Evaluator
}

// New builds the default chain: evidence gate + optional verification command.
func New(verifyCommand string, reg *tools.Registry) *Plugin {
	chain := evaluator.NewChain(evaluator.NewEvidenceEvaluator(1))
	if verifyCommand != "" {
		chain = evaluator.NewChain(
			evaluator.NewEvidenceEvaluator(1),
			evaluator.NewCommandEvaluator(reg, verifyCommand),
		)
	}
	return &Plugin{evaluator: chain}
}

func NewWithEvaluator(e evaluator.Evaluator) *Plugin {
	return &Plugin{evaluator: e}
}

func (p *Plugin) Name() string    { return "evaluator.default" }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	return k.Provide(kernel.ServiceEvaluator, p.evaluator)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]string{
		"plugin": p.Name(), "evaluator": p.evaluator.Name(),
	})
}

func (p *Plugin) Evaluator() evaluator.Evaluator { return p.evaluator }
