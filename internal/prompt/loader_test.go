package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePromptFile_FlagPathWins(t *testing.T) {
	dir := t.TempDir()
	flagPath := filepath.Join(dir, "flag.md")
	if err := os.WriteFile(flagPath, []byte("from-flag"), 0644); err != nil {
		t.Fatal(err)
	}
	projectDir := t.TempDir()
	projectFile := filepath.Join(projectDir, ".devagent", "SOUL.md")
	if err := os.MkdirAll(filepath.Dir(projectFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte("from-project"), 0644); err != nil {
		t.Fatal(err)
	}
	got := ResolvePromptFile(flagPath, projectDir, "SOUL.md")
	if got != "from-flag" {
		t.Errorf("ResolvePromptFile(flagPath, projectDir, SOUL.md) = %q, want %q", got, "from-flag")
	}
}

func TestResolvePromptFile_ProjectFallback(t *testing.T) {
	projectDir := t.TempDir()
	projectFile := filepath.Join(projectDir, ".devagent", "SOUL.md")
	if err := os.MkdirAll(filepath.Dir(projectFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte("from-project"), 0644); err != nil {
		t.Fatal(err)
	}
	got := ResolvePromptFile("", projectDir, "SOUL.md")
	if got != "from-project" {
		t.Errorf("ResolvePromptFile(empty, projectDir, SOUL.md) = %q, want %q", got, "from-project")
	}
}

func TestResolvePromptFile_MissingReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	nonexistent := filepath.Join(dir, "nonexistent.md")
	got := ResolvePromptFile(nonexistent, dir, "SOUL.md")
	if got != "" {
		t.Errorf("ResolvePromptFile(nonexistent, ...) = %q, want empty", got)
	}
}

func TestResolvePromptFile_TrimSpace(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "soul.md")
	if err := os.WriteFile(f, []byte("  \n  hello world  \n  "), 0644); err != nil {
		t.Fatal(err)
	}
	got := ResolvePromptFile(f, "", "SOUL.md")
	if got != "hello world" {
		t.Errorf("ResolvePromptFile(...) = %q, want %q (trimmed)", got, "hello world")
	}
}

func TestResolvePromptFile_EmptyProjectDir(t *testing.T) {
	got := ResolvePromptFile("", "", "SOUL.md")
	if got != "" {
		t.Errorf("ResolvePromptFile(empty, empty, SOUL.md) = %q, want empty", got)
	}
}

func TestResolveAgentsFile_RootWins(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("  root-map  "), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".devagent"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".devagent", "AGENTS.md"), []byte("fallback-map"), 0644); err != nil {
		t.Fatal(err)
	}
	got := ResolveAgentsFile(dir)
	if got != "root-map" {
		t.Errorf("ResolveAgentsFile() = %q, want %q (root should win)", got, "root-map")
	}
}

func TestResolveAgentsFile_DevagentFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".devagent"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".devagent", "AGENTS.md"), []byte("fallback-map"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := ResolveAgentsFile(dir); got != "fallback-map" {
		t.Errorf("ResolveAgentsFile() = %q, want %q", got, "fallback-map")
	}
}

func TestResolveAgentsFile_MissingReturnsEmpty(t *testing.T) {
	if got := ResolveAgentsFile(t.TempDir()); got != "" {
		t.Errorf("ResolveAgentsFile(no file) = %q, want empty", got)
	}
}

func TestResolveAgentsFile_TruncatesOversizedMap(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x", maxAgentsBytes+1000)
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(big), 0644); err != nil {
		t.Fatal(err)
	}
	got := ResolveAgentsFile(dir)
	if !strings.Contains(got, "truncated") {
		t.Error("oversized AGENTS.md should be marked as truncated")
	}
	if len(got) > maxAgentsBytes+100 {
		t.Errorf("truncated map too long: %d bytes", len(got))
	}
}
