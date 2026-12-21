#!/usr/bin/env python3
# 文件说明：compare.py — 比较两份 `go test -bench` 输出并按分层门禁判定（仅 python3 标准库）
#
# 用法
#
#   python3 bench/compare.py --base perf-baseline/interp.txt --new out.txt --gate stage2
#   python3 bench/compare.py --base a.txt b.txt --new c.txt d.txt --gate final   # 同侧可传多个文件（如 interp + bench/）
#   python3 bench/compare.py --check-noise out.txt                                # 只检查 5 次运行的极差
#
# 门禁（--gate）
#   none    只打印对照表，不判定（默认）
#   stage1  阶段一进度线：ExecFib18 >= 1.5x 且 ExecArithLoop >= 1.3x
#   spike   阶段二 spike go/no-go：ExecArithLoop >= 8x、ExecFib18 >= 2.5x，两者 allocs/op <= 16
#   stage2  Tier A 几何平均 >= 10x 且每项 >= 6x；Tier B 每项 >= 3x 且几何平均 >= 4x
#   stage3  stage2 + Tier C 每项 >= 2x 且几何平均 >= 3x
#   final   stage3 + 端到端：RunJSONCacheHit >= 2x，RunJSONCacheMiss 与 BuildProgram 劣化 <= 20%
#
# 口径：每个基准取各次运行的 ns/op 中位数；加速比 = 基线中位数 / 新中位数；
# 同一侧同一基准的极差（max-min）超过中位数的 --max-noise（默认 10%）时给出噪声警告，
# 结果不可信，应在安静的机器上重跑；--strict-noise 把警告升级为失败。
# 退出码：0 通过 / 无门禁，1 门禁失败或噪声失败，2 用法或输入错误。

import argparse
import math
import re
import statistics
import sys

# 分层登记表：基准名（去掉 Benchmark 前缀与 -N 后缀）→ 层。
# 基准名保持不变，避免破坏 bench_report.md 与其他变更对它们的历史引用。
TIER_A = ["ExecArithLoop", "ExecCall100", "ExecGcdLoop", "ExecNestedLoop", "ExecFloatLoop"]
TIER_B = ["ExecFib18", "ExecMethod100", "ExecClosure100"]
TIER_C = ["ExecSlice100", "ExecMap100", "ExecString100", "ExecExternal100"]
TIER_D_SPEEDUP = ["RunJSONCacheHit"]  # 要求加速
TIER_D_NOREGRESS = ["RunJSONCacheMiss", "BuildProgram"]  # 只允许劣化 <= 20%
TIERS = {"A": TIER_A, "B": TIER_B, "C": TIER_C}

LINE_RE = re.compile(
    r"^Benchmark(?P<name>\S+?)(?:-\d+)?\s+\d+\s+(?P<ns>[\d.]+)\s+ns/op"
    r"(?:\s+(?P<bytes>[\d.]+)\s+B/op)?(?:\s+(?P<allocs>[\d.]+)\s+allocs/op)?"
)


def parse(text):
    """把 go test -bench 输出解析为 {name: {"ns": [...], "allocs": [...]}}。"""
    out = {}
    for line in text.splitlines():
        m = LINE_RE.match(line.strip())
        if not m:
            continue
        rec = out.setdefault(m.group("name"), {"ns": [], "allocs": []})
        rec["ns"].append(float(m.group("ns")))
        if m.group("allocs") is not None:
            rec["allocs"].append(float(m.group("allocs")))
    return out


def load(paths):
    merged = {}
    for p in paths:
        with open(p, encoding="utf-8") as f:
            for name, rec in parse(f.read()).items():
                dst = merged.setdefault(name, {"ns": [], "allocs": []})
                dst["ns"].extend(rec["ns"])
                dst["allocs"].extend(rec["allocs"])
    return merged


def median(xs):
    return statistics.median(xs) if xs else None


def spread(xs):
    """极差占中位数的比例；单次运行无法估计，返回 0。"""
    if len(xs) < 2:
        return 0.0
    med = statistics.median(xs)
    return (max(xs) - min(xs)) / med if med else 0.0


