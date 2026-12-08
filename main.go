package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"devagent/internal/agent"
	"devagent/internal/config"
	"devagent/internal/kernel"
	"devagent/internal/llm"
	"devagent/internal/prompt"
	"devagent/internal/sandbox"
	"devagent/internal/session"
	"devagent/internal/tools"

	ctxplugin "devagent/internal/plugins/contextpolicy"
	evalplugin "devagent/internal/plugins/evaluator"
	llmplugin "devagent/internal/plugins/llm"
	loopplugin "devagent/internal/plugins/loop"
	sandboxplugin "devagent/internal/plugins/sandbox"
	sessionplugin "devagent/internal/plugins/session"
	subagentplugin "devagent/internal/plugins/subagent"
	toolsplugin "devagent/internal/plugins/tools"

	"github.com/chzyer/readline"
	"github.com/mattn/go-runewidth"
)

var version = "0.2.0"

type options struct {
	envFile, projectDir, model, baseURL, apiKey string
	verbose, showVersion, noDocker              bool
	taskFlag, skillsFlag, sandboxFlag           string
	langFlag, soulFlag, guidelinesFlag          string
	driverFlag, verifyFlag, resumeFlag          string
	checkConfig                                 bool
}

func main() {
	var o options
	flag.StringVar(&o.envFile, "env", "", "Path to .env file (default: .env in current directory)")
	flag.StringVar(&o.projectDir, "project", ".", "Path to the project directory")
	flag.StringVar(&o.model, "model", "", "OpenAI model name (default: gpt-4o, or OPENAI_MODEL env)")
	flag.StringVar(&o.baseURL, "base-url", "", "OpenAI API base URL (default: https://api.openai.com/v1)")
	flag.StringVar(&o.apiKey, "api-key", "", "OpenAI API key (default: OPENAI_API_KEY env)")
	flag.BoolVar(&o.verbose, "verbose", false, "Enable verbose output")
	flag.BoolVar(&o.showVersion, "version", false, "Show version")
	flag.StringVar(&o.taskFlag, "task", "", "Task to execute (if empty, enters interactive mode)")
	flag.StringVar(&o.skillsFlag, "skills", "", "Comma-separated paths to additional skill directories")
	flag.StringVar(&o.sandboxFlag, "sandbox", "normal", "Sandbox mode: permissive / normal / strict")
	flag.BoolVar(&o.noDocker, "no-docker", false, "Disable Docker sandbox for shell commands")
	flag.StringVar(&o.langFlag, "lang", "", "UI language: en / zh")
	flag.StringVar(&o.soulFlag, "soul", "", "Path to custom soul/identity prompt file")
	flag.StringVar(&o.guidelinesFlag, "guidelines", "", "Path to custom guidelines prompt file")
	flag.StringVar(&o.driverFlag, "sandbox-driver", "auto", "Sandbox backend plugin: auto / local / docker (fail-closed)")
	flag.StringVar(&o.verifyFlag, "verify", "", "Verification command an independent evaluator must run before 'done' is accepted")
	flag.StringVar(&o.resumeFlag, "resume", "", "Resume a session by ID from <project>/.devagent/sessions")
	flag.BoolVar(&o.checkConfig, "check-config", false, "Validate configuration (env, model, sandbox backend) and exit")

	flag.Usage = func() {
		if detectLang(o.langFlag) == "zh" {
			printUsageZh()
		} else {
			printUsageEn()
		}
	}
	flag.Parse()

	lang := detectLang(o.langFlag)
	if o.showVersion {
		fmt.Printf("DevAgent v%s\n", version)
		return
	}
	envFiles, err := config.LoadEnvFiles(o.envFile)
	if err != nil {
		fatalf("%v", err)
	}

	absProject, err := filepath.Abs(o.projectDir)
	if err != nil {
		fatalf("invalid project path: %v", err)
	}
	info, err := os.Stat(absProject)
	if err != nil || !info.IsDir() {
		fatalf("project directory does not exist: %s", absProject)
	}

	key := o.apiKey
	keySource := "flag -api-key"
	if key == "" {
		key = os.Getenv("OPENAI_API_KEY")
		keySource = "env / .env (OPENAI_API_KEY)"
	}

	if o.checkConfig {
		os.Exit(runConfigCheck(o, absProject, envFiles, key, keySource))
	}

	if key == "" {
		fatalf(`OpenAI API key is required.

  Configure it in any one of these ways:
    1. export OPENAI_API_KEY=sk-...
    2. devagent -api-key sk-...
    3. add OPENAI_API_KEY=sk-... to .env (project dir) or ~/.devagent.env

  Run 'devagent -check-config' to inspect the resolved configuration.`)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sandboxCfg, err := sandbox.LoadConfig(absProject)
	if err != nil {
		log.Printf("Warning: loading sandbox config: %v (using defaults)", err)
		sandboxCfg = nil
	}
	cliMode := ""
	if o.sandboxFlag != "" {
		cliMode = o.sandboxFlag
	}
	interactive := o.taskFlag == ""
	approveFunc := sandbox.ApproveFuncFor(interactive)
	sb := sandbox.NewSandboxFromConfig(absProject, sandboxCfg, cliMode, approveFunc)

	dockerCfg := sandbox.DockerConfig{}
	if sandboxCfg != nil {
		dockerCfg = sandboxCfg.Docker
	}
	if o.noDocker {
		disabled := false
		dockerCfg.Enabled = &disabled
	}

	// Fail-closed backend selection: an explicit docker request never degrades
	// silently to the host shell.
	driver := resolveDriverName(o.driverFlag, dockerCfg, sandbox.DockerAvailable())
	var dockerExec *sandbox.DockerExecutor
	if driver == "docker" {
		if !sandbox.DockerAvailable() {
			fatalf("sandbox backend 'docker' is configured but unavailable; use -sandbox-driver=local to explicitly opt into host execution (fail-closed)")
		}
		dockerExec = sandbox.NewDockerExecutor(absProject, dockerCfg)
		fmt.Printf("🐳 Docker sandbox enabled (container: %s)\n", dockerExec.ContainerName())
	} else if driver != "local" {
		fatalf("unknown sandbox driver %q (want auto/local/docker)", driver)
	}

	// Everything below is assembled as plugins. The kernel itself has no
	// knowledge of LLM vendors, tools, sandboxes, or session storage.
	k := kernel.New()
	mustUse(k, llmplugin.New(llm.Config{APIKey: key, BaseURL: o.baseURL, Model: o.model}))
	if dockerExec != nil {
		mustUse(k, sandboxplugin.NewDocker(sb, dockerExec))
	} else {
		mustUse(k, sandboxplugin.NewLocal(sb))
	}
	skillDirs := buildSkillDirs(absProject, o.skillsFlag)
	mustUse(k, toolsplugin.New(absProject, dockerExec, skillDirs))

	sessionDir := filepath.Join(absProject, ".devagent", "sessions")
	sessionID := o.resumeFlag
	if sessionID == "" {
		sessionID = session.NewID()
	}
	sp, err := sessionplugin.New(sessionDir, sessionID)
	if err != nil {
		fatalf("open session log: %v", err)
	}
	mustUse(k, sp)
	mustUse(k, ctxplugin.NewTrim(40))
	svc, ok := k.Resolve(kernel.ServiceToolRegistry)
	reg, ok2 := svc.(*tools.Registry)
	if !ok || !ok2 {
		fatalf("tool registry plugin missing or has unexpected type")
	}
	mustUse(k, evalplugin.New(o.verifyFlag, reg))
	mustUse(k, loopplugin.NewBudget(30))
	mustUse(k, subagentplugin.New(8))

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\n\n⚠️  Interrupted. Shutting down...")
		_ = k.Close()
		cancel()
	}()
	defer func() { _ = k.Close() }()

	displayDir := absProject
	if dockerExec != nil {
		displayDir = "/workspace"
	}
	soul := prompt.ResolvePromptFile(o.soulFlag, absProject, "SOUL.md")
	guidelines := prompt.ResolvePromptFile(o.guidelinesFlag, absProject, "GUIDELINES.md")
	if o.soulFlag != "" && soul == "" {
		fmt.Fprintf(os.Stderr, "⚠️  Soul file not found or unreadable: %s\n", o.soulFlag)
	}
	if o.guidelinesFlag != "" && guidelines == "" {
		fmt.Fprintf(os.Stderr, "⚠️  Guidelines file not found or unreadable: %s\n", o.guidelinesFlag)
	}

	newAgent := func() *agent.Agent {
		a, err := agent.NewFromKernel(k, absProject, displayDir, o.verbose, soul, guidelines, skillDirs)
		if err != nil {
			fatalf("assemble agent from plugins: %v", err)
		}
		if o.resumeFlag != "" {
			msgs, err := session.Replay(sp.Recorder().Store())
			if err != nil {
				fatalf("replay session %s: %v", o.resumeFlag, err)
			}
			a.RestoreMessages(msgs)
		}
		return a
	}

	if o.taskFlag != "" {
		ag := newAgent()
		if err := ag.Run(ctx, o.taskFlag); err != nil {
			fatalf("agent error: %v", err)
		}
		fmt.Printf("📝 Session: %s (resume with -resume %s)\n", ag.SessionID(), ag.SessionID())
		return
	}

	runInteractive(ctx, k, newAgent, absProject, lang)
}

