# 架构说明

## 1. 总览：微内核 + 插件

```
┌──────────────────────────────────────────────────────┐
│ main.go — 唯一装配点                                  │
│  kernel.New() → Use(各插件) → agent.NewFromKernel()   │
└───────────────────────┬──────────────────────────────┘
                        ▼
┌──────────────────────────────────────────────────────┐
│ internal/kernel — 纯微内核（零内部依赖）               │
│  Provide / Resolve / Inject · On / Emit · Use / Close │
└───────────────────────┬──────────────────────────────┘
                        ▼ 服务名契约
  ┌──────────────┬──────────────┬──────────────┬──────────────┐
  │ llm.provider │ sandbox.driver│ tools.registry│ session.log  │
  ├──────────────┼──────────────┼──────────────┼──────────────┤
  │context.policy│  evaluator   │ loop.strategy│  agent         │
  └──────────────┴──────────────┴──────────────┴──────────────┘
                        ▲
                        │ 解析全部能力，不含任何具体实现
             internal/agent（薄编排器）
```

**铁律**：内核没有业务逻辑；Agent 不 `new` 任何能力；插件之间只通过服务名和事件主题协作。由 `internal/architecture/constraints_test.go` 中的 `TestKernelIsPure` / `TestEveryPluginDependsOnKernel` / `TestMainAssemblesThroughKernel` / `TestAgentProductionPathResolvesFromKernel` 机械校验。

## 2. 默认标准插件

| 插件名 | 提供服务 | 实现 | 可逆副作用 |
|--------|---------|------|-----------|
| `llm.openai` | `llm.provider` | OpenAI 兼容 Chat/SSE 适配器 | 无 |
| `sandbox.local` | `sandbox.driver` | 宿主执行 + 策略检查 | 无 |
| `sandbox.docker` | `sandbox.driver` | 持久容器执行，fail-closed | 逆序停止容器 |
| `tools.builtin` | `tools.registry` | 文件/Shell/搜索/技能/批处理工具 | 无 |
| `session.jsonl` | `session.log` | append-only JSONL 事件流 | 关闭文件、记录 end |
| `context.trim` | `context.policy` | 保留 system + 首任务 + 最近消息 | 无 |
| `evaluator.default` | `evaluator` | 证据门禁 + 可选验证命令 | 无 |
| `loop.budget` | `loop.strategy` | 固定迭代预算 + 可选连续失败早停 | 无 |
| `subagent.delegate` | （注册 `delegate` 工具） | 子 Agent 委派 | 无 |

替换任一插件只需在 `main.go` 里换一行 `k.Use(...)`，Agent 与其余插件不变。

## 3. 底层能力包（叶子）

`llm` / `parser` / `prompt` / `sandbox` / `skill` / `config` / `session` / `evaluator` / `contextpolicy` / `kernel` 都是叶子或近叶子包，互不形成环。`sandbox` 与 `kernel` 必须零内部依赖。

| 包 | 职责 | 不应做的事 |
|----|------|-----------|
| `kernel` | 服务注册、事件总线、插件生命周期 | 不含业务逻辑 |
| `agent` | 薄 ReAct 编排、事件记录、门禁调用 | 不直接 new 具体能力 |
| `llm` | Provider 接口 + OpenAI 兼容实现 | 不理解工具语义 |
| `parser` | 提取 `<think>`、JSON 命令块、代码块 | 不执行命令 |
| `prompt` | 系统提示词、项目上下文、观察结果 | 不做策略判定 |
| `tools` | 注册表 + 工具实现 + PTC batch | 不自行做沙箱判定 |
| `sandbox` | 路径校验、风险分级、Driver 接口 | 不调用业务工具 |
| `session` | append-only 事件流、Replay、可见性校验 | 不依赖具体存储实现 |
| `evaluator` | 独立验收契约与默认实现 | 不被 Agent 绕过 |
| `contextpolicy` | 可插拔上下文压缩策略 | 不写死在 Agent 循环里 |
| `skill` | 发现并加载 `SKILL.md` | 不执行技能内容 |
| `config` | 加载 .env | 不做沙箱配置解析 |

## 4. 一次任务的数据流

1. `main` 解析参数 → 加载 .env → 选择沙箱后端（**fail-closed**：显式启用 Docker 但不可用则报错；未显式配置时按 daemon 可用性选择，不可用回退宿主 Shell，见 INC-008）。
2. 显式装配内核插件 → `agent.NewFromKernel` 从内核解析五类服务。
3. `agent.Run`：构建文件树 + 注入 `AGENTS.md` + 发现技能 → 初始消息。
4. 每轮循环：
   - `session.RecordMessages` + `VerifyModelVisible`：**进入模型前的上下文必须能从事件流重建**，否则直接失败。
   - LLM 调用 → `parser.ParseCommands` → 命令分发。
   - `done` **只是提议**：必须由 `evaluator` 插件验收（默认检查有成功工具动作；`-verify "go test ./..."` 挂载真实命令验证）。不通过则回灌 observation 继续迭代。
   - 工具执行经 `tools.Registry` → `sandbox.Checker`（由 Driver 插件提供）→ 实现。
   - 每次调用与结果都写入 append-only 事件流。
   - 上下文压缩由 `context.policy` 插件执行，压缩事件也入日志。
5. 会话可用 `-resume <id>` 从事件流重建上下文后继续。

## 5. 扩展点

- **换模型**：实现 `llm.Provider`，用 `llmplugin.NewWithProvider` 替换 `llm.openai`。
- **换沙箱**：实现 `sandbox.Driver`，用 `sandboxplugin.NewWithDriver` 注册。
- **新工具**：实现 `tools.Tool` → 在自定义插件里 `registry.Register(...)`；若接受路径，同步登记到 `pathArgForTool`。
- **新验证器**：实现 `evaluator.Evaluator`，用 `evalplugin.NewWithEvaluator` 替换。
- **新上下文策略**：实现 `contextpolicy.Policy`，用 `ctxplugin.NewWithPolicy` 替换。
- **PTC 批量调用**：模型可用 `batch` 工具一次提交多个调用，`{{N.output}}` 引用前向结果，中间数据留在执行环境。
- **子 Agent**：`delegate` 工具由插件注册，主 Agent 无感知。
- **新技能**：`.devagent/skills/<name>/SKILL.md`（frontmatter）。
- **项目地图**：根目录 `AGENTS.md` 自动注入上下文。

## 6. 已知边界

- 沙箱 Shell 风险判定基于正则，不是完整 shell 语法解析；工具内部禁止拼接命令字符串（INC-002）。
- `buildFileTree` 只展开 3 层且隐藏点开头目录，是概览而非完整清单。
- 事件流的辅助模型调用使用独立 `stream`（`debug`），主线用 `main`；`Replay` 默认重建 `main`（INC-006）。
- `agent.New` 是兼容构造函数，内部装配标准插件集；新代码必须用 `NewFromKernel`。
- 子 Agent 与主 Agent 共享工具注册表；其上下文写入 `subagent` 事件类型，但模型消息流不做跨 Agent 合并。
