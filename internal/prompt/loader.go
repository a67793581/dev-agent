package prompt

import (
	"os"
	"path/filepath"
	"strings"
)

// maxAgentsBytes caps the injected project map so a single file cannot blow up the context.
const maxAgentsBytes = 32 * 1024

// ResolvePromptFile returns the trimmed content of the first existing prompt file.
// Lookup order: flagPath (if non-empty), projectDir/.devagent/filename, ~/.devagent/filename.
// Returns empty string if none found.
func ResolvePromptFile(flagPath, projectDir, filename string) string {
	var candidates []string
	if flagPath != "" {
		candidates = append(candidates, flagPath)
	}
	if projectDir != "" {
		candidates = append(candidates, filepath.Join(projectDir, ".devagent", filename))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".devagent", filename))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		return strings.TrimSpace(string(data))
	}
	return ""
}

// ResolveAgentsFile returns the project entry map (AGENTS.md) content.
// Lookup order: <projectDir>/AGENTS.md, <projectDir>/.devagent/AGENTS.md, ~/.devagent/AGENTS.md.
// Content larger than maxAgentsBytes is truncated with a visible marker.
func ResolveAgentsFile(projectDir string) string {
	var candidates []string
	if projectDir != "" {
		candidates = append(candidates, filepath.Join(projectDir, "AGENTS.md"))
		candidates = append(candidates, filepath.Join(projectDir, ".devagent", "AGENTS.md"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".devagent", "AGENTS.md"))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if len(data) > maxAgentsBytes {
			data = data[:maxAgentsBytes]
			return strings.TrimSpace(string(data)) + "\n\n[... AGENTS.md truncated at 32KB ...]"
		}
		return strings.TrimSpace(string(data))
	}
	return ""
}
