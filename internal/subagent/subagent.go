// Package subagent implements task delegation. The delegate tool is itself a
// plugin-provided tool; the main agent never imports a concrete sub-agent.
package subagent

import (
	"context"
	"fmt"
	"time"

	"devagent/internal/tools"
)

// Runner is the delegation contract implemented by the subagent plugin.
type Runner interface {
	RunSubTask(ctx context.Context, task string) (string, error)
}

// DelegateTool exposes delegation to the model as an ordinary tool.
type DelegateTool struct {
	runner  Runner
	timeout time.Duration
}

func NewDelegateTool(r Runner) *DelegateTool {
	return &DelegateTool{runner: r, timeout: 5 * time.Minute}
}

func (t *DelegateTool) Name() string { return "delegate" }

func (t *DelegateTool) Execute(args map[string]string) tools.Result {
	task := args["task"]
	if task == "" {
		return tools.Result{Success: false, Output: "delegate requires a 'task' argument"}
	}
	if t.runner == nil {
		return tools.Result{Success: false, Output: "subagent runner not configured"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), t.timeout)
	defer cancel()
	out, err := t.runner.RunSubTask(ctx, task)
	if err != nil {
		return tools.Result{Success: false, Output: fmt.Sprintf("subagent failed: %v", err)}
	}
	return tools.Result{Success: true, Output: out}
}