def geomean(xs):
    return math.exp(sum(math.log(x) for x in xs) / len(xs))


def build_rows(base, new):
    rows = {}
    for name in sorted(set(base) & set(new)):
        b, n = base[name], new[name]
        bm, nm = median(b["ns"]), median(n["ns"])
        rows[name] = {
            "base_ns": bm,
            "new_ns": nm,
            "speedup": bm / nm if nm else float("inf"),
            "base_allocs": median(b["allocs"]),
            "new_allocs": median(n["allocs"]),
            "base_noise": spread(b["ns"]),
            "new_noise": spread(n["ns"]),
        }
    return rows


def tier_of(name):
    for t, names in TIERS.items():
        if name in names:
            return t
    if name in TIER_D_SPEEDUP or name in TIER_D_NOREGRESS:
        return "D"
    return "-"


def fmt_table(rows):
    lines = ["%-22s %-4s %14s %14s %9s %9s %9s" % ("benchmark", "tier", "base ns/op", "new ns/op", "speedup", "allocs0", "allocs1")]
    for name, r in sorted(rows.items(), key=lambda kv: (tier_of(kv[0]), kv[0])):
        lines.append(
            "%-22s %-4s %14.0f %14.0f %8.2fx %9s %9s"
            % (
                name,
                tier_of(name),
                r["base_ns"],
                r["new_ns"],
                r["speedup"],
                "-" if r["base_allocs"] is None else "%.0f" % r["base_allocs"],
                "-" if r["new_allocs"] is None else "%.0f" % r["new_allocs"],
            )
        )
    return "\n".join(lines)


def need(rows, names, failures):
    """取出门禁所需的基准；缺失一律判失败，不能因为没跑就当通过。"""
    present = []
    for n in names:
        if n in rows:
            present.append(n)
        else:
            failures.append("缺少基准 %s（基线或新结果中没有），无法判定" % n)
    return present


def check_tier(rows, names, each_min, geo_min, label, failures, report):
    present = need(rows, names, failures)
    if not present:
        return
    sp = [rows[n]["speedup"] for n in present]
    for n in present:
        if rows[n]["speedup"] < each_min:
            failures.append("%s %s 加速 %.2fx < 每项下限 %.1fx" % (label, n, rows[n]["speedup"], each_min))
    if len(present) == len(names):
        g = geomean(sp)
        report.append("%s 几何平均 %.2fx（门禁 >= %.1fx，每项 >= %.1fx）" % (label, g, geo_min, each_min))
        if g < geo_min:
            failures.append("%s 几何平均 %.2fx < %.1fx" % (label, g, geo_min))


def gate_stage1(rows, failures, report):
    for n, floor in (("ExecFib18", 1.5), ("ExecArithLoop", 1.3)):
        if n in need(rows, [n], failures):
            report.append("%s %.2fx（进度线 >= %.1fx）" % (n, rows[n]["speedup"], floor))
            if rows[n]["speedup"] < floor:
                failures.append("%s %.2fx < 进度线 %.1fx" % (n, rows[n]["speedup"], floor))


def gate_spike(rows, failures, report):
    for n, floor in (("ExecArithLoop", 8.0), ("ExecFib18", 2.5)):
        if n not in need(rows, [n], failures):
            continue
        r = rows[n]
        report.append("%s %.2fx（spike 要求 >= %.1fx），allocs/op %s（要求 <= 16）" % (n, r["speedup"], floor, r["new_allocs"]))
        if r["speedup"] < floor:
            failures.append("%s %.2fx < spike 要求 %.1fx" % (n, r["speedup"], floor))
        if r["new_allocs"] is None or r["new_allocs"] > 16:
            failures.append("%s allocs/op %s > 16" % (n, r["new_allocs"]))


def gate_stage2(rows, failures, report):
    check_tier(rows, TIER_A, 6.0, 10.0, "Tier A", failures, report)
    check_tier(rows, TIER_B, 3.0, 4.0, "Tier B", failures, report)


