// Package kernel is the plugin microkernel of devagent.
//
// Design invariants (Harness ADR-0002):
//   - The kernel contains no business logic: it only provides a service registry,
//     an event bus, and plugin lifecycle management.
//   - Every capability (LLM, tools, sandbox, session log, context strategy,
//     loop, evaluator) is provided by a plugin. Nothing is hardcoded in main.
//   - Deactivation runs in reverse order and is idempotent, so plugin side
//     effects (containers, file handles, goroutines) are reversible.
package kernel

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
)

// Handler handles an event emitted on the bus.
type Handler func(payload any) error

// Plugin is the universal extension unit. Every capability in devagent is a
// Plugin. Register publishes services; Activate wires observers/starts
// background work; Deactivate undoes Activate's side effects.
type Plugin interface {
	Name() string
	Version() string
	Register(k *Kernel) error
	Activate(k *Kernel) error
	Deactivate(k *Kernel) error
}

// BasePlugin supplies no-op defaults so concrete plugins only override what
// they need. Embedding it keeps plugins small.
type BasePlugin struct{}

func (BasePlugin) Version() string          { return "1.0.0" }
func (BasePlugin) Activate(*Kernel) error   { return nil }
func (BasePlugin) Deactivate(*Kernel) error { return nil }

// Kernel is the microkernel: a typed-ish service registry, an event bus, and
// an ordered plugin lifecycle. It is safe for concurrent use.
type Kernel struct {
	mu       sync.RWMutex
	services map[string]any
	handlers map[string][]Handler
	plugins  []Plugin
	active   []Plugin
	events   []RecordedEvent
	closed   bool
}

// RecordedEvent is an entry in the kernel's in-memory observable event log.
type RecordedEvent struct {
	Seq     int    `json:"seq"`
	Topic   string `json:"topic"`
	Payload any    `json:"payload"`
}

// New creates an empty microkernel.
func New() *Kernel {
	return &Kernel{
		services: make(map[string]any),
		handlers: make(map[string][]Handler),
	}
}

// Provide publishes a service under name. Duplicate names are rejected so a
// plugin cannot silently shadow another plugin's capability.
func (k *Kernel) Provide(name string, service any) error {
	if name == "" {
		return errors.New("kernel: empty service name")
	}
	if service == nil {
		return fmt.Errorf("kernel: nil service for %q", name)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, exists := k.services[name]; exists {
		return fmt.Errorf("kernel: service %q already provided", name)
	}
	k.services[name] = service
	return nil
}

// Resolve returns the service published under name.
func (k *Kernel) Resolve(name string) (any, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	s, ok := k.services[name]
	return s, ok
}

// MustResolve returns the service or panics. Use it only for invariant services
// whose absence means a programming error, not a runtime condition.
func (k *Kernel) MustResolve(name string) any {
	s, ok := k.Resolve(name)
	if !ok {
		panic(fmt.Sprintf("kernel: required service %q not registered", name))
	}
	return s
}

// Inject sets a struct field from a registered service using reflection.
// serviceName and fieldName are deliberately separate: a field named `LLM`
// can be injected from service `llm.provider` without renaming either side.
// It lets plugins declare dependencies without importing each other.
func (k *Kernel) Inject(serviceName, fieldName string, target any) error {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return errors.New("kernel: Inject target must be a non-nil pointer")
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return errors.New("kernel: Inject target must point to a struct")
	}
	f := v.FieldByName(fieldName)
	if !f.IsValid() || !f.CanSet() {
		return fmt.Errorf("kernel: field %q is not settable", fieldName)
	}
	svc, ok := k.Resolve(serviceName)
	if !ok {
		return fmt.Errorf("kernel: service %q not registered", serviceName)
	}
	val := reflect.ValueOf(svc)
	if !val.Type().AssignableTo(f.Type()) {
		return fmt.Errorf("kernel: service %q has type %s, field needs %s", serviceName, val.Type(), f.Type())
	}
	f.Set(val)
	return nil
}

// On subscribes handler to topic. Multiple handlers run in registration order.
func (k *Kernel) On(topic string, h Handler) {
	if h == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.handlers[topic] = append(k.handlers[topic], h)
}

// Emit dispatches payload to all handlers of topic and appends the event to the
// in-memory log. Handler errors are aggregated; every handler still runs.
func (k *Kernel) Emit(topic string, payload any) error {
	k.mu.RLock()
	handlers := append([]Handler(nil), k.handlers[topic]...)
	k.mu.RUnlock()

	k.mu.Lock()
	k.events = append(k.events, RecordedEvent{Seq: len(k.events) + 1, Topic: topic, Payload: payload})
	k.mu.Unlock()

	var errs []error
	for _, h := range handlers {
		if err := h(payload); err != nil {
			errs = append(errs, fmt.Errorf("handler on %q: %w", topic, err))
		}
	}
	return errors.Join(errs...)
}

// Events returns a snapshot of the recorded event stream.
func (k *Kernel) Events() []RecordedEvent {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return append([]RecordedEvent(nil), k.events...)
}

// Use registers and activates a plugin. Registration order is preserved for
// activation; deactivation happens in reverse order.
func (k *Kernel) Use(p Plugin) error {
	if p == nil {
		return errors.New("kernel: nil plugin")
	}
	if p.Name() == "" {
		return errors.New("kernel: plugin has empty name")
	}
	k.mu.Lock()
	if k.closed {
		k.mu.Unlock()
		return errors.New("kernel: cannot use plugin after close")
	}
	for _, existing := range k.plugins {
		if existing.Name() == p.Name() {
			k.mu.Unlock()
			return fmt.Errorf("kernel: plugin %q already installed", p.Name())
		}
	}
	k.plugins = append(k.plugins, p)
	k.mu.Unlock()

	if err := p.Register(k); err != nil {
		return fmt.Errorf("register plugin %q: %w", p.Name(), err)
	}
	if err := p.Activate(k); err != nil {
		return fmt.Errorf("activate plugin %q: %w", p.Name(), err)
	}
	k.mu.Lock()
	k.active = append(k.active, p)
	k.mu.Unlock()
	return nil
}

// PluginNames returns installed plugin names in registration order.
func (k *Kernel) PluginNames() []string {
	k.mu.RLock()
	defer k.mu.RUnlock()
	names := make([]string, 0, len(k.plugins))
	for _, p := range k.plugins {
		names = append(names, p.Name())
	}
	sort.Strings(names)
	return names
}

// Close deactivates plugins in reverse order. It is idempotent.
func (k *Kernel) Close() error {
	k.mu.Lock()
	if k.closed {
		k.mu.Unlock()
		return nil
	}
	k.closed = true
	active := append([]Plugin(nil), k.active...)
	k.active = nil
	k.mu.Unlock()

	var errs []error
	for i := len(active) - 1; i >= 0; i-- {
		if err := active[i].Deactivate(k); err != nil {
			errs = append(errs, fmt.Errorf("deactivate plugin %q: %w", active[i].Name(), err))
		}
	}
	return errors.Join(errs...)
}
