package tools

import (
	"strings"
	"testing"
)

type echoTool struct{}

func (e *echoTool) Name() string { return "echo" }
func (e *echoTool) Execute(args map[string]string) Result {
	return Result{Success: true, Output: args["text"]}
}

func TestBatchExecutesMultipleCallsInOneRoundTrip(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&echoTool{})
	batch := NewBatchTool(reg)
	reg.Register(batch)

	calls := `[{"name":"echo","args":{"text":"first"}},{"name":"echo","args":{"text":"second"}}]`
	res := batch.Execute(map[string]string{"calls": calls})
	if !res.Success {
		t.Fatalf("batch failed: %s", res.Output)
	}
	if !strings.Contains(res.Output, "1. echo") || !strings.Contains(res.Output, "2. echo") {
		t.Fatalf("summary missing calls: %s", res.Output)
	}
	if !strings.Contains(res.Output, "first") || !strings.Contains(res.Output, "second") {
		t.Fatalf("summary missing outputs: %s", res.Output)
	}
}

func TestBatchPlaceholderKeepsIntermediateDataInEnvironment(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&echoTool{})
	batch := NewBatchTool(reg)

	calls := `[{"name":"echo","args":{"text":"hello"}},{"name":"echo","args":{"text":"{{0.output}} world"}}]`
	res := batch.Execute(map[string]string{"calls": calls})
	if !res.Success {
		t.Fatalf("batch failed: %s", res.Output)
	}
	if !strings.Contains(res.Output, "hello world") {
		t.Fatalf("placeholder not resolved; intermediate data leaked to model context: %s", res.Output)
	}
}

func TestBatchRejectsMalformedInput(t *testing.T) {
	batch := NewBatchTool(NewRegistry())
	for _, raw := range []string{"", "not json", "[]", `[{"name":"unknown"}]`} {
		res := batch.Execute(map[string]string{"calls": raw})
		if res.Success {
			t.Fatalf("malformed batch %q unexpectedly succeeded", raw)
		}
	}
}
