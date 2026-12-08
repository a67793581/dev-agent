// Package session implements the append-only event stream that is the single
// source of truth for model-visible context. Harness invariant: "model-visible
// means logged" — any message sent to a model must be reconstructible from this
// stream, otherwise the runtime refuses to continue.
package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	TypeSessionStart     = "session.start"
	TypeMessagesSnapshot = "messages.snapshot"
	TypeToolCall         = "tool.call"
	TypeToolResult       = "tool.result"
	TypeContextTrimmed   = "context.trimmed"
	TypeEvaluatorResult  = "evaluator.result"
	TypeSubAgentSpawn    = "subagent.spawn"
	TypeTaskDone         = "task.done"
	TypeSessionEnd       = "session.end"
)

// ErrNotModelVisible is returned when a message set is about to be sent to a
// model but is not present in the append-only log.
var ErrNotModelVisible = errors.New("model-visible context is not fully logged")

// Event is one immutable entry in the session stream.
type Event struct {
	Seq       int64           `json:"seq"`
	TS        time.Time       `json:"ts"`
	Type      string          `json:"type"`
	SessionID string          `json:"session_id"`
	Payload   json.RawMessage `json:"payload"`
}

// Store is the append-only event storage contract. Implementations must never
// rewrite existing entries; replay derives all state by folding the stream.
type Store interface {
	Append(e Event) error
	All() ([]Event, error)
	Path() string
	Close() error
}

// JSONLStore persists events as newline-delimited JSON under a session dir.
type JSONLStore struct {
	mu   sync.Mutex
	path string
	f    *os.File
	seq  int64
}

// NewJSONLStore opens (or creates) <dir>/<sessionID>.jsonl in append mode.
func NewJSONLStore(dir, sessionID string) (*JSONLStore, error) {
	if sessionID == "" {
		sessionID = NewID()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create session dir: %w", err)
	}
	path := filepath.Join(dir, sessionID+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open session log: %w", err)
	}
	s := &JSONLStore{path: path, f: f}
	// Resume sequence from existing entries so append-only files can be resumed.
	existing, err := readAll(path)
	if err != nil {
		f.Close()
		return nil, err
	}
	if len(existing) > 0 {
		s.seq = existing[len(existing)-1].Seq
	}
	return s, nil
}

func (s *JSONLStore) Path() string { return s.path }

func (s *JSONLStore) Append(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	e.Seq = s.seq
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	data, err := json.Marshal(e)
	if err != nil {
		s.seq--
		return fmt.Errorf("marshal event: %w", err)
	}
	if _, err := s.f.Write(append(data, '\n')); err != nil {
		s.seq--
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}

func (s *JSONLStore) All() ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readAll(s.path)
}

func (s *JSONLStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	err := s.f.Close()
	s.f = nil
	return err
}

func readAll(path string) ([]Event, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open log for replay: %w", err)
	}
	defer f.Close()

	var events []Event
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Event
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("corrupt event at line %d: %w", len(events)+1, err)
		}
		events = append(events, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read log: %w", err)
	}
	return events, nil
}

// MemoryStore is an in-memory Store used in tests and by the kernel observer.
type MemoryStore struct {
	mu     sync.Mutex
	events []Event
}

func (m *MemoryStore) Append(e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.Seq = int64(len(m.events) + 1)
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	m.events = append(m.events, e)
	return nil
}
func (m *MemoryStore) All() ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Event(nil), m.events...), nil
}
func (m *MemoryStore) Path() string { return "memory://session" }
func (m *MemoryStore) Close() error { return nil }
