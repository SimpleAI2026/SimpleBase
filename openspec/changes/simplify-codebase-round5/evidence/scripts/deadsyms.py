#!/usr/bin/env python3
"""统计 `deadcode` 报告的不可达函数：代码行数、其他生产文件引用数、测试文件引用数。

用法（在仓库根执行）：
  deadcode -test=false ./cmd/... > /tmp/deadcode-root.txt
  python3 openspec/changes/simplify-codebase-round5/evidence/scripts/deadsyms.py . /tmp/deadcode-root.txt

只看根模块（跳过嵌套独立模块与 packages/go-sdk）。嵌套模块 gocloudagent 要在其目录内用
`GOWORK=off deadcode ./cmd/...` 与 `GOWORK=off deadcode ./...` 各跑一次，取两份结果的交集。
"""
import os, re, subprocess, sys

root, report = sys.argv[1], sys.argv[2]
skip_pkgs = ('packages/go-sdk', 'gofunction/', 'gocloudagent/', 'gosandbox/', 'godatabase/')
rows = []
for line in open(report, encoding='utf-8'):
    m = re.match(r'^([^:]+):(\d+):\d+: unreachable func: (.+)$', line.strip())
    if not m:
        continue
    f, ln, name = m.group(1), int(m.group(2)), m.group(3)
    if f.startswith(skip_pkgs):
        continue
    src = open(os.path.join(root, f), encoding='utf-8').read().split('\n')
    depth, started, end = 0, False, ln
    for i in range(ln - 1, len(src)):
        depth += src[i].count('{') - src[i].count('}')
        if '{' in src[i]:
            started = True
        if started and depth == 0:
            end = i + 1
            break
    body = [l for l in src[ln - 1:end] if l.strip() and not l.strip().startswith('//')]
    sym = name.split('.')[-1]
    out = subprocess.run(['grep', '-rIlE', r'\b' + re.escape(sym) + r'\b', '--include=*.go',
                          'internal', 'cmd', 'packages', 'bench', 'tools'],
                         cwd=root, capture_output=True, text=True).stdout.split()
    prod = [x for x in out if not x.endswith('_test.go') and x != f]
    test = [x for x in out if x.endswith('_test.go')]
    rows.append((f, ln, name, len(body), len(prod), len(test)))
print(f"{'LOC':>4} {'otherProdFiles':>14} {'testFiles':>9}  symbol  (file:line)")
tot = 0
for f, ln, name, n, p, t in rows:
    tot += n
    print(f"{n:4d} {p:14d} {t:9d}  {name}  ({f}:{ln})")
print('TOTAL LOC (function bodies):', tot, ' count:', len(rows))