func mustUse(k *kernel.Kernel, p kernel.Plugin) {
	if err := k.Use(p); err != nil {
		fatalf("install plugin %s: %v", p.Name(), err)
	}
}

func buildSkillDirs(projectDir, skillsFlag string) []string {
	var dirs []string
	dirs = append(dirs, filepath.Join(projectDir, ".devagent", "skills"))
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".devagent", "skills"))
	}
	if skillsFlag != "" {
		for _, p := range strings.Split(skillsFlag, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				dirs = append(dirs, p)
			}
		}
	}
	return dirs
}

func runInteractive(ctx context.Context, k *kernel.Kernel, newAgent func() *agent.Agent, projectDir, lang string) {
	if lang == "zh" {
		fmt.Printf(`
╔══════════════════════════════════════════════════╗
║          DevAgent v%s - 交互模式               ║
╠══════════════════════════════════════════════════╣
║  项目: %-39s ║
║  输入任务后按回车执行                              ║
║  输入 quit 或 exit 退出                           ║
║  输入 help 查看帮助                               ║
╚══════════════════════════════════════════════════╝
`, version, truncatePath(projectDir, 39))
	} else {
		fmt.Printf(`
╔══════════════════════════════════════════════════╗
║          DevAgent v%s - Interactive Mode        ║
╠══════════════════════════════════════════════════╣
║  Project: %-38s ║
║  Type your task and press Enter.                 ║
║  Type 'quit' or 'exit' to quit.                  ║
║  Type 'help' for available commands.             ║
╚══════════════════════════════════════════════════╝
`, version, truncatePath(projectDir, 38))
	}

	historyFile := ""
	if home, err := os.UserHomeDir(); err == nil {
		historyFile = filepath.Join(home, ".devagent_history")
	}
	rl, err := readline.NewEx(&readline.Config{
		Prompt: "🤖 > ", HistoryFile: historyFile,
		InterruptPrompt: "^C", EOFPrompt: "exit",
	})
	if err != nil {
		log.Printf("Warning: readline init failed: %v, falling back to basic input", err)
		return
	}
	defer rl.Close()

	for {
		fmt.Println()
		line, err := rl.Readline()
		if err != nil {
			if err == readline.ErrInterrupt || err == io.EOF {
				if lang == "zh" {
					fmt.Println("再见!")
				} else {
					fmt.Println("Goodbye!")
				}
			}
			return
		}
		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}
		switch strings.ToLower(input) {
		case "quit", "exit", "q":
			if lang == "zh" {
				fmt.Println("再见!")
			} else {
				fmt.Println("Goodbye!")
			}
			return
		case "help", "h":
			printHelp(lang)
			continue
		}
		if err := newAgent().Run(ctx, input); err != nil {
			fmt.Printf("❌ Error: %v\n", err)
		}
	}
}

