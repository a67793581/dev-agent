package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"devagent/internal/contextpolicy"
	"devagent/internal/evaluator"
	"devagent/internal/kernel"
	"devagent/internal/llm"
	"devagent/internal/loop"
	"devagent/internal/parser"
	"devagent/internal/prompt"
	"devagent/internal/sandbox"
	"devagent/internal/session"
	"devagent/internal/skill"
	"devagent/internal/tools"

	ctxplugin "devagent/internal/plugins/contextpolicy"
	evalplugin "devagent/internal/plugins/evaluator"
	llmplugin "devagent/internal/plugins/llm"
	loopplugin "devagent/internal/plugins/loop"
	sandboxplugin "devagent/internal/plugins/sandbox"
	sessionplugin "devagent/internal/plugins/session"
	subagentplugin "devagent/internal/plugins/subagent"
	toolsplugin "devagent/internal/plugins/tools"
)

const (
	maxIterations  = 30
	maxRetries     = 3
	maxHistoryMsgs = 40
)

const containerWorkspace = "/workspace"

// Agent is now a thin orchestrator: every capability comes from the kernel.
type Agent struct {
	k          *kernel.Kernel
	client     llm.Provider
	registry   *tools.Registry
	recorder   *session.Recorder
	policy     contextpolicy.Policy
	evaluator  evaluator.Evaluator
	loop       loop.Strategy
	workDir    string
	displayDir string // path shown to LLM: workDir or /workspace in Docker mode
	verbose    bool
	skillDirs  []string
	soul       string
	guidelines string

	messages   []llm.Message
	evidence   []evaluator.Evidence
	totalUsage llm.Usage
}

// NewFromKernel builds an Agent entirely from kernel services. No capability
// is constructed here — this is the "everything is a plugin" construction path.
func NewFromKernel(k *kernel.Kernel, workDir, displayDir string, verbose bool, soul, guidelines string, skillDirs []string) (*Agent, error) {
	client, ok := k.Resolve(kernel.ServiceLLMProvider)
	if !ok {
		return nil, fmt.Errorf("missing %s plugin", kernel.ServiceLLMProvider)
	}
	provider, ok := client.(llm.Provider)
	if !ok {
		return nil, fmt.Errorf("%s does not implement llm.Provider", kernel.ServiceLLMProvider)
	}
	regSvc, ok := k.Resolve(kernel.ServiceToolRegistry)
	if !ok {
		return nil, fmt.Errorf("missing %s plugin", kernel.ServiceToolRegistry)
	}
	reg, ok := regSvc.(*tools.Registry)
	if !ok {
		return nil, fmt.Errorf("%s has unexpected type %T", kernel.ServiceToolRegistry, regSvc)
	}
	var rec *session.Recorder
	if svc, ok := k.Resolve(kernel.ServiceSessionLog); ok {
		rec, _ = svc.(*session.Recorder)
	}
	var policy contextpolicy.Policy = contextpolicy.PassThroughPolicy{}
	if svc, ok := k.Resolve(kernel.ServiceContextPolicy); ok {
		if p, ok := svc.(contextpolicy.Policy); ok {
			policy = p
		}
	}
	var ev evaluator.Evaluator = evaluator.NewEvidenceEvaluator(1)
	if svc, ok := k.Resolve(kernel.ServiceEvaluator); ok {
		if e, ok := svc.(evaluator.Evaluator); ok {
			ev = e
		}
	}
	var loopStrategy loop.Strategy = loop.NewBudget(maxIterations)
	if svc, ok := k.Resolve(kernel.ServiceLoopStrategy); ok {
		if s, ok := svc.(loop.Strategy); ok {
			loopStrategy = s
		}
	}
	return &Agent{
		k: k, client: provider, registry: reg, recorder: rec,
		policy: policy, evaluator: ev, loop: loopStrategy,
		workDir: workDir, displayDir: displayDir, verbose: verbose,
		skillDirs: skillDirs, soul: soul, guidelines: guidelines,
	}, nil
}

