#!/usr/bin/env python3
"""按任务组生成可 `git apply` 的补丁：真实仓库工作树（a）对验证副本（b）。
用法：python3 mkpatches.py <realRoot> <copyRoot> <outDir>
补丁文件集互不相交，可按任意顺序应用。
注意：11-docs-write-conflict.patch 是手写文档补丁（验证副本不含 docs/），不由本脚本生成。
"""
import os, subprocess, sys
real, copy, out = sys.argv[1:4]
GROUPS = {
 '01-perfbench-profile-hook': ['cmd/perfbench/main.go'],
 '02-read-caches': [
    'internal/systemdb/query_cache.go','internal/systemdb/store.go','internal/systemdb/settings.go',
    'internal/systemdb/function_triggers.go','internal/systemdb/query_cache_test.go','internal/systemdb/read_cache_test.go',
    'internal/catalog/sql_repository.go','internal/catalog/sql_repository_cache_test.go',
    'internal/collection/repository.go','internal/collection/repository_cache_test.go'],
 '03-write-conflict-retry': [
    'godatabase/errmatch.go','godatabase/runtime.go','godatabase/registry/handle.go',
    'godatabase/registry/retry_conflict_test.go','internal/api/httpkit/errors.go','internal/api/httpkit/write_conflict_test.go'],
 '04-gca-idleclock-stale-timer': ['gocloudagent/cloudagent/runclock.go','gocloudagent/cloudagent/runclock_test.go'],
 '05-gca-netguard-ranges-and-dead-dial': ['gocloudagent/mcp/netguard.go','gocloudagent/mcp/netguard_test.go'],
 '06-gca-group-execute-recover': ['gocloudagent/group/engine_exec.go','gocloudagent/group/engine_panic_test.go'],
 '07-gca-dead-code-and-small-apply': [
    'gocloudagent/acp/conn.go','gocloudagent/acp/conn_test.go','gocloudagent/acp/events_test.go','gocloudagent/acp/guardrails.go',
    'gocloudagent/acp/guardrails_test.go','gocloudagent/acp/process.go','gocloudagent/acp/runner.go','gocloudagent/acp/runner_lifecycle_test.go',
    'gocloudagent/acp/runner_test.go','gocloudagent/acp/secret_test.go','gocloudagent/agentcore/callgate.go','gocloudagent/agentcore/callgate_test.go',
    'gocloudagent/cloudagent/runtime_test.go','gocloudagent/group/engine_state.go','gocloudagent/mcp/client.go','gocloudagent/mcp/client_test.go',
    'gocloudagent/mcp/limits.go','gocloudagent/mcp/naming.go','gocloudagent/mcp/naming_test.go','gocloudagent/plan/schema.go','gocloudagent/plan/tool_test.go'],
 '08-internal-dead-code': [
    'internal/collection/access_expr.go','internal/collection/access_expr_test.go',
    'internal/datasource/datasource.go','internal/datasource/guard.go','internal/datasource/service.go'],
 '09-internal-small-apply': ['internal/api/httpkit/sse.go','internal/agentbridge/skilltool.go','internal/api/iamhttp/oauth2_handler.go'],
 '10-internal-unused-test-helpers': [
    'internal/agentbridge/access_test.go','internal/agentbridge/failclosed_test.go','internal/api/agent_kernel_helpers_test.go',
    'internal/api/agenthttp/agent_e2e_harness_test.go','internal/api/agenthttp/helpers_test.go','internal/api/datahttp/helpers_test.go',
    'internal/api/filehttp/helpers_test.go','internal/api/functionhttp/helpers_test.go','internal/api/handler_validation_test.go',
    'internal/api/kernel_compat_test.go','internal/api/system_test_helpers_test.go','internal/auth/oauth2_test.go'],
}
os.makedirs(out, exist_ok=True)
seen = set()
for name, files in GROUPS.items():
    chunks = []
    for f in files:
        assert f not in seen, f
        seen.add(f)
        a, b = os.path.join(real, f), os.path.join(copy, f)
        new = not os.path.exists(a)
        r = subprocess.run(['diff', '-u', '--label', '/dev/null' if new else f'a/{f}', '--label', f'b/{f}',
                            '/dev/null' if new else a, b], capture_output=True, text=True)
        if r.returncode == 0:
            print('WARN no diff', f); continue
        txt = r.stdout
        if new:
            txt = f'diff --git a/{f} b/{f}\nnew file mode 100644\n' + txt
        else:
            txt = f'diff --git a/{f} b/{f}\n' + txt
        chunks.append(txt)
    open(os.path.join(out, name + '.patch'), 'w', encoding='utf-8').write(''.join(chunks))
    ins = sum(1 for c in chunks for l in c.split('\n') if l.startswith('+') and not l.startswith('+++'))
    dele = sum(1 for c in chunks for l in c.split('\n') if l.startswith('-') and not l.startswith('---'))
    print(f'{name}: {len(chunks)} files  +{ins} -{dele}')