func printHelp(lang string) {
	if lang == "zh" {
		fmt.Print(`
可用命令:
  help, h        显示帮助
  quit, exit, q  退出程序

任务示例:
  "分析项目结构并解释架构"
  "修复 main.go 中的错误处理问题"
  "为 utils 包添加单元测试"
`)
	} else {
		fmt.Print(`
Available commands:
  help, h        Show this help
  quit, exit, q  Exit the program

Task examples:
  "Analyze the project structure and explain the architecture"
  "Fix the bug in main.go where the error handling is missing"
  "Add unit tests for the utils package"
`)
	}
}

func detectLang(flagVal string) string {
	if flagVal != "" {
		if strings.HasPrefix(strings.ToLower(flagVal), "zh") {
			return "zh"
		}
		return "en"
	}
	if strings.HasPrefix(strings.ToLower(os.Getenv("LANG")), "zh") {
		return "zh"
	}
	return "en"
}

func printUsageEn() {
	fmt.Fprintf(os.Stderr, `DevAgent v%s - AI-powered programming agent (plugin microkernel)

Usage:
  devagent [flags]

Flags:
`, version)
	flag.PrintDefaults()
	fmt.Fprintf(os.Stderr, `
Plugin architecture:
  LLM adapters, tools, sandbox backends, session logs, context policies,
  evaluators and the agent loop are all plugins. Install your own by
  publishing a service to the kernel (see docs/ARCHITECTURE.md).

Sandbox backends (fail-closed):
  auto    Use Docker if explicitly enabled (error if unavailable) or if the daemon
          is running; otherwise fall back to the host shell
  local   Explicitly opt into host-shell execution
  docker  Require Docker; error if unavailable

Examples:
  devagent -project ./myapp -task "add error handling"
  devagent -project ./myapp -task "fix tests" -verify "go test ./..."
  devagent -project ./myapp -resume 20261208-120000-ab12
`)
}

