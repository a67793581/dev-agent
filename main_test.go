package main

import (
	"strings"
	"testing"

	"devagent/internal/sandbox"
)

func boolPtr(b bool) *bool { return &b }

// INC-008: a fresh checkout has no sandbox.yaml, so Docker sits at its default
// (enabled). If "auto" treated that default as an explicit request, every machine
// without a running Docker daemon would fail to start. These cases pin down the
// distinction between "explicitly enabled" and "left at default".
func TestResolveDriverName(t *testing.T) {
	cases := []struct {
		name     string
		flag     string
		enabled  *bool
		dockerOK bool
		want     string
	}{
		{"explicit local passes through", "local", nil, true, "local"},
		{"explicit docker passes through even if unavailable", "docker", nil, false, "docker"},
		{"auto + explicitly enabled + available", "auto", boolPtr(true), true, "docker"},
		{"auto + explicitly enabled + unavailable fails closed", "auto", boolPtr(true), false, "docker"},
		{"auto + explicitly disabled", "auto", boolPtr(false), true, "local"},
		{"auto + default + available", "auto", nil, true, "docker"},
		{"auto + default + unavailable falls back to local", "auto", nil, false, "local"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := resolveDriverName(c.flag, sandbox.DockerConfig{Enabled: c.enabled}, c.dockerOK)
			if got != c.want {
				t.Fatalf("resolveDriverName(%q, enabled=%v, dockerOK=%v) = %q, want %q",
					c.flag, c.enabled, c.dockerOK, got, c.want)
			}
		})
	}
}

func TestMaskSecret(t *testing.T) {
	if got := maskSecret(""); got != "" {
		t.Errorf("maskSecret(\"\") = %q, want empty", got)
	}
	if got := maskSecret("short"); got != "*****" {
		t.Errorf("maskSecret(short) = %q, want *****", got)
	}
	got := maskSecret("sk-abcdefghijklmnop")
	if !strings.HasPrefix(got, "sk-a") || !strings.HasSuffix(got, "mnop") {
		t.Errorf("maskSecret keeps head and tail, got %q", got)
	}
	if strings.Contains(got, "efghijkl") {
		t.Errorf("maskSecret leaked the middle of the key: %q", got)
	}
}
