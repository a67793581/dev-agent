---
layout: default
title: DevAgent — 开发文档索引
---

# 文档索引（开发用）

> 按任务路由。先读仓库根目录的 `AGENTS.md`（项目入口地图），再按下面的索引精确取用，避免全量扫描浪费上下文。

| 我要做什么 | 先读 | 再读 |
|-----------|------|------|
| 了解微内核 + 插件架构 | [ARCHITECTURE.md](ARCHITECTURE.md) §1–§2 | `internal/kernel/kernel.go`、`main.go` |
| 新增一个插件（换模型/沙箱/评估器） | [decisions/0002-everything-is-a-plugin.md](decisions/0002-everything-is-a-plugin.md) | `internal/plugins/<能力>/`、`kernel/services.go` |
| 修改或新增工具 | `AGENTS.md` §3/§5 | `internal/tools/tools.go`、`internal/plugins/tools/builtin.go` |
| 修改沙箱与安全策略 | `AGENTS.md` §5 | `internal/sandbox/driver.go`、`policy.go`、`path.go` |
| 修改 Agent 决策循环 | [ARCHITECTURE.md](ARCHITECTURE.md) §4 | `internal/agent/agent.go`（只经内核解析能力） |
| 修改会话日志 / resume / replay | `internal/session/store.go`、`recorder.go` | `internal/plugins/session/plugin.go` |
| 修改完成验收门禁 | `internal/evaluator/evaluator.go` | `internal/plugins/evaluator/plugin.go` |
| 修改提示词/上下文拼装 | `internal/prompt/prompt.go` | `internal/prompt/loader.go` |
| 修改输出协议（JSON 命令块） | `internal/parser/parser.go` | `internal/prompt/prompt.go` §Output Format |
| 理解某个设计决策 | `docs/decisions/` 目录 | 对应源码 |
| 修复了一个 bug，登记防回归检查点 | [INCIDENTS.md](INCIDENTS.md) | 补回归测试 |
| 跑校验 / 提交前检查 | 仓库根 `Makefile` 的 `verify` 目标 | `scripts/harness-check.sh` |

## 文档清单

- `AGENTS.md`（仓库根）— Agent 入口地图，最高优先级
- `docs/AGENT-INDEX.md`（本文件）— 文档索引与任务路由表
- `docs/ARCHITECTURE.md` — 微内核、标准插件、依赖规则、数据流
- `docs/decisions/0001-harness-engineering.md` — 采用 Harness 三阶段治理的决策记录
- `docs/decisions/0002-everything-is-a-plugin.md` — 万物皆插件的架构决策
- `docs/INCIDENTS.md` — 事故→检查点登记册（含 INC-005/006/007）

> 注：`docs/index.md` 是 GitHub Pages 的公开介绍页，保持独立，不作为开发索引。
