#!/usr/bin/env bash
# Harness self-check: verifies the three governance layers are intact.
# Called by `make harness-check` and CI. Exits non-zero on any failure.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

pass=0
fail=0

ok()   { printf '  \033[32m✓\033[0m %s\n' "$1"; pass=$((pass+1)); }
bad()  { printf '  \033[31m✗\033[0m %s\n' "$1"; fail=$((fail+1)); }
info() { printf '\n\033[1m%s\033[0m\n' "$1"; }

# ---------------------------------------------------------------------------
info "Layer 1 — Information (agent-readable map & index)"
# ---------------------------------------------------------------------------
for f in AGENTS.md docs/ARCHITECTURE.md docs/AGENT-INDEX.md docs/INCIDENTS.md \
         docs/decisions/0001-harness-engineering.md \
         docs/decisions/0002-everything-is-a-plugin.md; do
  if [[ -s "$f" ]]; then ok "$f exists and is non-empty"; else bad "$f missing or empty"; fi
done

# AGENTS.md must declare the key sections the agent relies on.
for section in "目录地图" "架构约束" "开发命令" "安全红线" "变更协议"; do
  if grep -q "$section" AGENTS.md 2>/dev/null; then ok "AGENTS.md section: $section"; else bad "AGENTS.md missing section: $section"; fi
done

# Startup must be diagnosable without reading the source.
if grep -q '"check-config"' main.go; then
  ok "-check-config flag available for startup diagnosis"
else
  bad "-check-config flag missing (users cannot inspect resolved config)"
fi

# Configuration docs must not drift from code: every env var the binary reads
# has to be documented in .env.example. LANG is a locale hint, not a setting.
env_vars=$(grep -hoE 'os\.Getenv\("[A-Z0-9_]+"\)' main.go internal/llm/client.go 2>/dev/null \
           | sed -E 's/os\.Getenv\("([A-Z0-9_]+)"\)/\1/' | sort -u)
undocumented=""
for v in $env_vars; do
  [[ "$v" == "LANG" ]] && continue
  grep -qE "^#? *${v}=" .env.example 2>/dev/null || undocumented="$undocumented $v"
done
if [[ -z "$undocumented" ]]; then
  ok ".env.example documents every config env var"
else
  bad ".env.example missing env var(s):$undocumented"
fi

# ---------------------------------------------------------------------------
info "Layer 2 — Constraints (mechanical architecture & safety checks)"
# ---------------------------------------------------------------------------
if go test ./internal/architecture/ >/dev/null 2>&1; then
  ok "architecture dependency constraints"
else
  bad "architecture dependency constraints (run go test ./internal/architecture/ -v)"
fi

# Path tools must be registered in BOTH maps, otherwise sandbox checks can be bypassed.
if grep -q '"read_file": "path"' internal/tools/tools.go && grep -q '"read_file": "path"' internal/sandbox/sandbox.go; then
  ok "path-tool registration present in tools + sandbox"
else
  bad "path-tool registration missing in one of tools.go / sandbox.go"
fi

# Default dangerous-command rules must not be weakened to an empty list.
block_count=$(grep -c '`\\b' internal/sandbox/policy.go || true)
if [[ "$block_count" -ge 5 ]]; then ok "default shell block rules intact ($block_count patterns)"; else bad "default shell block rules appear weakened"; fi

if go vet ./... >/dev/null 2>&1; then ok "go vet clean"; else bad "go vet reported issues"; fi

unformatted=$(gofmt -l . 2>/dev/null)
if [[ -z "$unformatted" ]]; then
  ok "gofmt clean"
else
  bad "gofmt needed: $(echo "$unformatted" | tr '\n' ' ')"
fi

# Plugin architecture: kernel purity, plugin wiring, no bypass in main.
for p in llm tools sandbox session contextpolicy evaluator subagent loop; do
  if [[ -d "internal/plugins/$p" ]]; then ok "standard plugin present: $p"; else bad "standard plugin missing: $p"; fi
done
if grep -q 'kernel.New()' main.go && grep -q 'agent.NewFromKernel' main.go; then
  ok "main assembles capabilities through the kernel"
else
  bad "main does not assemble through the kernel"
fi
if grep -q 'falling back to direct shell execution' main.go; then
  bad "fail-open Docker fallback detected (INC-005)"
else
  ok "no silent Docker-to-host fallback"
fi
if grep -q 'VerifyModelVisible' internal/agent/agent.go; then
  ok "model-visible guard enforced before LLM calls"
else
  bad "model-visible guard missing from agent loop"
fi
if grep -q 'evaluator.Evaluate' internal/agent/agent.go; then
  ok "independent evaluator gate enforced before done"
else
  bad "agent accepts done without independent evaluation"
fi

# ---------------------------------------------------------------------------
info "Layer 3 — Automation (feedback loop & regression discipline)"
# ---------------------------------------------------------------------------
incident_count=$(grep -cE '^### INC-[0-9]+ ' docs/INCIDENTS.md || true)
if [[ "$incident_count" -ge 1 ]]; then ok "incident register has $incident_count entry/entries"; else bad "incident register has no entries"; fi

# Every incident entry should point to at least one checkpoint.
missing_checkpoint=$(awk '/^### INC-/{entry=$0; found=0} /检查点：/{if(entry!="") found=1} /^---$/{if(entry!="" && found==0){print entry; entry=""}}' docs/INCIDENTS.md)
if [[ -z "$missing_checkpoint" ]]; then ok "every incident has a checkpoint"; else bad "incident(s) missing checkpoint: $missing_checkpoint"; fi

if go test ./... >/dev/null 2>&1; then ok "full test suite passes"; else bad "full test suite failed (run go test ./...)"; fi

# ---------------------------------------------------------------------------
printf '\n%s\n' "Harness check: $pass passed, $fail failed"
if [[ "$fail" -gt 0 ]]; then exit 1; fi
printf '%s\n' "✅ All Harness checks passed"
exit 0