func printUsageZh() {
	fmt.Fprintf(os.Stderr, `DevAgent v%s - 插件化 AI 编程 Agent

用法:
  devagent [参数]

参数:
`, version)
	flag.PrintDefaults()
	fmt.Fprintf(os.Stderr, `
插件架构:
  模型适配器、工具、沙箱后端、会话日志、上下文策略、评估器均为插件。
  详见 docs/ARCHITECTURE.md。

沙箱后端 (fail-closed):
  auto    显式启用 Docker 时必须可用（否则报错）；未显式配置时按 daemon 实际
          可用性选择，不可用则回退宿主 shell
  local   显式选择宿主 shell 执行
  docker  必须使用 Docker；不可用则报错

示例:
  devagent -project ./myapp -task "添加错误处理"
  devagent -project ./myapp -task "修复测试" -verify "go test ./..."
  devagent -project ./myapp -resume 20261208-120000-ab12
`)
}

// resolveDriverName picks the concrete sandbox backend for a given flag value.
//
// "auto" honours explicit intent first: when the project explicitly sets
// docker.enabled: true the docker backend must be used, and startup fails closed
// if it is unavailable. When Docker was merely left at its default (no config
// file), "auto" means "use Docker if it actually works, otherwise the host
// shell" — otherwise a fresh checkout would be unusable on any machine without a
// running Docker daemon. Fail-closed is preserved for users who asked for Docker.
func resolveDriverName(driver string, cfg sandbox.DockerConfig, dockerAvailable bool) string {
	if driver != "auto" {
		return driver
	}
	if cfg.Enabled != nil && *cfg.Enabled {
		return "docker"
	}
	if cfg.DockerEnabled() && dockerAvailable {
		return "docker"
	}
	return "local"
}

