package session

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"devagent/internal/llm"
)

func TestJSONLStoreAppendReplayAndResume(t *testing.T) {
	dir := t.TempDir()
	s, err := NewJSONLStore(dir, "s1")
	if err != nil {
		t.Fatal(err)
	}
	r := NewRecorder(s, "s1")
	msgs := []llm.Message{{Role: "system", Content: "sys"}, {Role: "user", Content: "你好"}}
	if err := r.RecordMessages(msgs); err != nil {
		t.Fatal(err)
	}
	got, err := Replay(s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, msgs) {
		t.Fatalf("replayed %+v, want %+v", got, msgs)
	}
	if err := r.RecordTaskDone("ok"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Re-open and confirm append-only resume continues the sequence.
	s2, err := NewJSONLStore(dir, "s1")
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	events, err := s2.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("events = %+v, want 2 events with seq 1,2", events)
	}
	if err := s2.Append(Event{Type: TypeSessionEnd}); err != nil {
		t.Fatal(err)
	}
	events, _ = s2.All()
	if events[2].Seq != 3 {
		t.Fatalf("resumed seq = %d, want 3", events[2].Seq)
	}
}

func TestModelVisibleGuard(t *testing.T) {
	s := &MemoryStore{}
	r := NewRecorder(s, "s1")
	msgs := []llm.Message{{Role: "user", Content: "hello"}}

	// Before logging, the guard must reject — this is the invariant.
	if err := r.VerifyModelVisible(msgs); !errors.Is(err, ErrNotModelVisible) {
		t.Fatalf("VerifyModelVisible before logging = %v, want ErrNotModelVisible", err)
	}
	if err := r.RecordMessages(msgs); err != nil {
		t.Fatal(err)
	}
	if err := r.VerifyModelVisible(msgs); err != nil {
		t.Fatalf("VerifyModelVisible after logging: %v", err)
	}

	// A message set that was never logged must be rejected even if a snapshot exists.
	mutated := append([]llm.Message(nil), msgs...)
	mutated = append(mutated, llm.Message{Role: "assistant", Content: "secret unlogged"})
	if err := r.VerifyModelVisible(mutated); !errors.Is(err, ErrNotModelVisible) {
		t.Fatalf("mutated context = %v, want ErrNotModelVisible", err)
	}
}

func TestReplayIgnoresNonSnapshotEvents(t *testing.T) {
	s := &MemoryStore{}
	r := NewRecorder(s, "s1")
	_ = r.RecordSessionStart(map[string]any{"x": 1})
	_ = r.RecordToolCall("shell", map[string]string{"command": "go test"})
	_ = r.RecordToolResult("shell", true, "ok")
	msgs := []llm.Message{{Role: "user", Content: "task"}}
	_ = r.RecordMessages(msgs)
	_ = r.RecordTaskDone("done")
	got, err := Replay(s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, msgs) {
		t.Fatalf("replay = %+v, want %+v", got, msgs)
	}
}

func TestSummarize(t *testing.T) {
	s := &MemoryStore{}
	r := NewRecorder(s, "s1")
	_ = r.RecordSessionStart(map[string]any{})
	_ = r.RecordMessages(nil)
	_ = r.RecordTaskDone("ok")
	sum, err := Summarize("s1", s)
	if err != nil {
		t.Fatal(err)
	}
	if !sum.Done || sum.Events != 3 || sum.Started.IsZero() {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestSessionLogPath(t *testing.T) {
	s, err := NewJSONLStore(t.TempDir(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if filepath.Ext(s.Path()) != ".jsonl" {
		t.Fatalf("path = %s, want .jsonl", s.Path())
	}
}
