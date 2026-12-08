# DevAgent

[English](#english) | [中文](#中文)

---

## English

AI-powered command-line programming agent built with Go, using a **plugin microkernel**: model adapters, tools, sandbox backends, session logging, context policies, and evaluators are all swappable plugins. Uses a custom ReAct loop and tool calling via prompt engineering (no function calling API).

### Architecture

```
┌──────────────────────────────────────────────────────┐
│ main.go — the only assembly point                    │
│   kernel.New() → Use(plugins) → NewFromKernel()      │
└────────────────────────┬─────────────────────────────┘
                         ▼
┌──────────────────────────────────────────────────────┐
│ internal/kernel — pure microkernel (no internal deps)│
│   service registry · event bus · plugin lifecycle    │
└────────────────────────┬─────────────────────────────┘
              service-name contracts
  llm.provider · sandbox.driver · tools.registry · session.log
  context.policy · evaluator · agent
                         ▲
              agent/agent.go (thin orchestrator)
```

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [ADR-0002](docs/decisions/0002-everything-is-a-plugin.md) for the full design.

### Features

- **Everything is a Plugin**: model adapters, tools, sandbox backends, session logs, context policies and evaluators are interchangeable; swap one line in `main.go`
- **Custom Tool Calling**: LLM outputs JSON command blocks parsed at runtime — no OpenAI function calling dependency
- **ReAct Loop**: Think → Act → Observe cycle with reasoning traces
- **Session Replay**: append-only event log enforces "model-visible means logged"; resume any task with `-resume <id>`
- **Independent Verification**: `done` is only a proposal — an evaluator gate must verify real work (or run `-verify "go test ./..."`)
- **PTC Batch Calls**: one round trip for many tool calls with `{{N.output}}` intermediate references
- **Sub-Agent Delegation**: spawn focused sub-agents via the `delegate` tool plugin
- **Sandbox Security (fail-closed)**: code-level policy + optional Docker container; when Docker is explicitly enabled but unavailable the agent errors out instead of silently dropping to the host shell
- **File Operations**: Read, write, edit (str_replace / insert_line), search, grep
- **Shell Execution**: Full shell access inside Docker sandbox (or explicit host execution with `-sandbox-driver=local`)
- **Code Repair**: MetaGPT-inspired debug workflow: read code → analyze error → fix → verify
- **Skills System**: Extensible via `SKILL.md` files in `.devagent/skills/`
- **Custom Prompts**: Override agent identity (`SOUL.md`) and coding guidelines (`GUIDELINES.md`)
- **Streaming Output**: Real-time SSE streaming of LLM responses
- **i18n**: Chinese / English UI via `-lang` flag or `LANG` env auto-detection

### Installation

```bash
go build -o bin/devagent .
```

### Development & Contribution

This project is governed by [Harness Engineering](docs/decisions/0001-harness-engineering.md) with a [plugin microkernel](docs/decisions/0002-everything-is-a-plugin.md). Before contributing:

1. Read [`AGENTS.md`](AGENTS.md) — the project entry map — and use [`docs/AGENT-INDEX.md`](docs/AGENT-INDEX.md) to find the right docs.
2. Run `make verify` before committing (vet + all tests + Harness self-check); `make race` for concurrency checks.
3. Add capabilities as plugins under `internal/plugins/` and install via `k.Use(...)` in `main.go` — never bypass the kernel.
4. Optionally enable the pre-commit gate: `make hooks-install`.
5. When you fix a bug, add a regression test and record it in [`docs/INCIDENTS.md`](docs/INCIDENTS.md) — every fix becomes a permanent checkpoint.

### Configuration

#### Environment Variables

```bash
export OPENAI_API_KEY="your-api-key"
export OPENAI_BASE_URL="https://api.openai.com/v1"  # optional, supports compatible APIs
export OPENAI_MODEL="gpt-4o"                         # optional, default: gpt-4o
```

`.env` file lookup order (first found wins, existing env vars are never overwritten):
1. File specified by `-env` flag
2. `.env` in current working directory
3. `~/.devagent.env` in home directory

#### Verifying Your Configuration

```bash
devagent -check-config
```

Prints the `.env` files that were loaded, whether `OPENAI_API_KEY` is set (masked),
the effective base URL and model, and which sandbox backend will be used. It makes
no network call and exits non-zero when something required is missing, so it is
safe to run in CI or before a long task. This is the fastest way to diagnose
"it won't start".

#### Sandbox Configuration

Create `.devagent/sandbox.yaml` in your project directory:

```yaml
mode: normal  # permissive / normal / strict

shell:
  block:
    - "sudo *"           # appended to default blocklist
    - "docker rm -f *"
  approve:
    - "git push *"       # require user confirmation
    - "npm publish"
  allow:
    - "go test *"        # always allow (highest priority)
    - "make *"

paths:
  deny:
    - "/etc"
    - "~/.ssh"
  allow_outside_workdir:
    - "~/go/pkg"

docker:
  enabled: true
  image: "ubuntu:22.04"  # base image
  network: "host"        # host / none / bridge
  memory: "512m"
  cpus: "2"
  extra_mounts:
    - source: "~/go/pkg/mod"
      target: "/go/pkg/mod"
      readonly: true
```

### Usage

#### Command Line Mode

```bash
devagent -project ./myapp -task "add error handling to all API endpoints"
devagent -project ./myapp -task "fix the bug in main.go" -verbose
devagent -project ./myapp -model gpt-4o-mini -task "add unit tests"
```

#### Interactive Mode

```bash
devagent -project ./myapp

🤖 > Analyze the project structure
🤖 > Add Docker support
🤖 > quit
```

#### CLI Flags

| Flag | Description | Default |
|------|-------------|---------|
| `-project` | Project directory path | `.` |
| `-task` | Task to execute (empty = interactive mode) | |
| `-model` | OpenAI model name | `gpt-4o` |
| `-base-url` | API base URL | `https://api.openai.com/v1` |
| `-api-key` | API key | `OPENAI_API_KEY` env |
| `-verbose` | Show LLM streaming and tool details | `false` |
| `-sandbox` | Sandbox mode: `permissive` / `normal` / `strict` | `normal` |
| `-no-docker` | Disable Docker sandbox | `false` |
| `-sandbox-driver` | Backend plugin: `auto` / `local` / `docker`. `auto` uses Docker when explicitly enabled (errors if unavailable) or when the daemon is running, else the host shell | `auto` |
| `-verify` | Verification command the evaluator must run before `done` is accepted | |
| `-resume` | Resume a session by ID | |
| `-check-config` | Print resolved env/model/sandbox config and exit (non-zero if incomplete) | `false` |
| `-lang` | UI language: `en` / `zh` (auto-detect from `LANG` env) | auto |
| `-soul` | Path to custom soul/identity prompt | `.devagent/SOUL.md` |
| `-guidelines` | Path to custom guidelines prompt | `.devagent/GUIDELINES.md` |
| `-skills` | Additional skill directories (comma-separated) | `.devagent/skills/` |
| `-env` | Path to `.env` file | auto-detect |
| `-version` | Show version | |

---

## 中文

基于 Go 实现的命令行编程 Agent，采用**微内核 + 万物皆插件**架构：模型适配器、工具、沙箱后端、会话日志、上下文策略、完成验收器均为可替换插件。通过自定义提示词规则 + 输出解析实现工具调用（不依赖 function calling API）。

### 核心特性

- **万物皆插件**：模型、工具、沙箱、会话、上下文策略、评估器均可替换，在 `main.go` 改一行即可切换
- **自定义工具调用**：AI 输出 JSON 命令块，解析后执行对应工具
- **ReAct 模式**：Think → Act → Observe 循环，每步先思考再执行
- **会话重放**：append-only 事件流强制"模型可见即被记录"，可用 `-resume <id>` 恢复任意任务
- **独立验收**：`done` 只是提议，评估器门禁必须验证真实工作（或用 `-verify "go test ./..."` 跑验证命令）
- **PTC 批量调用**：一次往返执行多个工具，支持 `{{N.output}}` 中间结果引用
- **子 Agent 委派**：通过 `delegate` 工具插件派生专注子任务
- **双层沙箱安全（fail-closed）**：代码层策略 + 可选 Docker 容器；显式启用 Docker 但不可用时直接报错退出，绝不静默降级宿主执行
- **文件操作**：读写、编辑（str_replace / insert_line）、搜索、Grep
- **Shell 执行**：在 Docker 沙箱内完整 Shell 访问（或用 `-sandbox-driver=local` 显式宿主执行）
- **代码修复**：借鉴 MetaGPT 的调试流程：读取代码 → 分析错误 → 修复 → 验证
- **技能系统**：通过 `.devagent/skills/` 下的 `SKILL.md` 文件扩展能力
- **自定义提示词**：覆盖 Agent 身份（`SOUL.md`）和编码规范（`GUIDELINES.md`）
- **流式输出**：实时显示 AI 思考过程
- **中英文切换**：通过 `-lang` 参数或 `LANG` 环境变量自动检测

### 安装

```bash
go build -o bin/devagent .
```

### 开发与贡献

本项目采用 [Harness Engineering](docs/decisions/0001-harness-engineering.md) 治理与[插件微内核](docs/decisions/0002-everything-is-a-plugin.md)，贡献前请：

1. 先读 [`AGENTS.md`](AGENTS.md)（项目入口地图），用 [`docs/AGENT-INDEX.md`](docs/AGENT-INDEX.md) 定位需要的文档；
2. 提交前运行 `make verify`（vet + 全量测试 + Harness 自检），`make race` 检查并发；
3. 新增能力请做成 `internal/plugins/` 下的插件，并在 `main.go` 用 `k.Use(...)` 安装，禁止绕过内核；
3. 可选启用提交前门禁：`make hooks-install`；
4. 每修复一个 bug，补一个回归测试并登记到 [`docs/INCIDENTS.md`](docs/INCIDENTS.md)——每次修复都沉淀为永久检查点。

### 配置

#### 环境变量

DevAgent 只读取 **3 个**环境变量，其余配置都是命令行参数（见 `devagent -h`）。

```bash
export OPENAI_API_KEY="your-api-key"                 # 必填
export OPENAI_BASE_URL="https://api.openai.com/v1"  # 可选，兼容 API 填这里
export OPENAI_MODEL="gpt-4o"                         # 可选，默认 gpt-4o
```

`.env` 文件查找顺序（先找到先用，已存在的环境变量不会被覆盖）：
1. `-env` 参数指定的文件
2. 当前工作目录的 `.env`
3. 用户主目录的 `~/.devagent.env`

#### 配置自检

```bash
devagent -check-config
```

打印实际加载的 `.env` 文件、`OPENAI_API_KEY` 是否已设置（脱敏显示）、生效的
base URL 与模型，以及将使用的沙箱后端。不发起任何网络请求；缺少必填项时以非零
退出码结束，可以放在 CI 里或长任务前先跑一次。启动失败时先看它的输出。

#### 沙箱配置

在项目目录下创建 `.devagent/sandbox.yaml`：

```yaml
mode: normal  # permissive / normal / strict

shell:
  block:              # 追加到默认黑名单
    - "sudo *"
  approve:            # 需要用户确认
    - "git push *"
  allow:              # 白名单（优先级最高）
    - "go test *"

paths:
  deny:               # 敏感路径黑名单
    - "/etc"
    - "~/.ssh"
  allow_outside_workdir:  # 允许访问项目外路径
    - "~/go/pkg"

docker:
  enabled: true
  image: "ubuntu:22.04"
  network: "host"     # host / none / bridge
  memory: "512m"
  cpus: "2"
  extra_mounts:       # 额外挂载
    - source: "~/go/pkg/mod"
      target: "/go/pkg/mod"
      readonly: true
```

### 使用

#### 命令行模式

```bash
devagent -project ./myapp -task "分析项目结构并添加错误处理"
devagent -project ./myapp -task "修复 main.go 中的 bug" -verbose
```

#### 交互模式

```bash
devagent -project ./myapp -lang zh

🤖 > 分析项目结构
🤖 > 添加 Docker 支持
🤖 > quit
```

#### 参数说明

| 参数 | 说明 | 默认值 |
|------|------|--------|
| `-project` | 项目目录路径 | `.` |
| `-task` | 任务描述（空则进入交互模式） | |
| `-model` | OpenAI 模型名称 | `gpt-4o` |
| `-base-url` | API 基础 URL | `https://api.openai.com/v1` |
| `-api-key` | API 密钥 | `OPENAI_API_KEY` 环境变量 |
| `-verbose` | 显示 LLM 流式输出和工具详情 | `false` |
| `-sandbox` | 沙箱模式：`permissive` / `normal` / `strict` | `normal` |
| `-no-docker` | 禁用 Docker 沙箱 | `false` |
| `-sandbox-driver` | 后端插件：`auto` / `local` / `docker`。`auto` 在显式启用 Docker（不可用则报错）或 daemon 正在运行时用 Docker，否则用宿主 Shell | `auto` |
| `-verify` | 评估器在 `done` 前必须运行的验证命令 | |
| `-resume` | 按会话 ID 恢复任务 | |
| `-check-config` | 打印生效的环境变量/模型/沙箱配置后退出（不完整时非零退出） | `false` |
| `-lang` | 界面语言：`en` / `zh`（自动检测 `LANG` 环境变量） | 自动 |
| `-soul` | 自定义身份提示词文件路径 | `.devagent/SOUL.md` |
| `-guidelines` | 自定义编码规范文件路径 | `.devagent/GUIDELINES.md` |
| `-skills` | 额外技能目录（逗号分隔） | `.devagent/skills/` |
| `-env` | `.env` 文件路径 | 自动查找 |
| `-version` | 显示版本号 | |

### 沙箱模式说明

| 模式 | 行为 |
|------|------|
| `permissive` | 仅拦截危险命令（`sudo`、`rm -rf /` 等），其余放行 |
| `normal` | 拦截危险命令 + 高风险操作需用户确认（默认） |
| `strict` | 除只读操作外，所有写操作和中/高风险命令均需确认 |

### Docker 沙箱

- 每个项目对应一个持久容器（命名：`devagent-<hash>`）
- 容器在命令间复用，安装的软件包持久保留
- 进程退出时停止容器（不删除），下次启动自动恢复
- 支持配置镜像、网络模式、资源限制、额外挂载
- **fail-closed**：在 `sandbox.yaml` 里显式设置 `docker.enabled: true` 但 daemon 不可用时直接报错退出，绝不静默降级；此时用 `-sandbox-driver=local` 可显式选择宿主 Shell
- **开箱即用**：完全未配置 Docker 时，`auto` 在 daemon 未运行的情况下自动使用宿主 Shell；`-check-config` 会显示实际选用的后端

### 项目结构

```
.devagent/
├── sandbox.yaml     # 沙箱配置
├── SOUL.md          # Agent 身份/人格提示词
├── GUIDELINES.md    # 编码规范提示词
└── skills/          # 技能目录
    └── my-skill/
        └── SKILL.md
```
