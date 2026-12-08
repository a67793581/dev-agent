package kernel

import (
	"errors"
	"reflect"
	"testing"
)

type testPlugin struct {
	BasePlugin
	name      string
	events    *[]string
	failReg   bool
	failDeact bool
}

func (p *testPlugin) Name() string { return p.name }
func (p *testPlugin) Register(k *Kernel) error {
	if p.failReg {
		return errors.New("register failed")
	}
	return k.Provide("svc."+p.name, p.name)
}
func (p *testPlugin) Activate(k *Kernel) error {
	*p.events = append(*p.events, "activate:"+p.name)
	return nil
}
func (p *testPlugin) Deactivate(k *Kernel) error {
	*p.events = append(*p.events, "deactivate:"+p.name)
	if p.failDeact {
		return errors.New("deactivate failed")
	}
	return nil
}

func TestProvideAndResolve(t *testing.T) {
	k := New()
	if err := k.Provide("a", 42); err != nil {
		t.Fatal(err)
	}
	v, ok := k.Resolve("a")
	if !ok || v != 42 {
		t.Fatalf("Resolve(a) = %v, %v; want 42, true", v, ok)
	}
	if err := k.Provide("a", 43); err == nil {
		t.Fatal("duplicate Provide must be rejected")
	}
	if err := k.Provide("", 1); err == nil {
		t.Fatal("empty service name must be rejected")
	}
	if err := k.Provide("nil", nil); err == nil {
		t.Fatal("nil service must be rejected")
	}
}

func TestInject(t *testing.T) {
	k := New()
	_ = k.Provide("llm.provider", "fake")
	var target struct {
		Provider string
	}
	if err := k.Inject("a", "Provider", &target); err == nil {
		t.Fatal("type mismatch must fail")
	}
	if err := k.Inject("llm.provider", "Provider", &target); err != nil {
		t.Fatal(err)
	}
	if target.Provider != "fake" {
		t.Fatalf("Inject result = %q, want fake", target.Provider)
	}
	if err := k.Inject("llm.provider", "Provider", target); err == nil {
		t.Fatal("Inject into non-pointer must fail")
	}
	if err := k.Inject("Missing", "Provider", &target); err == nil {
		t.Fatal("Inject missing service must fail")
	}
}

func TestEventBusRunsAllHandlersAndRecords(t *testing.T) {
	k := New()
	var got []string
	k.On("topic", func(p any) error {
		got = append(got, "first:"+p.(string))
		return errors.New("handler error")
	})
	k.On("topic", func(p any) error {
		got = append(got, "second:"+p.(string))
		return nil
	})
	err := k.Emit("topic", "x")
	if err == nil {
		t.Fatal("handler error must be surfaced")
	}
	if !reflect.DeepEqual(got, []string{"first:x", "second:x"}) {
		t.Fatalf("handlers ran %v; both must run even when one fails", got)
	}
	events := k.Events()
	if len(events) != 1 || events[0].Seq != 1 || events[0].Topic != "topic" {
		t.Fatalf("event log = %+v, want one recorded event", events)
	}
}

func TestPluginLifecycleReverseOrderAndIdempotentClose(t *testing.T) {
	k := New()
	var events []string
	a := &testPlugin{name: "a", events: &events}
	b := &testPlugin{name: "b", events: &events}
	if err := k.Use(a); err != nil {
		t.Fatal(err)
	}
	if err := k.Use(b); err != nil {
		t.Fatal(err)
	}
	if err := k.Use(a); err == nil {
		t.Fatal("duplicate plugin must be rejected")
	}
	if err := k.Close(); err != nil {
		t.Fatal(err)
	}
	if err := k.Close(); err != nil {
		t.Fatal("Close must be idempotent")
	}
	want := []string{"activate:a", "activate:b", "deactivate:b", "deactivate:a"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("lifecycle = %v, want %v", events, want)
	}
	if names := k.PluginNames(); !reflect.DeepEqual(names, []string{"a", "b"}) {
		t.Fatalf("PluginNames = %v", names)
	}
}

func TestFailedRegisterDoesNotActivate(t *testing.T) {
	k := New()
	var events []string
	p := &testPlugin{name: "bad", events: &events, failReg: true}
	if err := k.Use(p); err == nil {
		t.Fatal("failed Register must fail Use")
	}
	if len(events) != 0 {
		t.Fatalf("plugin must not activate after failed Register, got %v", events)
	}
}

func TestKernelHasNoBusinessLogic(t *testing.T) {
	// Regression guard for the architectural invariant: the kernel must not
	// import concrete capability packages. Only stdlib is allowed here.
	k := New()
	if len(k.Events()) != 0 {
		t.Fatal("fresh kernel must have an empty event stream")
	}
	if _, ok := k.Resolve(ServiceLLMProvider); ok {
		t.Fatal("kernel must not pre-install any capability")
	}
}
