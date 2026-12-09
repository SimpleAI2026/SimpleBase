#!/usr/bin/env python3
"""扫描 Go 源文件的函数长度与疑似重复实现，用于简化评估。"""
import re
import sys
from pathlib import Path

ROOTS = sys.argv[1:] or ["."]
FUNC_RE = re.compile(r"^func\s+(?:\([^)]*\)\s*)?(\w+)\s*\(")


def scan_file(path: Path):
    lines = path.read_text(errors="ignore").split("\n")
    out = []
    i = 0
    n = len(lines)
    while i < n:
        m = FUNC_RE.match(lines[i])
        if not m:
            i += 1
            continue
        start = i
        depth = 0
        seen = False
        j = i
        while j < n:
            line = re.sub(r'"(\\.|[^"\\])*"', '""', lines[j])
            line = re.sub(r"`[^`]*`", "``", line)
            line = re.sub(r"//.*$", "", line)
            depth += line.count("{") - line.count("}")
            if "{" in line:
                seen = True
            if seen and depth <= 0:
                break
            j += 1
        body = "\n".join(lines[start:j + 1])
        out.append((m.group(1), start + 1, j + 1, j - start + 1, body))
        i = j + 1
    return out


funcs = []
for root in ROOTS:
    for p in Path(root).rglob("*.go"):
        if p.name.endswith("_test.go") or "/vendor/" in str(p):
            continue
        try:
            funcs.extend((str(p),) + f for f in scan_file(p))
        except Exception as e:
            print(f"ERR {p}: {e}", file=sys.stderr)

print("=== 最大函数 (>=90 行) ===")
for path, name, s, e, ln, _ in sorted(funcs, key=lambda x: -x[4])[:60]:
    if ln >= 90:
        print(f"{ln:5d} {path}:{s}-{e} {name}")

print("\n=== 跨包同名私有函数 (>=3 处) ===")
byname = {}
for path, name, s, e, ln, body in funcs:
    if name[0].islower():
        byname.setdefault(name, []).append((path, s, ln))
for name, items in sorted(byname.items(), key=lambda kv: -len(kv[1])):
    pkgs = {str(Path(p).parent) for p, _, _ in items}
    if len(pkgs) >= 3:
        print(f"{name}: {len(items)} 处 / {len(pkgs)} 包 -> " + ", ".join(sorted(pkgs)[:6]))

print("\n=== 近似重复函数体 (归一化后 >=20 行) ===")
norm = {}
for path, name, s, e, ln, body in funcs:
    if ln < 20:
        continue
    key = re.sub(r"\s+", "", body)
    key = re.sub(r"\b\w+\b", "x", key)
    norm.setdefault((key, ln), []).append((path, name, s))
for (key, ln), items in sorted(norm.items(), key=lambda kv: -kv[0][1]):
    uniq = {(p, n) for p, n, _ in items}
    if len(uniq) > 1:
        print(f"{ln} 行 x{len(uniq)}: " + "; ".join(f"{p}:{s} {n}" for p, n, s in items[:5]))
