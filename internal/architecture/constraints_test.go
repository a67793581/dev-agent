// Package architecture contains executable architecture constraints.
// These tests turn the dependency rules documented in docs/ARCHITECTURE.md
// into mechanical checks: a violation fails `go test ./...`.
package architecture

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const modulePath = "devagent"

// leafPackages must not import any other internal package. They are the
// bottom of the dependency graph and must stay independent.
var leafPackages = map[string]bool{
	"sandbox": true,
	"llm":     true,
	"parser":  true,
	"prompt":  true,
	"skill":   true,
	"config":  true,
}

// collectInternalDeps parses all non-test Go files under internal/<pkg> and
// returns the set of internal packages it imports.
func collectInternalDeps(t *testing.T, root, pkg string) map[string]bool {
	t.Helper()
	dir := filepath.Join(root, "internal", pkg)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	deps := make(map[string]bool)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if p == modulePath {
				deps["<root>"] = true
				continue
			}
			if strings.HasPrefix(p, modulePath+"/internal/") {
				deps[strings.TrimPrefix(p, modulePath+"/internal/")] = true
			}
		}
	}
	return deps
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestSandboxIsBottomLayer(t *testing.T) {
	root := filepath.Join("..", "..")
	deps := collectInternalDeps(t, root, "sandbox")
	if len(deps) != 0 {
		t.Errorf("internal/sandbox must not import other internal packages; found: %v", sortedKeys(deps))
	}
}

func TestLeafPackagesStayIndependent(t *testing.T) {
	root := filepath.Join("..", "..")
	for pkg := range leafPackages {
		deps := collectInternalDeps(t, root, pkg)
		if len(deps) != 0 {
			t.Errorf("internal/%s is a leaf package and must not import other internal packages; found: %v", pkg, sortedKeys(deps))
		}
	}
}

// toolsAllowedDeps captures the real architecture: the read_skill tool needs
// the leaf skill package, and tool execution is guarded by sandbox.
var toolsAllowedDeps = map[string]bool{"sandbox": true, "skill": true}

func TestToolsOnlyDependsOnAllowedPackages(t *testing.T) {
	root := filepath.Join("..", "..")
	deps := collectInternalDeps(t, root, "tools")
	for _, d := range sortedKeys(deps) {
		if !toolsAllowedDeps[d] {
			t.Errorf("internal/tools may only import sandbox and skill; found dependency on %q", d)
		}
	}
}

func TestNoInternalPackageImportsRootMain(t *testing.T) {
	root := filepath.Join("..", "..")
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		deps := collectInternalDeps(t, root, e.Name())
		if deps["<root>"] {
			t.Errorf("internal/%s must not import the root main package", e.Name())
		}
	}
}

func TestArchitectureDocExists(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, rel := range []string{
		filepath.Join("AGENTS.md"),
		filepath.Join("docs", "ARCHITECTURE.md"),
		filepath.Join("docs", "AGENT-INDEX.md"),
		filepath.Join("docs", "INCIDENTS.md"),
		filepath.Join("docs", "decisions", "0002-everything-is-a-plugin.md"),
	} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("information layer file %s is missing: %v", rel, err)
		}
	}
}

// --- Plugin architecture invariants (ADR-0002) -------------------------

// The microkernel must have zero internal dependencies. If it imports a
// concrete capability, "everything is a plugin" is already broken.
func TestKernelIsPure(t *testing.T) {
	root := filepath.Join("..", "..")
	deps := collectInternalDeps(t, root, "kernel")
	if len(deps) != 0 {
		t.Errorf("internal/kernel must be pure (stdlib only); found: %v", sortedKeys(deps))
	}
}

var standardPlugins = []string{
	"plugins/llm", "plugins/tools", "plugins/sandbox", "plugins/session",
	"plugins/contextpolicy", "plugins/evaluator", "plugins/subagent", "plugins/loop",
}

func TestEveryPluginDependsOnKernel(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, p := range standardPlugins {
		deps := collectInternalDeps(t, root, p)
		if !deps["kernel"] {
			t.Errorf("internal/%s does not use the kernel; it is not a plugin", p)
		}
	}
}

func TestMainAssemblesThroughKernel(t *testing.T) {
	root := filepath.Join("..", "..")
	src, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(src)
	if !strings.Contains(code, "kernel.New()") {
		t.Error("main.go must create a microkernel")
	}
	if !strings.Contains(code, ".Use(") {
		t.Error("main.go must install capabilities via kernel.Use")
	}
	if strings.Contains(code, "agent.New(") {
		t.Error("main.go must not bypass the kernel with the legacy agent.New constructor")
	}
}

func TestAgentProductionPathResolvesFromKernel(t *testing.T) {
	root := filepath.Join("..", "..")
	src, err := os.ReadFile(filepath.Join(root, "internal", "agent", "agent.go"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(src)
	if !strings.Contains(code, "func NewFromKernel") {
		t.Error("agent must expose a kernel-only construction path")
	}
	for _, svc := range []string{
		"ServiceLLMProvider", "ServiceToolRegistry", "ServiceSessionLog",
		"ServiceContextPolicy", "ServiceEvaluator", "ServiceLoopStrategy",
	} {
		if !strings.Contains(code, "kernel."+svc) {
			t.Errorf("agent production path does not resolve %s from the kernel", svc)
		}
	}
}
