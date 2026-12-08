# 事故 → 检查点登记册

> Harness Engineering 的核心闭环：**Agent 每翻一次车，就往 Harness 里加一个检查点**。
> 每修复一个 bug，必须在此登记，并在代码中补充一个能复现该问题的回归测试。
> 没有检查点的修复不算完成。

## 格式

```
INC-XXX — 简短标题（实际条目使用 ### 开头）
- 现象：
- 根因：
- 检查点：<测试文件/函数 或 脚本/规则>
- 日期：
```

---

### INC-001 — 架构约束文档与实际依赖不一致
- 现象：约束测试首次运行发现 `internal/tools` 依赖 `internal/skill`，而文档声明 tools 只能依赖 sandbox。
- 根因：文档在描述架构时遗漏了 `read_skill` 工具对叶子包 `skill` 的合法依赖；约束若照搬错误文档会误伤正常代码。
- 检查点：`internal/architecture/constraints_test.go::TestToolsOnlyDependsOnAllowedPackages`（白名单明确为 sandbox + skill，并同步修正 `docs/ARCHITECTURE.md`）。
- 日期：2026-12-08

---

### INC-002 — grep 工具的模式与路径可注入任意 Shell 命令（P0）
- 现象：`GrepTool.Execute` 把 LLM 输出的 `pattern` 和 `path` 用单引号直接拼进 shell 字符串。构造 `x'; touch /tmp/PWNED; echo '` 作为 pattern 即可在 workDir 内执行任意命令，且该内部 shell 调用绕过了 `ShellPolicy` 风险检查。回归测试首次运行成功创建了 `PWNED` 文件，确认漏洞真实存在。
- 根因：参数拼接时未对单引号转义；且工具内部直接调用 `ShellTool` 不经 `Registry.Execute` 的沙箱检查。
- 检查点：`internal/tools/shell_test.go::TestGrepTool_Execute_PatternCannotInjectShell` 与 `::TestGrepTool_Execute_PathCannotInjectShell`；修复为 `shellQuote()` 转义所有 shell 参数。
- 日期：2026-12-08

---

### INC-003 — 符号链接可绕过 workDir 逃逸检查（P0）
- 现象：`ValidatePath` 的逃逸检查只做 `filepath.Abs`/`Rel` 字符串运算，只有 deny 检查做了 `EvalSymlinks`。workDir 内若有符号链接指向一个非敏感的外部目录，`write_file`/`read_file` 等工具可经该链接读写 workDir 之外。回归测试 `TestValidatePath_SymlinkEscapeRejected` 首次运行确认 `ValidatePath` 放行了逃逸路径。
- 根因：逃逸判定与符号链接解析不一致；新文件不存在时 `EvalSymlinks` 失败，原实现直接回退到未解析路径。
- 检查点：`internal/sandbox/sandbox_test.go::TestValidatePath_SymlinkEscapeRejected`；修复为 `resolveSymlinksInPath()` 对最深已存在祖先解析符号链接后重拼尾部，逃逸与 deny 两侧统一使用 canonical 路径，allow_outside_workdir 也同步 canonical 化。
- 日期：2026-12-08

---

### INC-004 — Shell 输出与观察结果按字节截断会破坏 UTF-8（P1）
- 现象：`truncateOutput` 与 `prompt.BuildObservation` 用 `output[:half]` 按字节切片。当输出含中文（项目明确支持中文 UI）时，切片点落在多字节字符中间，模型收到含 U+FFFD 替换字符的乱码。回归测试 `TestTruncateOutput_PreservesUTF8` 首次运行确认出现替换字符。
- 根因：以字节为单位切分字符串，未按 Unicode rune 边界对齐。
- 检查点：`internal/tools/shell_test.go::TestTruncateOutput_PreservesUTF8` 与 `internal/prompt/prompt_test.go::TestBuildObservation_TruncatedPreservesUTF8`；修复为 `runesHeadWithinBytes`/`runesTailWithinBytes`——仍以字节预算判断超长，但按 rune 边界切分。
- 日期：2026-12-08

---

### INC-005 — Docker 不可用时静默降级到宿主 shell（P0，fail-open）
- 现象：`main.go` 中 Docker 配置启用但 `DockerAvailable()` 为 false 时，仅打印警告后继续以宿主 shell 执行。用户以为在容器隔离中运行，实际获得宿主机权限。
- 根因：安全后端选择采用 fail-open 语义，把「后端不可用」当作「使用降级后端」处理，没有让用户显式确认权限放宽。
- 检查点：`internal/sandbox/driver_test.go::TestDockerDriverFailClosedWhenUnavailable`；`DockerDriver.Check` 在后端不可用时拒绝所有工具；`main.go` 的 `-sandbox-driver=auto` 在 Docker 不可用时直接报错退出，只有显式 `-sandbox-driver=local` 才可宿主执行。
- 日期：2026-12-08

---

### INC-006 — 辅助模型调用会覆盖主会话的可重建快照（P1）
- 现象：把 `debug_code` 的模型上下文与主线上下文写入同一个快照流后，`Replay` 取最后一条快照得到的是 debug 上下文，导致下一轮 `VerifyModelVisible` 误判主会话「未被记录」。
- 根因：事件流只有一个隐式 stream，辅助调用与主线调用共享命名空间。
- 检查点：`internal/session/session_test.go::TestModelVisibleGuard` 与 agent 侧 `TestAgent_SessionLogRecordsModelVisibleContext`；快照新增 `stream` 字段，`ReplayStream(store, stream)` 按流重建，debug 调用使用 `"debug"` 流。
- 日期：2026-12-08

---

### INC-007 — Agent 可无证据自报成功（P1）
- 现象：旧测试中模型输出 `done` 即 `return nil`；4 个测试验证了「零次成功工具调用也能完成任务」。启用 Evaluator 门禁后这些测试全部失败，证明旧契约本身是错误的。
- 根因：完成判定由 Agent 自己做出，没有独立验收方；`make verify` 是提交时静态门禁，不能替代运行时验收。
- 检查点：`internal/evaluator/evaluator_test.go::TestEvidenceEvaluatorRejectsPrematureVictory` 与 `internal/agent/agent_test.go::TestAgent_EvaluatorRejectsPrematureDone`；`done` 只是提议，必须由 `evaluator` 插件验收；可用 `-verify "go test ./..."` 挂载真实命令验证器。
- 日期：2026-12-08

---

### INC-008 — 未配置 Docker 时默认后端导致无 Docker 的机器无法启动（P0，可用性）
- 现象：在没有任何 `.devagent/sandbox.yaml` 的机器上（典型情况：装了 docker CLI 但 daemon 没运行），`devagent` 一律把后端解析为 `docker`，随即被 fail-closed 拒绝启动。`-check-config` 首次实跑即暴露此问题——即使用户配好了 `OPENAI_API_KEY` 仍然起不来。
- 根因：`DockerConfig.DockerEnabled()` 在 `Enabled == nil`（未配置）时返回 `true`，而 `auto` 把「默认值」误当成「用户显式要求 Docker」，完全不看 daemon 是否真的可用。
- 检查点：`main_test.go::TestResolveDriverName`（覆盖 nil / 显式 true / 显式 false × daemon 可用性共 7 个用例）。`resolveDriverName` 仅在 **显式** `docker.enabled: true` 时强制 docker 并保持 fail-closed；默认值下依据 daemon 实际可用性选择，不可用则回退 `local`。这是对 INC-005 的精确化，**未削弱 fail-closed**：显式要求 docker 但不可用时仍然直接报错。
- 日期：2026-12-08

---

<!-- 新增事故请追加在上方，不要删除历史记录。 -->
