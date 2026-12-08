// Package sandboxplugin provides the default standard sandbox backend plugins.
// The Docker plugin owns container lifecycle and tears it down on Deactivate —
// this is the "reversible side effects" property of the microkernel.
package sandboxplugin

import (
	"devagent/internal/kernel"
	"devagent/internal/sandbox"
)

// Plugin publishes a sandbox.Driver as `sandbox.driver`.
type Plugin struct {
	kernel.BasePlugin
	driver sandbox.Driver
}

func NewLocal(sb *sandbox.Sandbox) *Plugin {
	return &Plugin{driver: sandbox.NewLocalDriver(sb)}
}

func NewDocker(sb *sandbox.Sandbox, exec *sandbox.DockerExecutor) *Plugin {
	return &Plugin{driver: sandbox.NewDockerDriver(sb, exec)}
}

func NewWithDriver(d sandbox.Driver) *Plugin { return &Plugin{driver: d} }

func (p *Plugin) Name() string { return "sandbox." + p.driver.Name() }
func (p *Plugin) Version() string {
	return "1.0.0"
}

func (p *Plugin) Register(k *kernel.Kernel) error {
	return k.Provide(kernel.ServiceSandboxDriver, p.driver)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]any{
		"plugin": p.Name(), "available": p.driver.Available(),
	})
}

// Deactivate stops the Docker container (or no-ops for local). Reversed
// lifecycle guarantees this runs before the kernel is considered closed.
func (p *Plugin) Deactivate(k *kernel.Kernel) error {
	return p.driver.Close()
}

func (p *Plugin) Driver() sandbox.Driver { return p.driver }
