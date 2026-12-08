// Package evaluator provides the independent completion gate. The agent is
// not allowed to declare success by itself: a separate Evaluator must verify
// the task before `done` is accepted (Harness: "prevent premature victory").
package evaluator

import (
	"context"
	"fmt"
	"strings"

	"devagent/internal/tools"
)

// Result is the verdict of an independent evaluator.
type Result struct {
	Passed bool
	Detail string
}

// Evaluator is the pluggable completion contract.
type Evaluator interface {
	Name() string
	Evaluate(ctx context.Context, task string, evidence []Evidence) (Result, error)
}

// Evidence is one observable action the agent performed during the task.
type Evidence struct {
	Tool    string
	Success bool
	Output  string
}

// CommandEvaluator actually runs a user-declared verification command through
// the tool registry (therefore through the sandbox) before accepting `done`.
type CommandEvaluator struct {
	registry *tools.Registry
	command  string
}

func NewCommandEvaluator(reg *tools.Registry, command string) *CommandEvaluator {
	return &CommandEvaluator{registry: reg, command: strings.TrimSpace(command)}
}

func (e *CommandEvaluator) Name() string { return "command:" + e.command }

func (e *CommandEvaluator) Evaluate(ctx context.Context, task string, evidence []Evidence) (Result, error) {
	if e.command == "" {
		return Result{Passed: false, Detail: "verification command is empty"}, nil
	}
	if e.registry == nil {
		return Result{Passed: false, Detail: "tool registry unavailable for verification"}, nil
	}
	res := e.registry.Execute("shell", map[string]string{"command": e.command})
	if !res.Success {
		return Result{Passed: false, Detail: fmt.Sprintf("verification command failed: %s", res.Output)}, nil
	}
	return Result{Passed: true, Detail: fmt.Sprintf("verification passed: %s", e.command)}, nil
}

// EvidenceEvaluator is the default standard gate when no verification command
// is configured. It rejects an agent that calls `done` without having performed
// any successful action — the minimal defense against self-declared victory.
type EvidenceEvaluator struct {
	minActions int
}

func NewEvidenceEvaluator(minActions int) *EvidenceEvaluator {
	if minActions < 1 {
		minActions = 1
	}
	return &EvidenceEvaluator{minActions: minActions}
}

func (e *EvidenceEvaluator) Name() string { return "evidence" }

func (e *EvidenceEvaluator) Evaluate(ctx context.Context, task string, evidence []Evidence) (Result, error) {
	successes := 0
	for _, ev := range evidence {
		if ev.Success {
			successes++
		}
	}
	if successes < e.minActions {
		return Result{
			Passed: false,
			Detail: fmt.Sprintf("no successful tool actions (%d/%d required); perform real work before declaring done", successes, e.minActions),
		}, nil
	}
	return Result{Passed: true, Detail: fmt.Sprintf("verified %d successful actions", successes)}, nil
}

// ChainEvaluator runs all evaluators and fails fast on the first rejection.
type ChainEvaluator struct {
	evaluators []Evaluator
}

func NewChain(evaluators ...Evaluator) *ChainEvaluator {
	return &ChainEvaluator{evaluators: evaluators}
}

func (c *ChainEvaluator) Name() string { return "chain" }

func (c *ChainEvaluator) Evaluate(ctx context.Context, task string, evidence []Evidence) (Result, error) {
	for _, e := range c.evaluators {
		res, err := e.Evaluate(ctx, task, evidence)
		if err != nil {
			return Result{}, err
		}
		if !res.Passed {
			return res, nil
		}
	}
	return Result{Passed: true, Detail: "all evaluators passed"}, nil
}

var (
	_ Evaluator = (*CommandEvaluator)(nil)
	_ Evaluator = (*EvidenceEvaluator)(nil)
	_ Evaluator = (*ChainEvaluator)(nil)
)
