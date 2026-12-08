package sandbox

import (
	"errors"
	"fmt"
)

// ErrSandboxUnavailable is returned when a configured execution backend is not
// available. With fail-closed semantics this blocks execution rather than
// silently falling back to the host shell (see INC-005).
var ErrSandboxUnavailable = errors.New("sandbox backend unavailable (fail-closed: set -sandbox-driver=local to opt into host execution)")

// Driver is the pluggable sandbox execution backend contract. The agent loop
// only knows this interface; the concrete backend is supplied by a plugin.
type Driver interface {
	Name() string
	Available() bool
	Check(toolName string, args map[string]string) CheckResult
	Close() error
}

// Checker is the narrow policy-check interface used by the tool registry.
// Both Sandbox and Driver satisfy it, keeping the registry backend-agnostic.
type Checker interface {
	Check(toolName string, args map[string]string) CheckResult
}

// LocalDriver executes on the host with policy checks only. It is the default
// standard plugin backend and is explicitly selectable, never a silent fallback.
type LocalDriver struct {
	sb *Sandbox
}

func NewLocalDriver(sb *Sandbox) *LocalDriver { return &LocalDriver{sb: sb} }

func (d *LocalDriver) Name() string    { return "local" }
func (d *LocalDriver) Available() bool { return true } // host execution is always available

func (d *LocalDriver) Check(toolName string, args map[string]string) CheckResult {
	// A nil policy means "no policy configured", not "backend unavailable".
	// Fail-closed applies to an explicitly configured but unavailable backend
	// (DockerDriver), not to the absence of a policy object.
	if d.sb == nil {
		return CheckResult{Allow: true}
	}
	return d.sb.Check(toolName, args)
}
func (d *LocalDriver) Close() error { return nil }

// DockerDriver runs shell commands inside a Docker container. If the container
// is unavailable, every check is denied: no implicit host fallback.
type DockerDriver struct {
	sb   *Sandbox
	exec *DockerExecutor
}

func NewDockerDriver(sb *Sandbox, exec *DockerExecutor) *DockerDriver {
	return &DockerDriver{sb: sb, exec: exec}
}

func (d *DockerDriver) Name() string    { return "docker" }
func (d *DockerDriver) Available() bool { return d.exec != nil && DockerAvailable() }

func (d *DockerDriver) Check(toolName string, args map[string]string) CheckResult {
	if !d.Available() {
		return CheckResult{Allow: false, DenyErr: fmt.Errorf("%w: docker container not running", ErrSandboxUnavailable)}
	}
	if d.sb == nil {
		return CheckResult{Allow: true}
	}
	return d.sb.Check(toolName, args)
}

func (d *DockerDriver) Close() error {
	if d.exec != nil {
		d.exec.Stop()
	}
	return nil
}

// Compile-time contract checks.
var (
	_ Driver  = (*LocalDriver)(nil)
	_ Driver  = (*DockerDriver)(nil)
	_ Checker = (*Sandbox)(nil)
	_ Checker = (*LocalDriver)(nil)
	_ Checker = (*DockerDriver)(nil)
)
