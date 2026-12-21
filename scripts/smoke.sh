#!/usr/bin/env bash
# smoke.sh：构建 + 全量冒烟（planv4.1 §5.5）。
# 本地验收：go build 全仓 + go vet + 云 Agent 全链路测试 + 前端构建。
# gocloudagent 与 gosandbox 是嵌套独立模块（planv6.2），根目录 ./... 不含它们，需单独进入目录。
set -euo pipefail
cd "$(dirname "$0")/.."

echo "==> gofmt -l（planv6.6 OPT-5；examples/ 云函数源码不在门禁内）"
# 工作区已删除但仍在索引里的 .go 会被 gofmt 报 lstat 失败并让 set -e 中止，先过滤掉。
unformatted="$(git ls-files '*.go' | grep -v '^examples/' | while IFS= read -r f; do [ -f "$f" ] || continue; printf '%s\n' "$f"; done | xargs gofmt -l)"
if [[ -n "$unformatted" ]]; then
  echo "以下文件未通过 gofmt：" >&2
  echo "$unformatted" >&2
  exit 1
fi
echo "==> go build ./..."
go build ./...
echo "==> 架构门禁（internal-ddd-hexagonal-implementation-plan §8.3：依赖方向 + systemdb 使用面基线）"
go test -count=1 -run 'TestArchitectureGate' ./internal/app
echo "==> (cd gocloudagent) go build + go vet（独立模块）"
(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./...)
echo "==> (cd gosandbox) go build + go vet（独立模块）"
(cd gosandbox && GOWORK=off go build ./... && GOWORK=off go vet ./...)
echo "==> (cd godatabase) go build + go vet（独立模块）"
(cd godatabase && GOWORK=off go build ./... && GOWORK=off go vet ./...)
echo "==> go vet（云 Agent 相关包）"
go vet ./internal/agentbridge ./internal/agentrun ./internal/systemdb ./internal/api ./internal/api/agenthttp ./internal/llmgateway
echo "==> 云 Agent 全链路测试（fakellm，无需 API key）"
(cd gocloudagent && GOWORK=off go test -timeout 300s -count=1 ./...)
go test -timeout 300s -count=1 ./internal/agentbridge ./internal/agentrun ./internal/systemdb ./internal/api ./internal/api/agenthttp ./internal/llmgateway
go test -timeout 300s -count=1 -run TestAgentSkillsE2E ./internal/api

if [[ -d ui && -f ui/package.json ]]; then
  echo "==> 前端构建"
  (cd ui && npm run build)
fi
echo "==> smoke passed"
