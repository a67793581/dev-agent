package evaluator

import (
	"context"
	"testing"

	"devagent/internal/tools"
)

type fakeShell struct{}

func (f *fakeShell) Name() string { return "shell" }
func (f *fakeShell) Execute(args map[string]string) tools.Result {
	if args["command"] == "pass" {
		return tools.Result{Success: true, Output: "ok"}
	}
	return tools.Result{Success: false, Output: "verification failed"}
}

func TestEvidenceEvaluatorRejectsPrematureVictory(t *testing.T) {
	e := NewEvidenceEvaluator(1)
	res, err := e.Evaluate(context.Background(), "task", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatal("agent declaring done with no actions must be rejected")
	}

	res, err = e.Evaluate(context.Background(), "task", []Evidence{{Tool: "write_file", Success: true}})
	if err != nil || !res.Passed {
		t.Fatalf("with real evidence: passed=%v err=%v", res.Passed, err)
	}
}

func TestCommandEvaluatorActuallyRunsVerification(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(&fakeShell{})

	e := NewCommandEvaluator(reg, "pass")
	res, err := e.Evaluate(context.Background(), "task", []Evidence{{Tool: "write_file", Success: true}})
	if err != nil || !res.Passed {
		t.Fatalf("passing verification: passed=%v err=%v detail=%s", res.Passed, err, res.Detail)
	}

	e = NewCommandEvaluator(reg, "fail")
	res, err = e.Evaluate(context.Background(), "task", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatal("failing verification must block done")
	}

	e = NewCommandEvaluator(nil, "pass")
	res, _ = e.Evaluate(context.Background(), "task", nil)
	if res.Passed {
		t.Fatal("nil registry must not silently pass")
	}
}

func TestChainFailsFast(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(&fakeShell{})
	c := NewChain(NewEvidenceEvaluator(1), NewCommandEvaluator(reg, "pass"))

	// No evidence -> first evaluator rejects, command must not run.
	res, err := c.Evaluate(context.Background(), "task", nil)
	if err != nil || res.Passed {
		t.Fatalf("chain with no evidence: %+v %v", res, err)
	}

	res, err = c.Evaluate(context.Background(), "task", []Evidence{{Tool: "write_file", Success: true}})
	if err != nil || !res.Passed {
		t.Fatalf("chain with evidence: %+v %v", res, err)
	}
}
