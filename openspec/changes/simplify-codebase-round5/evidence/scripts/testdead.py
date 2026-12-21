#!/usr/bin/env python3
"""统计 staticcheck U1000 在 _test.go 里报告的未使用声明（字段类跳过）及其大致行数。

用法（在仓库根执行）：
  CGO_ENABLED=1 staticcheck -checks U1000 ./internal/... > /tmp/u1000.txt
  python3 openspec/changes/simplify-codebase-round5/evidence/scripts/testdead.py . /tmp/u1000.txt
"""
import os, re, sys

root, report = sys.argv[1], sys.argv[2]
tot, per = 0, {}
for line in open(report, encoding='utf-8'):
    m = re.match(r'^([^:]+_test\.go):(\d+):\d+: (?:func|type|var|const|field) .*is unused \(U1000\)', line.strip())
    if not m or ' field ' in line:
        continue
    f, ln = m.group(1), int(m.group(2))
    src = open(os.path.join(root, f), encoding='utf-8').read().split('\n')
    depth, started, end = 0, False, ln
    for i in range(ln - 1, len(src)):
        depth += src[i].count('{') - src[i].count('}')
        if '{' in src[i]:
            started = True
        if started and depth <= 0:
            end = i + 1
            break
        if not started and i > ln - 1 and not src[i].rstrip().endswith(','):
            end = ln
            break
    n = len([l for l in src[ln - 1:end] if l.strip() and not l.strip().startswith('//')])
    per[f] = per.get(f, 0) + n
    tot += n
for f, n in sorted(per.items(), key=lambda x: -x[1]):
    print(f"{n:5d} {f}")
print('TOTAL unused test-helper lines (approx):', tot)
