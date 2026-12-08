package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devagent/internal/llm"
	"devagent/internal/sandbox"
	"devagent/internal/session"
)

// sseCommand builds a valid SSE chunk carrying one JSON command block.
func sseCommand(id, command string, args map[string]string) string {
	obj := map[string]any{"command": command, "args": args, "reason": ""}
	b, _ := json.Marshal(obj)
	return sseContent(id, "<think>ok.</think>\n\n```json\n"+string(b)+"\n```")
}

func sseContent(id, content string) string {
	payload := map[string]any{
		"id": id,
		"choices": []any{map[string]any{
			"index": 0, "delta": map[string]any{"content": content}, "finish_reason": "stop",
		}},
		"usage": map[string]int{"prompt_tokens": 1, "completion_tokens": 2, "total_tokens": 3},
	}
	b, _ := json.Marshal(payload)
	return "data: " + string(b) + "\n\ndata: [DONE]\n\n"
}

func scriptedServer(t *testing.T, scripts ...string) *httptest.Server {
	t.Helper()
	calls := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Stream bool }
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls < len(scripts) {
			fmt.Fprint(w, scripts[calls])
		} else {
			fmt.Fprint(w, scripts[len(scripts)-1])
		}
		calls++
	}))
}

func TestNew(t *testing.T) {
	client := llm.NewClient(llm.Config{APIKey: "test"})
	workDir := t.TempDir()
	a := New(client, workDir, false, nil, "", "", nil, nil)
	if a == nil {
		t.Fatal("New should not return nil")
	}
	if a.client != client {
		t.Error("client not set")
	}
	if a.workDir != workDir || a.displayDir != workDir {
		t.Error("workDir/displayDir not set correctly")
	}
	if a.Kernel() == nil || a.SessionID() == "" {
		t.Error("plugin kernel and session must be installed")
	}
}

func TestNew_WithDocker(t *testing.T) {
	client := llm.NewClient(llm.Config{APIKey: "test"})
	workDir := t.TempDir()
	docker := sandbox.NewDockerExecutor(workDir, sandbox.DockerConfig{})
	a := New(client, workDir, false, nil, "", "", nil, docker)
	if a.displayDir != "/workspace" {
		t.Errorf("displayDir = %q, want /workspace", a.displayDir)
	}
}

func TestNew_WithSandbox(t *testing.T) {
	client := llm.NewClient(llm.Config{APIKey: "test"})
	workDir := t.TempDir()
	policy := &sandbox.Policy{WorkDir: workDir, Shell: &sandbox.ShellPolicy{}, Path: &sandbox.PathPolicy{}}
	a := New(client, workDir, false, nil, "", "", sandbox.NewSandbox(policy), nil)
	if a == nil {
		t.Fatal("New with sandbox should not return nil")
	}
}

func TestAgent_LLMClient(t *testing.T) {
	client := llm.NewClient(llm.Config{APIKey: "k"})
	a := New(client, t.TempDir(), false, nil, "", "", nil, nil)
	if a.LLMClient() != client {
		t.Error("LLMClient() should return same provider")
	}
}

func TestAgent_Verbose(t *testing.T) {
	client := llm.NewClient(llm.Config{APIKey: "k"})
	if !New(client, t.TempDir(), true, nil, "", "", nil, nil).Verbose() {
		t.Error("Verbose() should be true")
	}
	if New(client, t.TempDir(), false, nil, "", "", nil, nil).Verbose() {
		t.Error("Verbose() should be false")
	}
}