// New is a compatibility constructor that assembles the standard plugin set
// internally. Production code should use NewFromKernel with an explicit kernel
// so plugins can be swapped without touching this package.
func New(client *llm.Client, workDir string, verbose bool, skillDirs []string, soul, guidelines string, sb *sandbox.Sandbox, dockerExec *sandbox.DockerExecutor) *Agent {
	k := kernel.New()
	if err := k.Use(llmplugin.NewWithProvider(client)); err != nil {
		panic(err)
	}
	if dockerExec != nil {
		if err := k.Use(sandboxplugin.NewDocker(sb, dockerExec)); err != nil {
			panic(err)
		}
	} else {
		if err := k.Use(sandboxplugin.NewLocal(sb)); err != nil {
			panic(err)
		}
	}
	if err := k.Use(toolsplugin.New(workDir, dockerExec, skillDirs)); err != nil {
		panic(err)
	}
	if err := k.Use(sessionplugin.NewWithStore(&session.MemoryStore{}, session.NewID())); err != nil {
		panic(err)
	}
	if err := k.Use(ctxplugin.NewTrim(maxHistoryMsgs)); err != nil {
		panic(err)
	}
	if err := k.Use(evalplugin.New("", k.MustResolve(kernel.ServiceToolRegistry).(*tools.Registry))); err != nil {
		panic(err)
	}
	if err := k.Use(loopplugin.NewBudget(maxIterations)); err != nil {
		panic(err)
	}
	if err := k.Use(subagentplugin.New(8)); err != nil {
		panic(err)
	}

	displayDir := workDir
	if dockerExec != nil {
		displayDir = containerWorkspace
	}
	a, err := NewFromKernel(k, workDir, displayDir, verbose, soul, guidelines, skillDirs)
	if err != nil {
		panic(err)
	}
	return a
}

func (a *Agent) LLMClient() llm.Provider { return a.client }
func (a *Agent) Verbose() bool           { return a.verbose }
func (a *Agent) Kernel() *kernel.Kernel  { return a.k }

// RestoreMessages seeds a replayed context so a session can be resumed. Run
// detects a non-empty context and continues it instead of starting fresh.
func (a *Agent) RestoreMessages(msgs []llm.Message) {
	a.messages = append([]llm.Message(nil), msgs...)
}
func (a *Agent) SessionID() string {
	if a.recorder != nil {
		return a.recorder.SessionID()
	}
	return ""
}

