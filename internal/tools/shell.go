package tools

import (
	"bytes"
	"context"
	"devagent/internal/sandbox"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type ShellTool struct {
	workDir string
	docker  *sandbox.DockerExecutor // nil means direct execution
}

func (t *ShellTool) Name() string { return "shell" }

func (t *ShellTool) Execute(args map[string]string) Result {
	command := args["command"]
	if command == "" {
		return Result{Success: false, Output: "empty command"}
	}

	if t.docker != nil {
		return t.executeDocker(command)
	}
	return t.executeDirect(command)
}

func (t *ShellTool) executeDocker(command string) Result {
	output, exitCode, err := t.docker.Execute(command)
	output = truncateOutput(output)

	if err != nil {
		return Result{Success: false, Output: fmt.Sprintf("[docker] %v\n%s", err, output)}
	}
	if exitCode != 0 {
		return Result{Success: false, Output: fmt.Sprintf("[docker] exit code: %d\n%s", exitCode, output)}
	}
	if output == "" {
		output = "(no output)"
	}
	return Result{Success: true, Output: output}
}

func (t *ShellTool) executeDirect(command string) Result {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	cmd.Dir = t.workDir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	var sb strings.Builder
	if stdout.Len() > 0 {
		sb.WriteString(stdout.String())
	}
	if stderr.Len() > 0 {
		if sb.Len() > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString("[stderr]\n")
		sb.WriteString(stderr.String())
	}

	output := truncateOutput(sb.String())

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return Result{Success: false, Output: fmt.Sprintf("command timed out after 5 minutes\n%s", output)}
		}
		return Result{Success: false, Output: fmt.Sprintf("exit code: %v\n%s", err, output)}
	}

	if output == "" {
		output = "(no output)"
	}
	return Result{Success: true, Output: output}
}

// truncateOutput keeps the head and tail of long output within a byte budget.
// INC-004: the budget is measured in bytes, but slicing must happen on rune
// boundaries so a multi-byte UTF-8 character is never cut in half.
func truncateOutput(output string) string {
	const maxLen = 16000
	if len(output) <= maxLen {
		return output
	}
	runes := []rune(output)
	marker := "\n\n... (output truncated) ...\n\n"
	budget := (maxLen - len(marker)) / 2
	head := runesHeadWithinBytes(runes, budget)
	tail := runesTailWithinBytes(runes, budget)
	return head + marker + tail
}

// runesHeadWithinBytes returns the longest prefix of rs whose byte length is <= limit.
func runesHeadWithinBytes(rs []rune, limit int) string {
	var b strings.Builder
	for _, r := range rs {
		n := len(string(r))
		if b.Len()+n > limit {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// runesTailWithinBytes returns the longest suffix of rs whose byte length is <= limit.
func runesTailWithinBytes(rs []rune, limit int) string {
	var b strings.Builder
	for i := len(rs) - 1; i >= 0; i-- {
		n := len(string(rs[i]))
		if b.Len()+n > limit {
			break
		}
		b.WriteRune(rs[i])
	}
	out := []rune(b.String())
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}

type GrepTool struct {
	workDir string
}

func (t *GrepTool) Name() string { return "grep" }

func (t *GrepTool) Execute(args map[string]string) Result {
	pattern := args["pattern"]
	if pattern == "" {
		return Result{Success: false, Output: "empty pattern"}
	}

	path := args["path"]
	if path == "" || path == "." {
		path = t.workDir
	}

	shell := &ShellTool{workDir: t.workDir}
	// INC-002: pattern and path are attacker-controlled (LLM output). Quote them
	// with shellQuote so embedded quotes cannot break out into extra commands.
	qPattern := shellQuote(pattern)
	qPath := shellQuote(path)
	grepCmd := fmt.Sprintf("rg --no-heading -n --max-count=100 %s %s 2>/dev/null || grep -rn --max-count=100 %s %s 2>/dev/null",
		qPattern, qPath, qPattern, qPath)
	return shell.Execute(map[string]string{"command": grepCmd})
}

// shellQuote wraps s in single quotes for POSIX shells and escapes any embedded
// single quote, so an argument cannot terminate its own quoting and inject
// additional shell commands.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type DoneTool struct{}

func (t *DoneTool) Name() string { return "done" }

func (t *DoneTool) Execute(args map[string]string) Result {
	summary := args["summary"]
	if summary == "" {
		summary = "Task completed."
	}
	return Result{Success: true, Output: summary}
}
