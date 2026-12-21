# 文件说明：test_compare.py — compare.py 的单元测试（仅 python3 标准库）
#
# 用法
#
#   python3 -m unittest discover -s bench -p 'test_compare.py'   # 在 gofunction/ 下执行
#
# 覆盖：解析、自比较得 1.00x 且退出码 0、各层门禁按伪造的 2x / 12x 数据正确判定、
# 缺失基准判失败、噪声检测、劣化门禁。

import contextlib
import io
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import compare  # noqa: E402

ALL_NAMES = (
    compare.TIER_A + compare.TIER_B + compare.TIER_C + compare.TIER_D_SPEEDUP + compare.TIER_D_NOREGRESS
)


def bench_text(ns_by_name, runs=5, allocs=7, jitter=0.0):
    """生成 go test -bench 风格输出；jitter 为每次运行相对中位数的偏移比例。"""
    lines = ["goos: darwin", "goarch: arm64", "pkg: x", "cpu: test"]
    for name, ns in ns_by_name.items():
        for i in range(runs):
            v = ns * (1 + jitter * (i - runs // 2))
            lines.append("Benchmark%s-14\t1000\t%.0f ns/op\t100 B/op\t%d allocs/op" % (name, v, allocs))
    lines.append("PASS")
    return "\n".join(lines) + "\n"


class CompareTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)

    def write(self, name, text):
        p = os.path.join(self.tmp.name, name)
        with open(p, "w", encoding="utf-8") as f:
            f.write(text)
        return p

    def run_cli(self, argv):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = compare.main(argv)
        return code, out.getvalue(), err.getvalue()

    def base_ns(self):
        return {n: 100000.0 for n in ALL_NAMES}

    def test_parse(self):
        txt = (
            "BenchmarkExecFib18-14 \t 1202\t 996430 ns/op\t 604 B/op\t 7 allocs/op\n"
            "BenchmarkExecFib18-14 \t 1202\t 1000000 ns/op\t 604 B/op\t 7 allocs/op\n"
            "BenchmarkNoAllocs-14 \t 10\t 5.5 ns/op\n"
            "PASS\n"
        )
        got = compare.parse(txt)
        self.assertEqual(got["ExecFib18"]["ns"], [996430.0, 1000000.0])
        self.assertEqual(got["ExecFib18"]["allocs"], [7.0, 7.0])
        self.assertEqual(got["NoAllocs"]["ns"], [5.5])
        self.assertEqual(got["NoAllocs"]["allocs"], [])

    def test_self_compare_is_1x_and_exit0(self):
        base = self.write("base.txt", bench_text(self.base_ns()))
        code, out, _ = self.run_cli(["--base", base, "--new", base])
        self.assertEqual(code, 0)
        self.assertIn("1.00x", out)
        self.assertNotIn("FAIL", out)

    def test_final_gate_pass_with_12x(self):
        base = self.write("base.txt", bench_text(self.base_ns()))
        fast = {n: 100000.0 / 12 for n in ALL_NAMES}
        new = self.write("new.txt", bench_text(fast))
        code, out, _ = self.run_cli(["--base", base, "--new", new, "--gate", "final"])
        self.assertEqual(code, 0, out)
        self.assertIn("门禁 final：PASS", out)

    def test_final_gate_fail_with_2x(self):
        base = self.write("base.txt", bench_text(self.base_ns()))
        slow = {n: 100000.0 / 2 for n in ALL_NAMES}
        new = self.write("new.txt", bench_text(slow))
        code, out, _ = self.run_cli(["--base", base, "--new", new, "--gate", "final"])
        self.assertEqual(code, 1)
        self.assertIn("Tier A", out)
        self.assertIn("FAIL", out)

    def test_tiers_judged_independently(self):
        # Tier A 12x、Tier B 3.5x（每项过 3x 但几何平均 < 4x）、Tier C 3x
        ns = {}
        for n in compare.TIER_A:
            ns[n] = 100000.0 / 12
        for n in compare.TIER_B:
            ns[n] = 100000.0 / 3.5
        for n in compare.TIER_C:
            ns[n] = 100000.0 / 3
        base = self.write("base.txt", bench_text({n: 100000.0 for n in ns}))
        new = self.write("new.txt", bench_text(ns))
        code, out, _ = self.run_cli(["--base", base, "--new", new, "--gate", "stage3"])
        self.assertEqual(code, 1)
        self.assertIn("Tier B 几何平均", out)
        self.assertNotIn("Tier A 几何平均 12", out.split("FAIL")[1] if "FAIL" in out else "")
        code, _, _ = self.run_cli(["--base", base, "--new", new, "--gate", "stage2"])
        self.assertEqual(code, 1)  # Tier B 几何平均 3.5 < 4

    def test_tier_a_each_floor(self):
        # 几何平均过线（>= 10x），但有一项 < 6x
        ns = {n: 100000.0 / 20 for n in compare.TIER_A}
        ns[compare.TIER_A[0]] = 100000.0 / 5
        for n in compare.TIER_B:
            ns[n] = 100000.0 / 5
        base = self.write("base.txt", bench_text({n: 100000.0 for n in ns}))
        new = self.write("new.txt", bench_text(ns))
        code, out, _ = self.run_cli(["--base", base, "--new", new, "--gate", "stage2"])
        self.assertEqual(code, 1)
        self.assertIn("每项下限", out)

    def test_missing_benchmark_fails_gate(self):
        ns = {n: 100000.0 for n in compare.TIER_A}  # 缺少 Tier B
        base = self.write("base.txt", bench_text(ns))
        code, out, _ = self.run_cli(["--base", base, "--new", base, "--gate", "stage2"])
        self.assertEqual(code, 1)
        self.assertIn("缺少基准", out)

    def test_stage1_and_spike(self):
        ns_base = {"ExecFib18": 1000000.0, "ExecArithLoop": 150000.0}
        base = self.write("base.txt", bench_text(ns_base, allocs=1829))
        ok = self.write("ok.txt", bench_text({"ExecFib18": 1000000.0 / 3, "ExecArithLoop": 150000.0 / 9}, allocs=7))
        code, out, _ = self.run_cli(["--base", base, "--new", ok, "--gate", "spike"])
        self.assertEqual(code, 0, out)
        code, _, _ = self.run_cli(["--base", base, "--new", ok, "--gate", "stage1"])
        self.assertEqual(code, 0)
        too_many_allocs = self.write("alloc.txt", bench_text({"ExecFib18": 1000000.0 / 3, "ExecArithLoop": 150000.0 / 9}, allocs=100))
        code, out, _ = self.run_cli(["--base", base, "--new", too_many_allocs, "--gate", "spike"])
        self.assertEqual(code, 1)
        self.assertIn("allocs/op", out)

    def test_noregress_degradation_gate(self):
        ns = {n: 100000.0 for n in compare.TIER_D_NOREGRESS + compare.TIER_D_SPEEDUP}
        base = self.write("base.txt", bench_text(ns))
        new_ns = dict(ns)
        new_ns["RunJSONCacheHit"] = 40000.0
        new_ns["RunJSONCacheMiss"] = 130000.0  # 劣化 30%
        new_ns["BuildProgram"] = 100000.0
        new = self.write("new.txt", bench_text(new_ns))
        code, out, _ = self.run_cli(["--base", base, "--new", new, "--gate", "final"])
        self.assertEqual(code, 1)
        self.assertIn("RunJSONCacheMiss 劣化", out)

    def test_noise_detection(self):
        quiet = self.write("quiet.txt", bench_text({"ExecFib18": 1000.0}, jitter=0.01))
        noisy = self.write("noisy.txt", bench_text({"ExecFib18": 1000.0}, jitter=0.1))
        code, _, _ = self.run_cli(["--check-noise", quiet])
        self.assertEqual(code, 0)
        code, out, _ = self.run_cli(["--check-noise", noisy])
        self.assertEqual(code, 1)
        self.assertIn("噪声警告", out)
        # 噪声默认只警告；--strict-noise 才失败
        code, _, _ = self.run_cli(["--base", noisy, "--new", noisy])
        self.assertEqual(code, 0)
        code, _, _ = self.run_cli(["--base", noisy, "--new", noisy, "--strict-noise"])
        self.assertEqual(code, 1)

    def test_multiple_files_per_side(self):
        a = self.write("a.txt", bench_text({"ExecFib18": 1000.0}))
        b = self.write("b.txt", bench_text({"RunJSONCacheHit": 2000.0}))
        code, out, _ = self.run_cli(["--base", a, b, "--new", a, b])
        self.assertEqual(code, 0)
        self.assertIn("RunJSONCacheHit", out)
        self.assertIn("ExecFib18", out)

    def test_usage_errors(self):
        code, _, _ = self.run_cli([])
        self.assertEqual(code, 2)
        empty = self.write("empty.txt", "PASS\n")
        code, _, _ = self.run_cli(["--base", empty, "--new", empty])
        self.assertEqual(code, 2)


if __name__ == "__main__":
    unittest.main()