func (a *Agent) Run(ctx context.Context, task string) error {
	fileTree := a.buildFileTree(a.workDir, "", 0, 3)

	skills, err := skill.Discover(a.skillDirs)
	if err != nil {
		return fmt.Errorf("discover skills: %w", err)
	}
	meta := make([]prompt.SkillMeta, len(skills))
	for i := range skills {
		meta[i] = prompt.SkillMeta{Name: skills[i].Name, Description: skills[i].Description}
	}
	guide := prompt.ResolveAgentsFile(a.workDir)
	userContent := prompt.BuildProjectContext(a.displayDir, fileTree) + "\n\n" + prompt.BuildGuideContext(guide) + prompt.BuildUserTask(task) + prompt.BuildSkillsContext(meta)
	if len(a.messages) == 0 {
		systemContent := prompt.BuildSystemPrompt(a.soul, a.guidelines)
		a.messages = []llm.Message{
			{Role: "system", Content: systemContent},
			{Role: "user", Content: userContent},
		}
	} else {
		// Resumed session: continue from the replayed context.
		a.messages = append(a.messages, llm.Message{Role: "user", Content: userContent})
	}
	a.evidence = nil

	if a.verbose && a.soul != "" {
		fmt.Printf("[Loaded custom soul prompt (%d chars)]\n", len(a.soul))
	}
	if a.verbose && a.guidelines != "" {
		fmt.Printf("[Loaded custom guidelines (%d chars)]\n", len(a.guidelines))
	}
	if a.verbose && guide != "" {
		fmt.Printf("[Loaded AGENTS.md project map (%d chars)]\n", len(guide))
	}
	fmt.Printf("\n🤖 DevAgent started (model: %s)\n", a.client.Model())
	fmt.Printf("📁 Project: %s\n", a.workDir)
	fmt.Printf("📋 Task: %s\n\n", task)

	maxSteps := a.loop.MaxIterations()
	consecutiveFailures := 0
	for step := 1; step <= maxSteps; step++ {
		if !a.loop.ShouldContinue(step, consecutiveFailures) {
			break
		}
		fmt.Printf("━━━ Step %d/%d ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n", step, maxSteps)

		// Model-visible means logged: record then verify before every model call.
		if a.recorder != nil {
			if err := a.recorder.RecordMessages(a.messages); err != nil {
				return fmt.Errorf("record model context: %w", err)
			}
			if err := a.recorder.VerifyModelVisible(a.messages); err != nil {
				return fmt.Errorf("model-visibility guard: %w", err)
			}
		}

		response, usage, err := a.callLLM(ctx)
		if err != nil {
			return fmt.Errorf("LLM call failed at step %d: %w", step, err)
		}
		a.totalUsage.PromptTokens += usage.PromptTokens
		a.totalUsage.CompletionTokens += usage.CompletionTokens
		a.totalUsage.TotalTokens += usage.TotalTokens

		a.messages = append(a.messages, llm.Message{Role: "assistant", Content: response})
		a.appendObservation("llm.response", true, truncate(response, 500))

		commands, thinking, err := parser.ParseCommands(response)
		if err != nil {
			fmt.Printf("⚠️  Parse error: %v\n", err)
			a.appendObservation("parse_error", false, fmt.Sprintf("Failed to parse your command: %v\nPlease output a valid JSON command block.", err))
			continue
		}

		if thinking != "" && a.verbose {
			fmt.Printf("💭 Thinking: %s\n\n", truncate(thinking, 500))
		}

		if len(commands) == 0 {
			fmt.Printf("💬 %s\n\n", truncate(response, 1000))
			a.appendObservation("no_command", false, "You did not output a command. Please output a JSON command block to take action, or use the 'done' command if the task is complete.")
			continue
		}

		for _, cmd := range commands {
			fmt.Printf("🔧 Command: %s\n", cmd.Name)
			if cmd.Reason != "" {
				fmt.Printf("   Reason: %s\n", cmd.Reason)
			}
			if a.verbose {
				for k, v := range cmd.Args {
					display := v
					if r := []rune(display); len(r) > 200 {
						display = string(r[:200]) + "..."
					}
					fmt.Printf("   %s: %s\n", k, display)
				}
			}

			// Independent evaluator gate: done is a proposal, not a verdict.
			if cmd.Name == "done" {
				res, err := a.evaluator.Evaluate(ctx, task, a.evidence)
				if err != nil {
					return fmt.Errorf("evaluator: %w", err)
				}
				if a.recorder != nil {
					_ = a.recorder.RecordEvaluatorResult(res.Passed, res.Detail)
				}
				if !res.Passed {
					fmt.Printf("⛔ Completion rejected by evaluator: %s\n\n", res.Detail)
					a.appendObservation("evaluator", false, "Your 'done' was rejected: "+res.Detail+"\nContinue working and try again when verified.")
					continue
				}
				fmt.Printf("\n✅ Task completed! (verified: %s)\n", res.Detail)
				fmt.Printf("   %s\n", cmd.Args["summary"])
				if a.recorder != nil {
					_ = a.recorder.RecordTaskDone(cmd.Args["summary"])
				}
				a.printUsage()
				return nil
			}

			var result tools.Result
			if cmd.Name == "debug_code" {
				result = a.handleDebugCode(ctx, cmd.Args)
			} else {
				if a.recorder != nil {
					_ = a.recorder.RecordToolCall(cmd.Name, cmd.Args)
				}
				result = a.registry.Execute(cmd.Name, cmd.Args)
			}
			fmt.Printf("   Status: %s\n", statusIcon(result.Success))
			if a.verbose || !result.Success {
				fmt.Printf("   Output: %s\n", truncate(result.Output, 500))
			}
			fmt.Println()

			a.evidence = append(a.evidence, evaluator.Evidence{
				Tool: cmd.Name, Success: result.Success, Output: truncate(result.Output, 500),
			})
			if a.recorder != nil {
				_ = a.recorder.RecordToolResult(cmd.Name, result.Success, result.Output)
			}
			a.appendObservation(cmd.Name, result.Success, result.Output)
		}

		before := len(a.messages)
		a.messages = a.policy.Apply(a.messages)
		if len(a.messages) < before && a.recorder != nil {
			_ = a.recorder.RecordContextTrimmed(len(a.messages), before)
		}
	}

	a.printUsage()
	return fmt.Errorf("reached maximum iterations (%d) without completing the task", maxSteps)
}

