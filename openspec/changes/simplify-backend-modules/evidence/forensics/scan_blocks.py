#!/usr/bin/env python3
"""块级重复检测：归一化后滑动窗口，找出跨文件重复的连续代码块。"""
import hashlib
import re
import sys
from pathlib import Path

ROOTS = sys.argv[1:] or ["."]
WIN = 12
STEP = 4

ID_RE = re.compile(r"[A-Za-z_]\w*")
NUM_RE = re.compile(r"\b\d+(\.\d+)?\b")


def norm(line: str) -> str:
    line = re.sub(r"//.*$", "", line).strip()
    if not line:
        return ""
    line = re.sub(r'"(?:\\.|[^"\\])*"', '"S"', line)
    line = re.sub(r"`[^`]*`", '"S"', line)
    line = NUM_RE.sub("N", line)
    line = ID_RE.sub("I", line)
    return re.sub(r"\s+", "", line)


files = []
for root in ROOTS:
    for p in Path(root).rglob("*.go"):
        if p.name.endswith("_test.go") or "/vendor/" in str(p):
            continue
        files.append(p)

windows = {}
for p in files:
    lines = p.read_text(errors="ignore").split("\n")
    nl = [(i + 1, norm(l)) for i, l in enumerate(lines)]
    nl = [(no, n) for no, n in nl if n]
    for i in range(0, max(0, len(nl) - WIN), STEP):
        chunk = nl[i:i + WIN]
        if sum(1 for _, n in chunk if n) < WIN:
            continue
        key = hashlib.md5("\n".join(n for _, n in chunk).encode()).hexdigest()
        windows.setdefault(key, []).append((str(p), chunk[0][0], chunk[-1][0]))

groups = []
for key, locs in windows.items():
    uniq = {(f, s) for f, s, _ in locs}
    if len({f for f, _ in uniq}) < 2:
        continue
    groups.append((key, sorted(uniq)))

# 合并同一文件对之间的相邻窗口，避免同一段重复被切碎
print(f"=== 跨文件重复块 (窗口 {WIN} 行) 共 {len(groups)} 组 ===")
seen_pairs = set()
for key, locs in sorted(groups, key=lambda g: -len(g[1]))[:40]:
    pair = tuple(sorted(locs)[:3])
    if pair in seen_pairs:
        continue
    seen_pairs.add(pair)
    print(f"- {len(locs)} 处: " + " | ".join(f"{f}:{s}" for f, s in locs[:6]))