def gate_stage3(rows, failures, report):
    gate_stage2(rows, failures, report)
    check_tier(rows, TIER_C, 2.0, 3.0, "Tier C", failures, report)


def gate_final(rows, failures, report):
    gate_stage3(rows, failures, report)
    for n in need(rows, TIER_D_SPEEDUP, failures):
        report.append("%s %.2fx（门禁 >= 2.0x）" % (n, rows[n]["speedup"]))
        if rows[n]["speedup"] < 2.0:
            failures.append("%s %.2fx < 2.0x" % (n, rows[n]["speedup"]))
    for n in need(rows, TIER_D_NOREGRESS, failures):
        slowdown = 1.0 / rows[n]["speedup"] - 1.0
        report.append("%s 耗时变化 %+.1f%%（门禁 劣化 <= 20%%）" % (n, slowdown * 100))
        if slowdown > 0.20:
            failures.append("%s 劣化 %.1f%% > 20%%" % (n, slowdown * 100))


GATES = {
    "none": None,
    "stage1": gate_stage1,
    "spike": gate_spike,
    "stage2": gate_stage2,
    "stage3": gate_stage3,
    "final": gate_final,
}


def noise_warnings(rows, max_noise):
    out = []
    for name, r in sorted(rows.items()):
        for side, key in (("基线", "base_noise"), ("新", "new_noise")):
            if r[key] > max_noise:
                out.append("%s %s 极差 %.1f%% > %.0f%%" % (name, side, r[key] * 100, max_noise * 100))
    return out


def main(argv=None):
    ap = argparse.ArgumentParser(description="比较两份 go test -bench 输出并按分层门禁判定")
    ap.add_argument("--base", nargs="+", help="基线输出文件（可多个）")
    ap.add_argument("--new", nargs="+", help="新结果输出文件（可多个）")
    ap.add_argument("--gate", choices=sorted(GATES), default="none")
    ap.add_argument("--max-noise", type=float, default=0.10, help="同侧同基准极差占中位数的上限，默认 0.10")
    ap.add_argument("--strict-noise", action="store_true", help="噪声超限视为失败")
    ap.add_argument("--check-noise", metavar="FILE", help="只检查单个输出里各基准的极差")
    args = ap.parse_args(argv)

    if args.check_noise:
        data = load([args.check_noise])
        if not data:
            print("没有解析到任何基准行：%s" % args.check_noise, file=sys.stderr)
            return 2
        rows = build_rows(data, data)
        warns = noise_warnings(rows, args.max_noise)
        for name in sorted(data):
            print("%-22s runs=%d spread=%.1f%%" % (name, len(data[name]["ns"]), spread(data[name]["ns"]) * 100))
        for w in warns:
            print("噪声警告：" + w)
        return 1 if warns else 0

    if not args.base or not args.new:
        ap.print_usage(sys.stderr)
        print("需要 --base 与 --new（或使用 --check-noise）", file=sys.stderr)
        return 2
    base, new = load(args.base), load(args.new)
    if not base or not new:
        print("基线或新结果中没有解析到任何基准行", file=sys.stderr)
        return 2
    rows = build_rows(base, new)
    if not rows:
        print("基线与新结果没有共同的基准名", file=sys.stderr)
        return 2

    print(fmt_table(rows))
    failures, report = [], []
    gate = GATES[args.gate]
    if gate is not None:
        gate(rows, failures, report)
        print()
        for line in report:
            print(line)
    warns = noise_warnings(rows, args.max_noise)
    for w in warns:
        print("噪声警告：" + w)
    if args.strict_noise and warns:
        failures.append("噪声超限（--strict-noise）")
    if failures:
        print()
        for f in failures:
            print("FAIL：" + f)
        print("门禁 %s：FAIL" % args.gate)
        return 1
    if gate is not None:
        print("门禁 %s：PASS" % args.gate)
    return 0


if __name__ == "__main__":
    sys.exit(main())
