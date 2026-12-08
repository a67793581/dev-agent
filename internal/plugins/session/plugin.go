// Package sessionplugin publishes the append-only session log as a kernel
// service. It owns the log file lifecycle and closes it on Deactivate.
package sessionplugin

import (
	"devagent/internal/kernel"
	"devagent/internal/session"
)

type Plugin struct {
	kernel.BasePlugin
	recorder *session.Recorder
}

// New creates the default standard JSONL session plugin.
func New(dir, sessionID string) (*Plugin, error) {
	store, err := session.NewJSONLStore(dir, sessionID)
	if err != nil {
		return nil, err
	}
	if sessionID == "" {
		sessionID = session.NewID()
	}
	return &Plugin{recorder: session.NewRecorder(store, sessionID)}, nil
}

// NewWithStore allows tests to use an in-memory or custom store.
func NewWithStore(store session.Store, sessionID string) *Plugin {
	return &Plugin{recorder: session.NewRecorder(store, sessionID)}
}

func (p *Plugin) Name() string    { return "session.jsonl" }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	return k.Provide(kernel.ServiceSessionLog, p.recorder)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return p.recorder.RecordSessionStart(map[string]any{
		"session_id": p.recorder.SessionID(),
		"plugin":     p.Name(),
	})
}

func (p *Plugin) Deactivate(k *kernel.Kernel) error {
	_ = p.recorder.RecordSessionEnd()
	return p.recorder.Store().Close()
}

func (p *Plugin) Recorder() *session.Recorder { return p.recorder }