func TestAgent_Run_ParseErrorThenDone(t *testing.T) {
	server := scriptedServer(t,
		sseContent("1", "just text"),
		sseCommand("2", "list_dir", map[string]string{"path": "."}),
		sseCommand("3", "done", map[string]string{"summary": "ok"}),
	)
	defer server.Close()
	client := llm.NewClient(llm.Config{APIKey: "test", BaseURL: server.URL})
	workDir := t.TempDir()
	os.WriteFile(filepath.Join(workDir, "main.go"), []byte("package main"), 0644)
	a := New(client, workDir, false, nil, "", "", nil, nil)
	if err := a.Run(context.Background(), "task"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestAgent_Run_ToolFailsThenDone(t *testing.T) {
	server := scriptedServer(t,
		sseCommand("1", "read_file", map[string]string{"path": "nonexistent.txt"}),
		sseCommand("2", "list_dir", map[string]string{"path": "."}),
		sseCommand("3", "done", map[string]string{"summary": "ok"}),
	)
	defer server.Close()
	client := llm.NewClient(llm.Config{APIKey: "test", BaseURL: server.URL})
	a := New(client, t.TempDir(), false, nil, "", "", nil, nil)
	if err := a.Run(context.Background(), "task"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestAgent_Run_CompletesWithDone(t *testing.T) {
	server := scriptedServer(t,
		sseCommand("1", "list_dir", map[string]string{"path": "."}),
		sseCommand("2", "done", map[string]string{"summary": "ok"}),
	)
	defer server.Close()
	client := llm.NewClient(llm.Config{APIKey: "test", BaseURL: server.URL})
	workDir := t.TempDir()
	os.WriteFile(filepath.Join(workDir, "main.go"), []byte("package main"), 0644)
	a := New(client, workDir, false, nil, "", "", nil, nil)
	if err := a.Run(context.Background(), "test task"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestAgent_EvaluatorRejectsPrematureDone(t *testing.T) {
	// The model tries to declare victory without performing any work.
	server := scriptedServer(t, sseCommand("1", "done", map[string]string{"summary": "fake"}))
	defer server.Close()
	client := llm.NewClient(llm.Config{APIKey: "test", BaseURL: server.URL})
	a := New(client, t.TempDir(), false, nil, "", "", nil, nil)
	err := a.Run(context.Background(), "task")
	if err == nil || !strings.Contains(err.Error(), "maximum iterations") {
		t.Fatalf("premature done must be rejected, got %v", err)
	}
}

func TestAgent_SessionLogRecordsModelVisibleContext(t *testing.T) {
	server := scriptedServer(t,
		sseCommand("1", "list_dir", map[string]string{"path": "."}),
		sseCommand("2", "done", map[string]string{"summary": "ok"}),
	)
	defer server.Close()
	client := llm.NewClient(llm.Config{APIKey: "test", BaseURL: server.URL})
	a := New(client, t.TempDir(), false, nil, "", "", nil, nil)
	if err := a.Run(context.Background(), "task"); err != nil {
		t.Fatal(err)
	}
	events, err := a.recorder.Store().All()
	if err != nil {
		t.Fatal(err)
	}
	var snapshots, toolCalls, evals int
	for _, e := range events {
		switch e.Type {
		case session.TypeMessagesSnapshot:
			snapshots++
		case session.TypeToolCall:
			toolCalls++
		case session.TypeEvaluatorResult:
			evals++
		}
	}
	if snapshots < 2 || toolCalls != 1 || evals != 1 {
		t.Fatalf("event counts snapshots=%d tools=%d evals=%d; want >=2,1,1", snapshots, toolCalls, evals)
	}
	// The final main-stream context must be reconstructible.
	msgs, err := session.Replay(a.recorder.Store())
	if err != nil || len(msgs) < 2 {
		t.Fatalf("replay failed: %v, msgs=%d", err, len(msgs))
	}
}

func TestAgent_ResumeContinuesReplayedContext(t *testing.T) {
	server := scriptedServer(t,
		sseCommand("1", "list_dir", map[string]string{"path": "."}),
		sseCommand("2", "done", map[string]string{"summary": "ok"}),
	)
	defer server.Close()
	client := llm.NewClient(llm.Config{APIKey: "test", BaseURL: server.URL})
	workDir := t.TempDir()
	a := New(client, workDir, false, nil, "", "", nil, nil)
	prior := []llm.Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "original task"},
		{Role: "assistant", Content: "already worked"},
	}
	a.RestoreMessages(prior)
	if err := a.Run(context.Background(), "follow-up"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(a.messages) < len(prior)+2 {
		t.Fatalf("resumed context not preserved: %d messages", len(a.messages))
	}
	if a.messages[2].Content != "already worked" {
		t.Fatal("replayed assistant message was lost")
	}
}
