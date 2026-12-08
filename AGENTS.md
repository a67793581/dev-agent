# AGENTS.md — DevAgent 项目入口地图

> 这是给 AI 编程 Agent 和人类贡献者看的**第一入口**。先读本文件，再按索引读取需要的文档，不要一上来扫描全仓库。

## 1. 项目是什么

DevAgent 是一个 Go 编写的命令行编程 Agent，采用**微内核 + 万物皆插件**架构：内核（`internal/kernel`）只提供服务注册、事件总线与插件生命周期；模型适配器、工具、沙箱后端、会话日志、上下文策略、完成验收器全部是插件。Agent 通过解析模型输出的 JSON 命令块调用工具，不依赖 Function Calling API。内置双层沙箱（策略检查 + 可选 Docker 容器，fail-closed）。

## 2. 目录地图（该去哪找什么）

| 路径 | 职责 | 什么时候读 |
|------|------|-----------|
| `main.go` | CLI 入口、**唯一插件装配点**、flag、交互模式、i18n | 改命令行参数或增删插件时 |
| `internal/kernel/` | 微内核：服务注册、事件总线、插件生命周期 | 改插件机制时 |
| `internal/plugins/` | 默认标准插件集（llm/tools/sandbox/session/contextpolicy/evaluator/subagent） | 增改插件时 |
| `internal/agent/agent.go` | 薄 ReAct 编排、可见性校验、门禁调用 | 改决策流程时（不得 new 具体能力） |
| `internal/session/` | append-only 事件流、Replay、可见性校验 | 改 resume/replay 或日志时 |
| `internal/evaluator/` | 独立验收器（证据门禁 / 命令验证） | 改完成判定时 |
| `internal/contextpolicy/` | 可插拔上下文压缩策略 | 改历史裁剪时 |
| `internal/subagent/` | 子 Agent 委派工具 | 改多 Agent 时 |
| `internal/llm/` | Provider 接口 + OpenAI/SSE 适配器 | 改模型调用、流式解析时 |
| `internal/parser/parser.go` | 从模型输出提取 JSON 命令与代码块 | 改输出协议时 |
| `internal/prompt/` | 系统提示词、上下文拼装、提示词文件解析 | 改 Agent 指令或上下文时 |
| `internal/tools/` | 工具注册表、工具实现、PTC batch 工具 | 增改工具时 |
| `internal/sandbox/` | 路径校验、Shell 风险策略、Driver 接口、Docker 执行 | **任何涉及安全的事，必读** |
| `internal/skill/` | SKILL.md 发现与加载 | 改技能系统时 |
| `internal/config/` | .env 加载 | 改配置加载时 |
| `docs/AGENT-INDEX.md` | 文档索引与任务路由表 | 不确定该读哪份文档时 |
| `docs/ARCHITECTURE.md` | 微内核、标准插件、依赖规则、数据流 | 做跨包改动前 |
| `docs/decisions/` | ADR 决策记录（0001 治理、0002 万物皆插件） | 想知道"为什么这么设计"时 |
| `docs/INCIDENTS.md` | 事故→检查点登记 | 修复 bug 后新增防回归检查点时 |

## 3. 架构约束（必须遵守）

1. **内核纯净化**：`internal/kernel` 不得 import 任何 internal 包，只含服务注册表、事件总线、生命周期。由 `TestKernelIsPure` 校验。
2. **能力即插件**：任何新增能力必须实现为插件并 `k.Use(...)` 安装；插件之间通过 `kernel/services.go` 的服务名交换，不互相 import 具体实现。`main.go` 禁止调用 `agent.New`（兼容构造），生产路径必须 `agent.NewFromKernel`。
3. **副作用可逆**：插件的 `Deactivate` 必须撤销 `Activate` 的副作用（容器停止、文件关闭），逆序执行且幂等。
4. **所有工具调用必须经过 Registry**：`Registry.Execute` 是唯一入口，沙箱检查在此统一执行。禁止绕过 Registry 直接调用工具实现。
5. **路径操作必须过 `sandbox.ValidatePath`**：新增接受路径的工具，必须在 `sandbox.pathTools` 和 `tools.pathArgForTool` 中登记，否则等于开了越狱口子。
6. **Shell 命令必须过 `ShellPolicy.Evaluate`**：禁止在工具里拼接命令后直接 `exec`，绕开风险分级（INC-002）。
7. **模型可见即被记录**：进入模型的上下文必须先 `RecordMessages` 再 `VerifyModelVisible`，否则运行时直接失败；辅助模型调用用独立 stream（INC-006）。
8. **完成需独立验收**：`done` 只是提议，必须由 `evaluator` 插件验收；无成功工具动作不得完成（INC-007）。
9. **沙箱 fail-closed**：显式设置 `docker.enabled: true` 但 daemon 不可用时必须报错，禁止静默降级宿主执行；未显式配置时 `auto` 按 daemon 可用性选择，不可用则回退宿主 Shell（INC-005 / INC-008）。

## 4. 开发命令（改完必须跑）

```bash
make verify        # 一键 Harness 校验（信息层 + 约束层 + 自动化层）
make build         # 编译
make test          # 全部测试
make vet           # go vet
make race          # race detector
make harness-check # 仅跑 Harness 自检
```

**提交前至少 `make verify` 全绿。** 不允许用 `go test` 单点通过来代替全量校验。

## 5. 安全红线

- 不得删除或弱化 `sandbox/policy.go` 中的默认 block/approve 规则。
- 不得让 `ValidatePath` 接受逃逸 workDir 的路径（除非显式配置 `allow_outside_workdir`）；符号链接必须 canonical 化后再判定（INC-003）。
- 不得把 API Key 写入代码、测试或日志。
- 不得在工具实现中直接拼接 shell 字符串；必须 shell-quote 或走 ShellTool 封装（INC-002）。
- 不得把「后端不可用」当作「降级到更低隔离级别」处理（INC-005）。

## 6. 变更协议（Harness 闭环）

每修复一个 bug，必须在 `docs/INCIDENTS.md` 登记，并在代码中补一个**能复现该 bug 的回归测试**。规则很简单：**Agent 每翻一次车，就往 Harness 里加一个检查点**。没有检查点的修复不算完成。
