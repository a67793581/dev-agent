package sandbox

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// ValidatePath ensures targetPath (relative to workDir or absolute) resolves inside workDir.
// It uses path relativity to detect escape so that non-existent paths (e.g. new files) are allowed.
// Optionally respects PathPolicy deny/allow lists.
// INC-003: symlinks are resolved on the deepest existing prefix before the
// containment check, so a link inside workDir cannot point the path outside.
func ValidatePath(workDir, targetPath string, pathPolicy *PathPolicy) error {
	resolved := resolvePath(workDir, targetPath)
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return fmt.Errorf("workDir: %w", err)
	}
	absResolved, err := filepath.Abs(resolved)
	if err != nil {
		return fmt.Errorf("path %q: %w", targetPath, err)
	}

	// Canonicalize both sides: resolve symlinks on the deepest existing prefix
	// and append any non-existent tail components. This keeps new-file paths
	// working while catching symlink-based escapes.
	canonicalWork := resolveSymlinksInPath(absWork)
	canonicalTarget := resolveSymlinksInPath(absResolved)

	// Rel(workDir, target) must not escape (no ".." prefix)
	rel, err := filepath.Rel(canonicalWork, canonicalTarget)
	if err != nil {
		return fmt.Errorf("path %q escapes sandbox (workDir: %s)", targetPath, absWork)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		// Allow if in allow_outside_workdir
		if pathPolicy != nil && len(pathPolicy.AllowOutsideWorkdir) > 0 {
			for _, allowed := range pathPolicy.AllowOutsideWorkdir {
				allowedAbs := expandHome(allowed)
				allowedAbs, _ = filepath.Abs(allowedAbs)
				allowedAbs = resolveSymlinksInPath(allowedAbs)
				if allowedAbs != "" && (canonicalTarget == allowedAbs || strings.HasPrefix(canonicalTarget, allowedAbs+string(filepath.Separator))) {
					return nil
				}
			}
		}
		return fmt.Errorf("path %q escapes sandbox (workDir: %s)", targetPath, absWork)
	}
	// Deny sensitive paths even inside workDir (e.g. project contains /etc symlink)
	if pathPolicy != nil && len(pathPolicy.Deny) > 0 {
		for _, deny := range pathPolicy.Deny {
			denyAbs := expandHome(deny)
			denyAbs, _ = filepath.Abs(denyAbs)
			denyAbs = resolveSymlinksInPath(denyAbs)
			if denyAbs != "" && (canonicalTarget == denyAbs || strings.HasPrefix(canonicalTarget, denyAbs+string(filepath.Separator))) {
				return fmt.Errorf("path %q is denied by policy", targetPath)
			}
		}
	}
	return nil
}

// resolveSymlinksInPath resolves symlinks for the deepest existing ancestor of
// p, then re-appends the non-existent tail. This lets callers validate paths to
// files that do not exist yet while still reflecting symlinks in the existing
// part of the path (INC-003).
func resolveSymlinksInPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	candidate := abs
	var tail []string
	for {
		_, statErr := os.Lstat(candidate)
		if statErr == nil {
			resolved, evalErr := filepath.EvalSymlinks(candidate)
			if evalErr != nil {
				return abs
			}
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return abs
		}
		tail = append(tail, filepath.Base(candidate))
		candidate = parent
	}
}

func resolvePath(workDir, p string) string {
	if p == "" || p == "." {
		return workDir
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(workDir, p)
}

func expandHome(p string) string {
	if p == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Printf("sandbox: cannot expand ~ (UserHomeDir: %v), skipping path", err)
			return ""
		}
		return home
	}
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Printf("sandbox: cannot expand ~ (UserHomeDir: %v), skipping path %q", err, p)
			return ""
		}
		return filepath.Join(home, p[2:])
	}
	return p
}
