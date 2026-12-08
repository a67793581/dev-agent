package tools

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// BatchTool implements Programmatic Tool Calling (PTC): the model submits a
// batch of calls in one round trip, intermediate results stay inside the
// execution environment, and only a compact summary returns to the context.
// Placeholders like {{0.output}} let later calls consume earlier results.
type BatchTool struct {
	registry *Registry
	maxCalls int
	maxOut   int
}

func NewBatchTool(reg *Registry) *BatchTool {
	return &BatchTool{registry: reg, maxCalls: 20, maxOut: 800}
}

func (t *BatchTool) Name() string { return "batch" }

type batchCall struct {
	Name string            `json:"name"`
	Args map[string]string `json:"args"`
}

func (t *BatchTool) Execute(args map[string]string) Result {
	raw := args["calls"]
	if strings.TrimSpace(raw) == "" {
		return Result{Success: false, Output: "batch requires 'calls' as a JSON array of {name, args}"}
	}
	var calls []batchCall
	if err := json.Unmarshal([]byte(raw), &calls); err != nil {
		return Result{Success: false, Output: fmt.Sprintf("invalid calls JSON: %v", err)}
	}
	if len(calls) == 0 {
		return Result{Success: false, Output: "empty batch"}
	}
	if len(calls) > t.maxCalls {
		return Result{Success: false, Output: fmt.Sprintf("batch exceeds %d calls", t.maxCalls)}
	}

	outputs := make([]string, 0, len(calls))
	var summary strings.Builder
	allOK := true
	for i, call := range calls {
		resolved := make(map[string]string, len(call.Args))
		for k, v := range call.Args {
			resolved[k] = t.resolve(v, outputs)
		}
		res := t.registry.Execute(call.Name, resolved)
		if !res.Success {
			allOK = false
		}
		outputs = append(outputs, res.Output)
		icon := "ok"
		if !res.Success {
			icon = "failed"
		}
		fmt.Fprintf(&summary, "%d. %s [%s]: %s\n", i+1, call.Name, icon, t.truncate(res.Output))
	}
	return Result{Success: allOK, Output: summary.String()}
}

// resolve replaces {{N.output}} placeholders with an earlier call's output.
func (t *BatchTool) resolve(s string, outputs []string) string {
	for i, out := range outputs {
		s = strings.ReplaceAll(s, "{{"+strconv.Itoa(i)+".output}}", out)
	}
	return s
}

func (t *BatchTool) truncate(s string) string {
	r := []rune(s)
	if len(r) <= t.maxOut {
		return s
	}
	return string(r[:t.maxOut]) + "..."
}
