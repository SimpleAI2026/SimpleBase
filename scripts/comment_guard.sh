#!/usr/bin/env bash
# comment_guard.sh：简化期间的注释保护（openspec/changes/simplify-backend-modules）。
#
# 规则：注释只能随它所描述的代码一起消失。逐文件检查 diff 中被删除的注释行，放行条件任一成立：
#   1. 该注释与同文件被删除的代码共享标识符（≥4 个字符），即它描述的是被删代码；
#   2. 同文件新增了与它高度相似（≥0.6）的注释，即改写；或同批 diff 的新增注释与它高度相似，即纯搬移；
#   3. 整个文件被删除或重命名（重命名按相似度配对，注释随文件走）。
# 否则按「孤儿注释删除」报告并以退出码 1 失败。
# 范围：生产 .go（排除 _test.go）。默认比较工作区与 HEAD；可传 git diff 参数，如 `main...HEAD`。
#
# 已知基线：工作区在开工前就有的未提交改动可能自带孤儿删除，把这些文件路径（每行一个）写进
# COMMENT_GUARD_BASELINE 指向的文件，它们会被跳过；基线文件由 P0 检查点生成并随变更记录。
#
# 用法：
#   ./scripts/comment_guard.sh              # 工作区 vs HEAD
#   ./scripts/comment_guard.sh main...HEAD  # 指定范围
#   COMMENT_GUARD_BASELINE=.session_tmps/guard-baseline.txt ./scripts/comment_guard.sh
set -euo pipefail
cd "$(dirname "$0")/.."

range=("${@:-HEAD}")

{
  git diff -M -U0 "${range[@]}" -- '*.go' ':(exclude)*_test.go' ':(exclude).session_tmps'
  git ls-files --others --exclude-standard -- '*.go' ':(exclude)*_test.go' ':(exclude).session_tmps' |
    while IFS= read -r file; do
      git diff --no-index -- /dev/null "$file" || true
    done
} |
  python3 -c '
import os, re, sys, difflib

baseline = set()
bf = os.environ.get("COMMENT_GUARD_BASELINE")
if bf and os.path.exists(bf):
    baseline = {l.strip() for l in open(bf) if l.strip()}

IDENT = re.compile(r"[A-Za-z_][A-Za-z0-9_]{3,}")
files = {}
cur = None
deleted_file = False
for raw in sys.stdin.read().split("\n"):
    if raw.startswith("diff --git"):
        parts = raw.split(" ")
        cur = parts[3][2:] if len(parts) > 3 else None
        files[cur] = {"rm_code": [], "rm_cmt": [], "add_cmt": [], "deleted": False}
        continue
    if cur is None:
        continue
    f = files[cur]
    if raw.startswith("deleted file mode"):
        f["deleted"] = True
    elif raw.startswith("+++") or raw.startswith("---") or raw.startswith("@@"):
        continue
    elif raw.startswith("-"):
        t = raw[1:].strip()
        if not t:
            continue
        (f["rm_cmt"] if t.startswith("//") else f["rm_code"]).append(t)
    elif raw.startswith("+"):
        t = raw[1:].strip()
        if t.startswith("//"):
            f["add_cmt"].append(t)

bad = 0
added_comments = [a for f in files.values() for a in f["add_cmt"]]
for name, f in sorted(files.items()):
    if f["deleted"] or not f["rm_cmt"] or name in baseline:
        continue
    code_ids = set()
    for c in f["rm_code"]:
        code_ids.update(IDENT.findall(c))
    orphans = []
    for c in f["rm_cmt"]:
        if code_ids & set(IDENT.findall(c)):
            continue
        if any(difflib.SequenceMatcher(None, c, a).ratio() >= 0.6 for a in added_comments):
            continue
        orphans.append(c)
    if orphans:
        bad += 1
        print("孤儿注释删除 %s（%d 行）" % (name, len(orphans)))
        for c in orphans[:3]:
            print("    - " + c)
if bad:
    print("共 %d 个文件存在孤儿注释删除" % bad)
    sys.exit(1)
print("注释保护通过：没有孤儿注释删除")
'
