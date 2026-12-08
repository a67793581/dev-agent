package sandbox

import (
	"errors"
	"testing"
)

// INC-005 regression: an unavailable Docker backend must never silently fall
// back to host execution. Every tool check must be denied.
func TestDockerDriverFailClosedWhenUnavailable(t *testing.T) {
	d := NewDockerDriver(NewSandbox(&Policy{WorkDir: t.TempDir()}), nil)
	if d.Available() {
		t.Fatal("driver with nil executor must not report availability")
	}
	for _, tool := range []string{"shell", "read_file", "write_file"} {
		res := d.Check(tool, map[string]string{"command": "echo hi", "path": "x"})
		if res.Allow {
			t.Fatalf("%s was allowed with unavailable Docker backend", tool)
		}
		if !errors.Is(res.DenyErr, ErrSandboxUnavailable) {
			t.Fatalf("%s deny error = %v, want ErrSandboxUnavailable", tool, res.DenyErr)
		}
	}
}

func TestLocalDriverNilPolicyIsNotUnavailable(t *testing.T) {
	d := NewLocalDriver(nil)
	if !d.Available() {
		t.Fatal("local backend with no policy is still available")
	}
	res := d.Check("read_file", map[string]string{"path": "x"})
	if !res.Allow {
		t.Fatalf("no configured policy must allow execution: %v", res.DenyErr)
	}
}

func TestDriverImplementsChecker(t *testing.T) {
	var c Checker = NewLocalDriver(NewSandbox(&Policy{}))
	if c == nil {
		t.Fatal("driver must satisfy the Checker contract")
	}
}
