# ADR 0001：采用 Harness Engineering 三阶段治理

- 状态：已采纳
- 日期：2026-12-08

## 背景

DevAgent 本身是一个让 AI Agent 改代码的工具。随着能力增强，风险不在"模型不够聪明"，而在"Agent 运行的环境是否可控"：Agent 可能找不到该读的文档、可能绕过安全约束、可能重复犯同一个错误。

## 决策

按 Harness Engineering 的三阶段路线图治理本项目：

1. **信息层（Context Engineering）**：建立 `AGENTS.md` 入口地图与 `docs/INDEX.md` 索引，并让 DevAgent 自动把 `AGENTS.md` 注入上下文。目标是 Agent 能按索引定位信息，而不是全量扫描。
2. **约束层（Architecture Constraints）**：把架构规则和安全规则写成**可机械执行的检查**（Go 测试 + 脚本 + pre-commit + CI），违规自动阻断，而不是靠口头约定。
3. **自动化层（Garbage Collection）**：建立 `make verify` 一键校验与 `docs/INCIDENTS.md` 事故登记册，形成"每修一个 bug → 加一个检查点"的闭环。

核心原则：**Humans steer. Agents execute.** 信任模型的推理能力，但用护栏限制它的运行环境。

## 后果

- 正面：新增改动有明确地图；安全规则不再依赖记忆；错误会沉淀为永久检查点。
- 代价：新增文件与检查步骤；提交前必须跑 `make verify`。
- 权衡：约束只覆盖"关键少数"规则（依赖方向、路径逃逸、命令注入），不过度限制具体写法。
