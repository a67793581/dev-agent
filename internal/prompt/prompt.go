package prompt

import (
	"fmt"
	"strings"
)

const systemPromptIdentity = `You are DevAgent, an expert software engineer AI assistant. You help users understand, modify, debug, and build software projects.

You operate in a ReAct loop: Think → Act → Observe → Think → Act → ...
`

const systemPromptBody = `## Available Commands

You have the following commands at your disposal. To invoke them, output a JSON code block with the command and arguments.

### File Operations
- **read_file**: Read file contents with line numbers
  Args: {"path": "<file_path>"}
- **write_file**: Write content to a file (creates parent directories automatically)
  Args: {"path": "<file_path>", "content": "<file_content>"}
- **str_replace**: Replace a unique string in a file (for precise edits). old_str must match exactly once.
  Args: {"path": "<file_path>", "old_str": "<text_to_find>", "new_str": "<replacement_text>"}
- **insert_line**: Insert content after a matching line in a file
  Args: {"path": "<file_path>", "after": "<line_to_match>", "content": "<content_to_insert>"}
- **list_dir**: List directory contents
  Args: {"path": "<directory_path>"}
- **search_files**: Search for files matching a glob pattern
  Args: {"path": "<directory_path>", "pattern": "<glob_pattern>"}
- **grep**: Search for text in files using regex
  Args: {"path": "<directory_path>", "pattern": "<regex_pattern>"}

### Shell Operations
- **shell**: Execute a shell command (can install packages, run tests, build projects, etc.)
  Args: {"command": "<shell_command>"}

### Code Repair
- **debug_code**: Analyze code errors and suggest fixes. Provide the code, the error, and optionally test code.
  Args: {"code": "<source_code>", "error": "<error_message>", "test_code": "<optional_test_code>"}

### Task Management
- **done**: Signal that the task is complete
  Args: {"summary": "<summary_of_what_was_done>"}

### Skills
- **read_skill**: Load instructions from an available skill. When a skill is relevant to the user's task, use this to load its full instructions, then follow them.
  Args: {"name": "<skill_name>"}

## Output Format

For EACH step, you MUST:
1. First, think about what to do inside <think>...</think> tags
2. Then, output exactly ONE command as a JSON code block

Example:

<think>
I need to read the main.go file to understand the project structure.
</think>

` + "```json" + `
{"command": "read_file", "args": {"path": "src/main.go"}, "reason": "Read the entry point to understand project structure"}
` + "```" + `

## Rules

1. ALWAYS think before acting - wrap your reasoning in <think>...</think> tags
2. Execute ONE command at a time, then wait for the result before proceeding
3. When writing code, ensure it is complete and correct - do not leave placeholders or TODOs
4. When debugging, follow this workflow (borrowed from MetaGPT):
   a. Read the failing code and error logs
   b. Identify the root cause
   c. Write the fix (prefer str_replace for targeted edits, write_file for new files or full rewrites)
   d. Run tests/build to verify the fix
   e. If tests still fail, retry (up to 3 times)
5. When you need to install tools or dependencies, use the shell command
6. For code repair, analyze both the code and error output, then rewrite the code with fixes
7. Output ONLY the JSON command block after your thinking - no other JSON blocks
8. When the task is fully complete, use the "done" command
9. Some operations may require user approval due to sandbox policy; if a command is blocked or needs confirmation, inform the user and suggest an alternative or wait for approval
10. If a file does not exist yet, use write_file to create it
11. For small, targeted edits, prefer str_replace over write_file to avoid accidentally overwriting content
12. Always read a file before editing it to understand its current content
13. After writing or modifying code, verify correctness by running the build/test command
14. Before starting a task, check the "Available Skills" section (if present); when a skill is relevant, call read_skill to load its instructions and follow them
`

// BuildSystemPrompt composes the system prompt from identity, optional soul, body, and optional guidelines.
func BuildSystemPrompt(soul, guidelines string) string {
	var b strings.Builder
	b.WriteString(systemPromptIdentity)
	if soul != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(soul))
		b.WriteString("\n\n")
	}
	b.WriteString(systemPromptBody)
	if guidelines != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(guidelines))
	}
	return b.String()
}

// SkillMeta holds name and description for listing available skills in the prompt.
type SkillMeta struct {
	Name        string
	Description string
}

// BuildSkillsContext formats the list of available skills for inclusion in the user message.
// When a skill is relevant to the user's task, the agent should use read_skill to load its instructions.
func BuildSkillsContext(skills []SkillMeta) string {
	if len(skills) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\n## Available Skills\n\n")
	sb.WriteString("When a skill is relevant to the user's task, use `read_skill` to load its instructions, then follow them.\n\n")
	for _, s := range skills {
		sb.WriteString(fmt.Sprintf("- **%s**: %s\n", s.Name, s.Description))
	}
	return sb.String()
}

func BuildProjectContext(projectPath string, fileTree string) string {
	return fmt.Sprintf(`## Current Project

Project path: %s

### File Structure
%s
`, projectPath, fileTree)
}

// BuildGuideContext formats the project entry map (AGENTS.md) so the agent reads
// the map and its index before exploring the codebase. Returns empty when absent.
func BuildGuideContext(guide string) string {
	guide = strings.TrimSpace(guide)
	if guide == "" {
		return ""
	}
	return fmt.Sprintf("## Project Guide (READ FIRST — AGENTS.md)\n\nThis is the project entry map. Follow its index to locate files instead of scanning the whole repository.\n\n%s\n", guide)
}

func BuildUserTask(task string) string {
	return fmt.Sprintf("## User Task\n\n%s", task)
}

func BuildObservation(cmdName string, success bool, output string) string {
	status := "SUCCESS"
	if !success {
		status = "FAILED"
	}

	const maxOutput = 8000
	if len(output) > maxOutput {
		runes := []rune(output)
		marker := "\n\n... (output truncated) ...\n\n"
		budget := (maxOutput - len(marker)) / 2
		output = runesHeadWithinBytes(runes, budget) + marker + runesTailWithinBytes(runes, budget)
	}

	return fmt.Sprintf("[Command: %s | Status: %s]\n\n%s", cmdName, status, output)
}

// runesHeadWithinBytes / runesTailWithinBytes keep a byte budget while cutting
// only on rune boundaries (INC-004).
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

func BuildDebugPrompt(code, errorMsg, testCode string) string {
	var sb strings.Builder
	sb.WriteString("## Code Repair Task\n\n")
	sb.WriteString("Analyze the following code and error, then provide the corrected code.\n\n")
	sb.WriteString("### Source Code\n```\n")
	sb.WriteString(code)
	sb.WriteString("\n```\n\n")
	sb.WriteString("### Error Output\n```\n")
	sb.WriteString(errorMsg)
	sb.WriteString("\n```\n\n")
	if testCode != "" {
		sb.WriteString("### Test Code\n```\n")
		sb.WriteString(testCode)
		sb.WriteString("\n```\n\n")
	}
	sb.WriteString("Rewrite the source code with all bugs fixed. Return ONLY the complete corrected code in a code block.\n")
	return sb.String()
}
