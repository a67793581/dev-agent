package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"devagent/internal/llm"
)

// NewID generates a sortable, collision-resistant session identifier.
func NewID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Recorder appends events to a Store and enforces the model-visible invariant.
type Recorder struct {
	store     Store
	sessionID string
}

func NewRecorder(store Store, sessionID string) *Recorder {
	return &Recorder{store: store, sessionID: sessionID}
}

func (r *Recorder) SessionID() string { return r.sessionID }
func (r *Recorder) Store() Store      { return r.store }

func (r *Recorder) emit(typ string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s payload: %w", typ, err)
	}
	return r.store.Append(Event{Type: typ, SessionID: r.sessionID, Payload: data})
}

func (r *Recorder) RecordSessionStart(meta map[string]any) error {
	return r.emit(TypeSessionStart, meta)
}

// StreamMain is the primary agent conversation. Auxiliary model calls (e.g.
// debug_code) use their own stream so they cannot overwrite the main snapshot.
const StreamMain = "main"

// RecordMessages appends a snapshot to the main stream. This is the
// "model-visible means logged" write path.
func (r *Recorder) RecordMessages(msgs []llm.Message) error {
	return r.RecordMessagesFor(StreamMain, msgs)
}

// RecordMessagesFor appends a snapshot to an explicitly named stream.
func (r *Recorder) RecordMessagesFor(stream string, msgs []llm.Message) error {
	return r.emit(TypeMessagesSnapshot, struct {
		Stream   string        `json:"stream"`
		Messages []llm.Message `json:"messages"`
		Count    int           `json:"count"`
	}{Stream: stream, Messages: msgs, Count: len(msgs)})
}

func (r *Recorder) RecordToolCall(name string, args map[string]string) error {
	return r.emit(TypeToolCall, struct {
		Name string            `json:"name"`
		Args map[string]string `json:"args"`
	}{Name: name, Args: args})
}

func (r *Recorder) RecordToolResult(name string, success bool, output string) error {
	return r.emit(TypeToolResult, struct {
		Name    string `json:"name"`
		Success bool   `json:"success"`
		Output  string `json:"output"`
	}{Name: name, Success: success, Output: output})
}

func (r *Recorder) RecordContextTrimmed(kept, total int) error {
	return r.emit(TypeContextTrimmed, map[string]int{"kept": kept, "total": total})
}

func (r *Recorder) RecordEvaluatorResult(passed bool, detail string) error {
	return r.emit(TypeEvaluatorResult, map[string]any{"passed": passed, "detail": detail})
}

func (r *Recorder) RecordSubAgentSpawn(task, id string) error {
	return r.emit(TypeSubAgentSpawn, map[string]string{"task": task, "id": id})
}

func (r *Recorder) RecordTaskDone(summary string) error {
	return r.emit(TypeTaskDone, map[string]string{"summary": summary})
}

func (r *Recorder) RecordSessionEnd() error {
	return r.emit(TypeSessionEnd, map[string]any{})
}

// VerifyModelVisible is the runtime guard: before any model call, the exact
// message set must be reconstructible from the append-only log. If it is not,
// the agent must fail rather than send unlogged context to the model.
func (r *Recorder) VerifyModelVisible(msgs []llm.Message) error {
	replayed, err := ReplayStream(r.store, StreamMain)
	if err != nil {
		return fmt.Errorf("replay for visibility check: %w", err)
	}
	if !reflect.DeepEqual(replayed, msgs) {
		return fmt.Errorf("%w: replay yields %d messages, model would see %d; call RecordMessages before every model request",
			ErrNotModelVisible, len(replayed), len(msgs))
	}
	return nil
}

// Replay folds the main stream into the final message set. Because snapshots
// are immutable appends, the last snapshot is the reconstructible model context.
func Replay(store Store) ([]llm.Message, error) {
	return ReplayStream(store, StreamMain)
}

// ReplayStream reconstructs a named stream. Auxiliary streams (debug, subagent)
// are independently replayable without corrupting the main conversation.
func ReplayStream(store Store, stream string) ([]llm.Message, error) {
	events, err := store.All()
	if err != nil {
		return nil, err
	}
	var msgs []llm.Message
	for _, e := range events {
		if e.Type != TypeMessagesSnapshot {
			continue
		}
		var snap struct {
			Stream   string        `json:"stream"`
			Messages []llm.Message `json:"messages"`
		}
		if err := json.Unmarshal(e.Payload, &snap); err != nil {
			return nil, fmt.Errorf("corrupt snapshot at seq %d: %w", e.Seq, err)
		}
		// Old logs without a stream field are treated as main.
		if snap.Stream == "" {
			snap.Stream = StreamMain
		}
		if snap.Stream == stream {
			msgs = snap.Messages
		}
	}
	return msgs, nil
}

// Summary is a compact view of a session for CLI listing.
type Summary struct {
	SessionID string    `json:"session_id"`
	Events    int       `json:"events"`
	Started   time.Time `json:"started"`
	Done      bool      `json:"done"`
}

func Summarize(sessionID string, store Store) (Summary, error) {
	s := Summary{SessionID: sessionID}
	events, err := store.All()
	if err != nil {
		return s, err
	}
	s.Events = len(events)
	for _, e := range events {
		if e.Type == TypeSessionStart && s.Started.IsZero() {
			s.Started = e.TS
		}
		if e.Type == TypeTaskDone {
			s.Done = true
		}
	}
	return s, nil
}
