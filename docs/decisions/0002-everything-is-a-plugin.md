# ADR-0002：万物皆插件（Everything is a Plugin）

- 状态：Accepted
- 日期：2026-12-08
- 相关：ADR-0001（Harness Engineering 三层治理）

## 背景

对比 DeepSeek Harness 后确认：上一轮优化解决的是「把项目当代码库治理」的信息层/约束层/自动化层，但 dev-agent 的**运行时**仍是单体硬编码——`main.go` 直接 `llm.NewClient` / `sandbox.NewSandbox` / `agent.New`，`agent.New` 内部又直接 `tools.DefaultRegistry`。换模型、换沙箱、换循环策略都要改源码。

DeepSeek 的架构不变量是：模型适配器、工具注册表、会话日志、甚至 Agent Loop 本身都是可替换插件，靠微内核的服务注册 + 事件总线协作，卸载时自动撤销副作用。

## 决策

1. 引入 `internal/kernel` 微内核，只负责三件事：服务注册表（Provide/Resolve/Inject）、事件总线（On/Emit）、插件生命周期（Use/Close）。**内核零业务依赖**，由 `TestKernelIsPure` 机械校验。
2. 所有能力以插件形式提供，统一契约：
   - `llm.provider` — 模型适配器（`llm.Provider`）
   - `sandbox.driver` — 沙箱后端（`sandbox.Driver`）
   - `tools.registry` — 工具注册表
   - `session.log` — append-only 事件流
   - `context.policy` — 上下文压缩策略
   - `evaluator` — 独立完成验收器
   - `loop.strategy` — 迭代预算与停止策略（Agent Loop 本身也可替换）
   - `agent` — 由内核服务组装出的编排器
3. 插件通过服务名交换能力，不互相 import 具体实现；`main.go` 只做显式装配，`TestMainAssemblesThroughKernel` 禁止绕过。
4. 插件 `Deactivate` 逆序执行且幂等，保证副作用可逆（Docker 容器自动停止、日志文件自动关闭）。
5. 提供默认标准插件集：OpenAI 兼容模型适配器、内置工具集、local/docker 沙箱后端、JSONL 会话日志、trim 上下文策略、命令/证据评估器、子 Agent 委派、PTC 批处理工具。

## 后果

**正面**
- 换模型只需替换一个插件，Agent 循环不变。
- 沙箱后端可插拔，且 fail-closed 成为后端契约的一部分。
- 事件日志成为模型可见上下文的唯一真相来源，resume/replay 免费获得。
- 架构约束可机械校验，而不是靠文档约定。

**代价**
- 构造路径变长，`main.go` 需要显式装配约 7 个插件。
- 兼容构造函数 `agent.New` 保留并内部装配标准插件集，仅用于旧测试；生产路径必须走 `NewFromKernel`。

## 强制检查

- `TestKernelIsPure`：内核不 import 任何 internal 包。
- `TestEveryPluginDependsOnKernel`：每个标准插件都依赖内核。
- `TestMainAssemblesThroughKernel`：main 不得出现 `agent.New(`。
- `TestAgentProductionPathResolvesFromKernel`：Agent 必须从内核解析五类服务。