func (a *Agent) appendObservation(name string, success bool, output string) {
	a.messages = append(a.messages, llm.Message{
		Role:    "user",
		Content: prompt.BuildObservation(name, success, output),
	})
}

func (a *Agent) callLLM(ctx context.Context) (string, llm.Usage, error) {
	var fullResp string
	var usage llm.Usage
	var err error

	for retry := 0; retry < maxRetries; retry++ {
		fullResp, usage, err = a.client.ChatStream(ctx, a.messages, func(chunk string) {
			if a.verbose {
				fmt.Print(chunk)
			}
		})
		if err == nil {
			if a.verbose {
				fmt.Println()
			}
			return fullResp, usage, nil
		}
		fmt.Printf("⚠️  LLM error (attempt %d/%d): %v\n", retry+1, maxRetries, err)
	}
	return "", usage, err
}

func (a *Agent) handleDebugCode(ctx context.Context, args map[string]string) tools.Result {
	code := args["code"]
	errorMsg := args["error"]
	testCode := args["test_code"]

	debugPrompt := prompt.BuildDebugPrompt(code, errorMsg, testCode)
	debugMsgs := []llm.Message{
		{Role: "system", Content: "You are an expert software engineer. Analyze the code and error, then provide the complete corrected code. Return ONLY the fixed code in a code block, no explanation needed."},
		{Role: "user", Content: debugPrompt},
	}
	// Debug calls also go through the model-visible guard.
	if a.recorder != nil {
		if err := a.recorder.RecordMessagesFor("debug", debugMsgs); err != nil {
			return tools.Result{Success: false, Output: fmt.Sprintf("record debug context: %v", err)}
		}
	}
	resp, _, err := a.client.Chat(ctx, debugMsgs)
	if err != nil {
		return tools.Result{Success: false, Output: fmt.Sprintf("LLM debug call failed: %v", err)}
	}
	fixedCode := parser.ParseCodeBlock(resp, "")
	if fixedCode == "" {
		fixedCode = resp
	}
	return tools.Result{
		Success: true,
		Output:  fmt.Sprintf("## Suggested Fix\n\n```\n%s\n```", fixedCode),
	}
}

func (a *Agent) printUsage() {
	fmt.Printf("\n📊 Token Usage: prompt=%d, completion=%d, total=%d\n",
		a.totalUsage.PromptTokens, a.totalUsage.CompletionTokens, a.totalUsage.TotalTokens)
}

func (a *Agent) buildFileTree(dir, prefix string, depth, maxDepth int) string {
	if depth >= maxDepth {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	skipDirs := map[string]bool{
		".git": true, "node_modules": true, "__pycache__": true,
		".venv": true, "vendor": true, ".idea": true, ".vscode": true,
		"dist": true, "build": true, ".next": true, "target": true,
	}
	filtered := make([]os.DirEntry, 0)
	for _, entry := range entries {
		if entry.IsDir() && skipDirs[entry.Name()] {
			continue
		}
		if strings.HasPrefix(entry.Name(), ".") && entry.Name() != "." {
			continue
		}
		filtered = append(filtered, entry)
	}
	for i, entry := range filtered {
		connector := "├── "
		childPrefix := prefix + "│   "
		if i == len(filtered)-1 {
			connector = "└── "
			childPrefix = prefix + "    "
		}
		if entry.IsDir() {
			sb.WriteString(fmt.Sprintf("%s%s%s/\n", prefix, connector, entry.Name()))
			sb.WriteString(a.buildFileTree(filepath.Join(dir, entry.Name()), childPrefix, depth+1, maxDepth))
		} else {
			sb.WriteString(fmt.Sprintf("%s%s%s\n", prefix, connector, entry.Name()))
		}
	}
	return sb.String()
}

func statusIcon(success bool) string {
	if success {
		return "✅"
	}
	return "❌"
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
