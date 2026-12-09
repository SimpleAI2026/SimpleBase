#!/usr/bin/env python3
"""统计重复代码体量：按归一化行窗口找跨位置重复，输出可去重行数上限。"""
import hashlib
import re
import sys
from collections import defaultdict
from pathlib import Path

ROOT = sys.argv[1]
WIN = 8
STEP = 1
ID_RE = re.compile(r"[A-Za-z_]\w*")
NUM_RE = re.compile(r"\b\d+(\.\d+)?\b")


def norm(line):
    s = re.sub(r"//.*$", "", line).strip()
    if not s:
        return None
    s = re.sub(r'"(?:\\.|[^"\\])*"', 'S', s)
    s = re.sub(r"`[^`]*`", 'S', s)
    s = NUM_RE.sub("N", s)
    s = ID_RE.sub("I", s)
    return re.sub(r"\s+", "", s)


files = [p for p in Path(ROOT).rglob("*.go")
         if not p.name.endswith("_test.go") and "/vendor/" not in str(p)]

windows = defaultdict(list)
info = {}
for p in files:
    raw = p.read_text(errors="ignore").split("\n")
    normed = [(i + 1, n) for i, line in enumerate(raw) if (n := norm(line))]
    info[str(p)] = len(raw)
    for i in range(len(normed) - WIN + 1):
        chunk = normed[i:i + WIN]
        key = hashlib.md5("\n".join(n for _, n in chunk).encode()).hexdigest()
        windows[key].append((str(p), chunk[0][0], chunk[-1][0]))

dup_lines = defaultdict(set)
dup_files = defaultdict(set)
blocks = 0
for key, locs in windows.items():
    if len({(f, s) for f, s, _ in locs}) < 2:
        continue
    blocks += 1
    for f, s, e in locs:
        dup_files[ROOT].add(f)
        for ln in range(s, e + 1):
            dup_lines[ROOT].add((f, ln))

total = sum(info.values())
print(f"{ROOT}: 生产总行={total} 重复块={blocks} 涉及重复行={len(dup_lines[ROOT])} ({len(dup_lines[ROOT])*100//max(total,1)}%) 涉及文件={len(dup_files[ROOT])}")

per_file = defaultdict(int)
for f, _ in dup_lines[ROOT]:
    per_file[f] += 1
print("  重复行最多的文件:")
for f, n in sorted(per_file.items(), key=lambda kv: -kv[1])[:12]:
    print(f"   {n:5d} 行  {f}")