// maskSecret renders a credential so it is safe to print in a terminal or log.
func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 8 {
		return strings.Repeat("*", len(r))
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

// runConfigCheck prints the resolved configuration and returns a process exit
// code: 0 when the config is usable, 1 when something required is missing.
// Its purpose is to answer "why won't it start?" without any network call, and
// it deliberately resolves values the same way the real startup path does.
func runConfigCheck(o options, absProject string, envFiles []string, key, keySource string) int {
	lang := detectLang(o.langFlag)
	zh := lang == "zh"

	line := func(label, value string) {
		fmt.Printf("  %-16s %s\n", label, value)
	}

	title := "DevAgent configuration check"
	if zh {
		title = "DevAgent 配置自检"
	}
	fmt.Printf("\n%s\n\n", title)

	if len(envFiles) == 0 {
		line("env files", "(none found)")
	} else {
		line("env files", strings.Join(envFiles, ", "))
	}

	missingKey := key == ""
	if missingKey {
		line("OPENAI_API_KEY", "NOT SET  (required)")
	} else {
		line("OPENAI_API_KEY", fmt.Sprintf("%s  (from %s)", maskSecret(key), keySource))
	}

	// Resolve model settings exactly like llm.NewClient does.
	baseURL := o.baseURL
	if baseURL == "" {
		baseURL = os.Getenv("OPENAI_BASE_URL")
	}
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := o.model
	if model == "" {
		model = os.Getenv("OPENAI_MODEL")
	}
	if model == "" {
		model = "gpt-4o"
	}
	line("base URL", baseURL)
	line("model", model)

	// Resolve the sandbox backend exactly like the startup path does.
	sandboxCfg, err := sandbox.LoadConfig(absProject)
	if err != nil {
		line("sandbox config", fmt.Sprintf("warning: %v (using defaults)", err))
		sandboxCfg = nil
	}
	dockerCfg := sandbox.DockerConfig{}
	if sandboxCfg != nil {
		dockerCfg = sandboxCfg.Docker
	}
	if o.noDocker {
		disabled := false
		dockerCfg.Enabled = &disabled
	}
	dockerOK := sandbox.DockerAvailable()
	driver := resolveDriverName(o.driverFlag, dockerCfg, dockerOK)

	driverLine := driver
	switch driver {
	case "docker":
		if dockerOK {
			driverLine += "  (available)"
		} else {
			driverLine += "  (UNAVAILABLE)"
		}
	case "local":
		driverLine += "  (host shell)"
		if dockerCfg.DockerEnabled() && !dockerOK {
			driverLine += "  [docker defaulted but daemon not reachable]"
		}
	default:
		driverLine += "  (UNKNOWN)"
	}
	line("sandbox driver", driverLine)
	line("policy mode", o.sandboxFlag)
	line("session dir", filepath.Join(absProject, ".devagent", "sessions"))
	line("UI language", lang)
	if o.verifyFlag != "" {
		line("verify command", o.verifyFlag)
	}

	valid := true
	var problems []string
	if missingKey {
		valid = false
		if zh {
			problems = append(problems, "缺少 OPENAI_API_KEY")
		} else {
			problems = append(problems, "OPENAI_API_KEY is not set")
		}
	}
	if driver == "docker" && !dockerOK {
		valid = false
		if zh {
			problems = append(problems, "后端为 docker 但 Docker 不可用（fail-closed）；改用 -sandbox-driver=local 显式选择宿主执行")
		} else {
			problems = append(problems, "driver is docker but Docker is unavailable (fail-closed); use -sandbox-driver=local to opt into host execution")
		}
	}
	if driver != "docker" && driver != "local" {
		valid = false
		if zh {
			problems = append(problems, fmt.Sprintf("未知的沙箱后端 %q（可选 auto/local/docker）", driver))
		} else {
			problems = append(problems, fmt.Sprintf("unknown sandbox driver %q (want auto/local/docker)", driver))
		}
	}

	fmt.Println()
	if valid {
		if zh {
			fmt.Println("配置可用，可以直接启动。")
		} else {
			fmt.Println("Configuration is usable - you can start the agent.")
		}
		return 0
	}
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "  ✗ %s\n", p)
	}
	if missingKey {
		if zh {
			fmt.Fprintln(os.Stderr, "\n  配置方式：export OPENAI_API_KEY=sk-... ，或用 -api-key，或写入 .env / ~/.devagent.env")
		} else {
			fmt.Fprintln(os.Stderr, "\n  Set it via: export OPENAI_API_KEY=sk-... , or -api-key, or .env / ~/.devagent.env")
		}
	}
	return 1
}

func truncatePath(p string, maxWidth int) string {
	if runewidth.StringWidth(p) <= maxWidth {
		return p
	}
	runes := []rune(p)
	prefix := "..."
	prefixW := 3
	for i := len(runes) - 1; i >= 0; i-- {
		tail := string(runes[i:])
		if runewidth.StringWidth(tail)+prefixW > maxWidth {
			tail = string(runes[i+1:])
			w := runewidth.StringWidth(tail) + prefixW
			pad := ""
			if w < maxWidth {
				pad = strings.Repeat(" ", maxWidth-w)
			}
			return prefix + tail + pad
		}
	}
	return p
}

func fatalf(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "Error: "+format+"\n", args...)
	os.Exit(1)
}
