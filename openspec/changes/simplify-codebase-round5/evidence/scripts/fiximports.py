#!/usr/bin/env python3
"""按 go vet 的 'imported [as x] and not used' 报错删除对应 import 行；循环到无此类报错为止。
用法：python3 fiximports.py <repoRoot> <go package pattern>...
"""
import re, subprocess, sys, os
root, pats = sys.argv[1], sys.argv[2:]
rx = re.compile(r'([^\s:]+\.go):(\d+):\d+: "([^"]+)" imported(?: as \w+)? and not used')
out = None
for _ in range(20):
    out = subprocess.run(['go', 'vet', *pats], cwd=root, capture_output=True, text=True,
                         env={**os.environ, 'CGO_ENABLED': '1'})
    hits = rx.findall(out.stdout + out.stderr)
    if not hits:
        break
    for f, ln, imp in hits:
        p = os.path.join(root, f)
        lines = open(p, encoding='utf-8').read().split('\n')
        i = int(ln) - 1
        if imp in lines[i]:
            del lines[i]
        open(p, 'w', encoding='utf-8').write('\n'.join(lines))
print((out.stdout + out.stderr)[-2500:])
