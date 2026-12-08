// Package toolsplugin provides the default standard tool plugin: all built-in
// tools are registered through the kernel instead of being wired in main.
package toolsplugin

import (
	"devagent/internal/kernel"
	"devagent/internal/sandbox"
	"devagent/internal/skill"
	"devagent/internal/tools"
)

// Plugin publishes a tool registry as `tools.registry`. It resolves the
// sandbox driver from the kernel, so swapping the driver needs no change here.
type Plugin struct {
	kernel.BasePlugin
	workDir    string
	dockerExec *sandbox.DockerExecutor
	skillDirs  []string
	registry   *tools.Registry
	skills     []skill.Skill
}

func New(workDir string, dockerExec *sandbox.DockerExecutor, skillDirs []string) *Plugin {
	return &Plugin{workDir: workDir, dockerExec: dockerExec, skillDirs: skillDirs}
}

func (p *Plugin) Name() string    { return "tools.builtin" }
func (p *Plugin) Version() string { return "1.0.0" }

func (p *Plugin) Register(k *kernel.Kernel) error {
	reg := tools.DefaultRegistry(p.workDir, p.dockerExec)

	// Resolve the sandbox backend from the kernel. Both the built-in Sandbox
	// and pluggable Drivers satisfy sandbox.Checker.
	if svc, ok := k.Resolve(kernel.ServiceSandboxDriver); ok {
		if checker, ok := svc.(sandbox.Checker); ok {
			reg.SetChecker(checker)
		}
	}

	skills, err := skill.Discover(p.skillDirs)
	if err != nil {
		return err
	}
	if len(skills) > 0 {
		reg.Register(tools.NewReadSkillTool(skills))
		p.skills = skills
	}

	p.registry = reg
	return k.Provide(kernel.ServiceToolRegistry, reg)
}

func (p *Plugin) Activate(k *kernel.Kernel) error {
	return k.Emit(kernel.EventPluginLoaded, map[string]any{
		"plugin": p.Name(), "tools": len(p.registry.List()),
	})
}

func (p *Plugin) Registry() *tools.Registry { return p.registry }
func (p *Plugin) Skills() []skill.Skill     { return p.skills }
