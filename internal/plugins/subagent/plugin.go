// Package subagentplugin provides the default delegation plugin. It resolves
// the model provider and tool registry from the kernel, then registers the
// `delegate` tool — no direct dependency on the main agent.
package subagentplugin

import (
	"context"
	"fmt"

	"devagent/internal/kernel"
	"devagent/internal/llm"
	"devagent/internal/parser"
	"devagent/internal/prompt"
	"devagent/internal/session"
	"devagent/internal/subagent"
	"devagent/internal/tools"
)

type Plugin struct {
	kernel.BasePlugin
	maxIterations int
	runner        *runner
}

func New(maxIterations int) *Plugin {
	if maxIterations < 1 {
		maxIterations = 8
	}
	return &Plugin{maxIterations: maxIterations}
}

func (p *Plugin) Name() string    { return "subagent.delegate" }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	provider, ok := k.Resolve(kernel.ServiceLLMProvider)
	if !ok {
		return fmt.Errorf("subagent plugin requires %s to be registered first", kernel.ServiceLLMProvider)
	}
	llmProvider, ok := provider.(llm.Provider)
	if !ok {
		return fmt.Errorf("service %s does not implement llm.Provider", kernel.ServiceLLMProvider)
	}
	regSvc, ok := k.Resolve(kernel.ServiceToolRegistry)
	if !ok {
		return fmt.Errorf("subagent plugin requires %s to be registered first", kernel.ServiceToolRegistry)
	}
	reg, ok := regSvc.(*tools.Registry)
	if !ok {
		return fmt.Errorf("service %s has unexpected type %T", kernel.ServiceToolRegistry, regSvc)
	}
	var recorder *session.Recorder
	if svc, ok := k.Resolve(kernel.ServiceSessionLog); ok {
		recorder, _ = svc.(*session.Recorder)
	}
	p.runner = &runner{
		provider:      llmProvider,
		registry:      reg,
		recorder:      recorder,
		maxIterations: p.maxIterations,
	}
	reg.Register(subagent.NewDelegateTool(p.runner))
	return nil
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]string{
		"plugin": p.Name(), "tool": "delegate",
	})
}

func (p *Plugin) Runner() subagent.Runner { return p.runner }

type runner struct {
	provider      llm.Provider
	registry      *tools.Registry
	recorder      *session.Recorder
	maxIterations int
}

func (r *runner) RunSubTask(ctx context.Context, task string) (string, error) {
	id := session.NewID()
	if r.recorder != nil {
		_ = r.recorder.RecordSubAgentSpawn(task, id)
	}
	messages := []llm.Message{
		{Role: "system", Content: "You are a focused sub-agent. Complete the assigned task using tools. When finished, output a `done` command with a concise summary."},
		{Role: "user", Content: task},
	}
	for i := 0; i < r.maxIterations; i++ {
		resp, _, err := r.provider.Chat(ctx, messages)
		if err != nil {
			return "", fmt.Errorf("subagent LLM call %d: %w", i+1, err)
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: resp})
		commands, _, err := parser.ParseCommands(resp)
		if err != nil {
			messages = append(messages, llm.Message{Role: "user", Content: fmt.Sprintf("Parse error: %v. Output a valid JSON command.", err)})
			continue
		}
		if len(commands) == 0 {
			messages = append(messages, llm.Message{Role: "user", Content: "No command found. Use a tool or `done`."})
			continue
		}
		for _, cmd := range commands {
			if cmd.Name == "done" {
				return cmd.Args["summary"], nil
			}
			res := r.registry.Execute(cmd.Name, cmd.Args)
			messages = append(messages, llm.Message{
				Role:    "user",
				Content: prompt.BuildObservation(cmd.Name, res.Success, res.Output),
			})
		}
	}
	return "", fmt.Errorf("subagent reached %d iterations", r.maxIterations)
}

// Ensure the runner satisfies the plugin contract at compile time.
var _ subagent.Runner = (*runner)(nil)
