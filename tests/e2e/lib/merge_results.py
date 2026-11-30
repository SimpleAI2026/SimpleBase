#!/usr/bin/env python3
"""合并并行 UI E2E 分片，保持 run.sh 的 results/summary/screenshots 布局。"""

import argparse
import json
import os
import shutil
import time


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", required=True)
    parser.add_argument("--started", type=int, required=True)
    parser.add_argument("--max-duration", required=True)
    parser.add_argument("--idle-timeout", required=True)
    parser.add_argument("shards", nargs="+")
    args = parser.parse_args()

    os.makedirs(os.path.join(args.output, "screenshots"), exist_ok=True)
    records = []
    for shard in args.shards:
        results = os.path.join(shard, "results.jsonl")
        if os.path.exists(results):
            with open(results) as source:
                records.extend(json.loads(line) for line in source if line.strip())
        screenshots = os.path.join(shard, "screenshots")
        if os.path.isdir(screenshots):
            for name in os.listdir(screenshots):
                shutil.copy2(os.path.join(screenshots, name), os.path.join(args.output, "screenshots", name))

    records.sort(key=lambda item: (item["module"], item["case"]))
    with open(os.path.join(args.output, "results.jsonl"), "w") as output:
        for record in records:
            output.write(json.dumps(record, ensure_ascii=False, separators=(",", ":")) + "\n")

    modules = {}
    for record in records:
        module = modules.setdefault(record["module"], {"total": 0, "ok": 0, "fail": 0, "skip": 0, "ms": 0, "fails": []})
        module["total"] += 1
        module["ms"] += record.get("ms", 0)
        if record["ok"] is True:
            module["ok"] += 1
        elif record["ok"] == "skip":
            module["skip"] += 1
        else:
            module["fail"] += 1
            bad = [step for step in record.get("steps", []) if not step.get("ok")]
            details = [f"{step['name']}: {step.get('detail', '')}" for step in bad]
            module["fails"].append((record["case"], record["desc"], details))

    total = len(records)
    ok = sum(record["ok"] is True for record in records)
    fail = sum(record["ok"] is False for record in records)
    skip = sum(record["ok"] == "skip" for record in records)
    minutes = round((time.time() - args.started) / 60, 1)
    with open(os.path.join(args.output, "summary.md"), "w") as output:
        output.write("# UI E2E 测试汇总\n\n")
        output.write("- 执行环境：applevm 沙盒（仓库只读共享，写入落在虚拟机磁盘）\n")
        output.write(f"- SIMPLEBASE_SANDBOX_MAX_DURATION：{args.max_duration}\n")
        output.write(f"- SIMPLEBASE_SANDBOX_IDLE_TIMEOUT：{args.idle_timeout}\n")
        output.write(f"- 用例：{total}（通过 {ok} / 失败 {fail} / 跳过 {skip}）\n- 总耗时：约 {minutes} 分钟\n")
        output.write(f"- 生成时间：{time.strftime('%Y-%m-%d %H:%M:%S')}\n\n")
        output.write("## 按模块\n\n| 模块 | 用例 | 通过 | 失败 | 跳过 | 耗时 |\n| --- | --- | --- | --- | --- | --- |\n")
        for name in sorted(modules):
            module = modules[name]
            output.write(f"| {name} | {module['total']} | {module['ok']} | {module['fail']} | {module['skip']} | {module['ms']/1000:.1f}s |\n")
        if fail:
            output.write("\n## 失败明细\n\n")
            for name in sorted(modules):
                for case, description, details in modules[name]["fails"]:
                    output.write(f"### {name}/{case} — {description}\n\n")
                    for detail in details:
                        output.write(f"- {detail}\n")
                    output.write("\n")
        error_steps = [(r["module"], r["case"], s) for r in records for s in r.get("steps", []) if s.get("name") == "console-errors" and not s.get("ok")]
        if error_steps:
            output.write("\n## console error 汇总\n\n")
            for module, case, step in error_steps:
                output.write(f"- {module}/{case}: {step.get('detail', '')[:300]}\n")
        output.write("\n## 缺陷清单\n\n| # | 级别 | 描述 | 复现 | 截图 |\n| --- | --- | --- | --- | --- |\n| 1 |  | （执行中发现的 UI 缺陷记录于此） |  |  |\n")
    print(f"[summary] total={total} ok={ok} fail={fail} skip={skip} ({minutes} min)")
    return 1 if fail else 0


if __name__ == "__main__":
    raise SystemExit(main())
