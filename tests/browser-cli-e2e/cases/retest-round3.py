#!/usr/bin/env python3
"""round3 回归：覆盖 openspec 变更 fix-console-e2e-round2-observations 的 13 项修复。

用例：G-27 G-18 A-17 S3-02/03 A-08 SB-02 A-18 KV-09 LG-05 CR-06 TR-01 A-16 DB-04。
- 每个用例独立记录，单个失败不影响其余；造的数据用后清理。
- G-18 / A-17 / A-08 依赖环境：备份未启用、MCP 运行时未启用、ACP 可用。环境不满足时标 BLOCKED 并写明原因，
  不算通过也不算失败（BLOCKED 仅限环境）。
- 前端修复需要新构建的控制台；G-18 / A-17 还需要包含 503 `backup_disabled` / `mcp_disabled` 的新后端。
"""
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P1_ID = fx["projects"]["bclie2e1"]["db_id"]
FKEY = fx["projects"]["bclie2e1"]["full_key"]
TMP = os.path.join(os.environ.get("TMPDIR", "/tmp"), "bcli-round3-%d" % TS)
os.makedirs(TMP, exist_ok=True)


# ---------------------------------------------------------------- helpers
def goto(path, wait=1.1):
    b.goto(path, wait_ms=int(wait * 1000))
    time.sleep(0.35)


def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0


def btn_expr(text, exact=True):
    cond = "(x.innerText||'').trim() === %s" % json.dumps(text) if exact else "(x.innerText||'').includes(%s)" % json.dumps(text)
    return "[...document.querySelectorAll('button,[role=button],a')].filter(x => { const r = x.getBoundingClientRect(); return r.width > 0 && r.height > 0; }).find(x => %s)" % cond


def click_btn(text, exact=True, wait=0.5):
    return click_expr(btn_expr(text, exact), wait)


def dialog_click(label, wait=0.45):
    return click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); })()" % json.dumps(label), wait)


def vis_rows():
    v = b.eval_json("[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\\s+/g,' ').trim())")
    return v if isinstance(v, list) else []


def btn_disabled(text):
    """可见按钮是否禁用；找不到返回 None。"""
    return b.eval_value("(() => { const x = (%s); return x ? Boolean(x.disabled) : null; })()" % btn_expr(text))


def set_nth_input(selector, idx, value):
    """用原生 setter + input/change 事件写值（Vue v-model 能收到，datetime-local 也适用）。"""
    return b.eval_value("(() => { const el = document.querySelectorAll(%s)[%d]; if (!el) return false; const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set; set.call(el, %s); el.dispatchEvent(new Event('input', {bubbles:true})); el.dispatchEvent(new Event('change', {bubbles:true})); return true; })()" % (json.dumps(selector), idx, json.dumps(value)))


def req_count(substr):
    """页面自加载以来、URL 含 substr 的网络请求数（performance 资源条目）。"""
    v = b.eval_value("performance.getEntriesByType('resource').filter(e => e.name.includes(%s)).length" % json.dumps(substr))
    return v if isinstance(v, int) else 0


def combo_expr(label_text):
    """某个标签文字紧邻的 combobox（筛选栏「标签在上、下拉在下」的结构）。"""
    return "(() => { const sp=[...document.querySelectorAll('span,label,div')].filter(x=>(x.innerText||'').trim()===%s).find(x=>{const f=x.parentElement; return f&&f.querySelector('[role=combobox]');}); if(!sp) return null; const cb=sp.parentElement.querySelector('[role=combobox]'); const r=cb&&cb.getBoundingClientRect(); if(!cb||r.width<=0) return null; return cb; })()" % json.dumps(label_text)


def pick_near(label_text, option, timeout=5):
    return choose_option(b, lambda: click_expr(combo_expr(label_text), 0.35), option, exact=True, timeout=timeout)


def kv(argvs, token=None):
    return api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": argvs}, **({"token": token} if token else {}))


# ================================================================ G-27
with rec.case("G-27", "未知路由显示兜底页并可返回（round3 重测）", "P2", "G") as c:
    prepare(b, "/console/agents", P1)
    clear_errors(b)
    goto("/console/does-not-exist", 1.0)
    shown = wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-not-found]'))")), timeout=6, interval=0.3)
    c.ok("控制台内未知路由渲染兜底页（不再空白）", shown, body_text(b)[:200])
    c.contains("提示页面不存在", "页面不存在", body_text(b))
    c.ok("兜底页内仍保留控制台布局", bool(b.eval_value("Boolean(document.querySelector('[data-sidebar],[data-slot=sidebar],aside,nav'))")))
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:200])
    c.shot("not-found")
    c.ok("点击「返回控制台」", click_btn("返回控制台", True, 1.0))
    c.ok("回到控制台页面", wait_until(lambda: "/console/" in b.url() and "does-not-exist" not in b.url(), timeout=6, interval=0.3), b.url())
    goto("/no-such-page", 1.0)
    c.ok("根级未知路径也渲染兜底页", wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-not-found]'))")), timeout=6, interval=0.3), body_text(b)[:160])
    goto("/console/agents", 0.8)

# ================================================================ G-18
with rec.case("G-18", "备份未启用：设置页给出启用说明而不是笼统失败（round3）", "P1", "G") as c:
    st, body = api.get("/v1/projects/%s/backups" % P1)
    raw = json.dumps(body, ensure_ascii=False) if not isinstance(body, str) else body
    if st == 503 and "backup_disabled" in raw:
        c.ok("后端备份关闭时返回 503 backup_disabled", True, raw[:200])
        prepare(b, "/console/agents?settings=backups", P1)
        goto("/console/agents?settings=backups", 1.2)
        shown = wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-backup-disabled]'))")), timeout=8, interval=0.3)
        c.ok("显示备份未启用说明", shown, body_text(b)[:200])
        t = body_text(b)
        c.contains("说明含标题", "备份未启用", t)
        c.contains("说明指向 backup.enabled", "backup.enabled", t)
        c.ok("未启用时不提供「立即备份」", btn_disabled("立即备份") is None, str(btn_disabled("立即备份")))
        c.ok("未启用时不出现「重试」", not b.eval_value("Boolean(%s)" % btn_expr("重试")))
        c.shot("backup-disabled")
        b.press("Escape"); time.sleep(0.3)
    elif st == 404:
        c.block("环境：后端早于本次修复", "备份关闭时仍返回 404（旧版后端）；需用包含 503 backup_disabled 的新后端复测")
    else:
        c.block("环境：实例已启用备份", "GET /backups status=%s；本用例仅在备份关闭的实例上运行" % st)

# ================================================================ A-17
MCP_NAME = "bcli_r3mcp_%d" % TS
with rec.case("A-17", "MCP 运行时未启用：自定义 Server 测试给出中文提示（round3）", "P1", "A") as c:
    prepare(b, "/console/agents?tab=mcp", P1)
    goto("/console/agents?tab=mcp", 1.4)
    wait_until(lambda: "内置 MCP" in body_text(b), timeout=10, interval=0.3)
    c.ok("打开新增 Server 弹窗", click_btn("新增 Server", True, 0.7) and dialog_open(b), dialog_title(b))
    b.fill_sel("#mcp-name", MCP_NAME)
    b.fill_sel("#mcp-url", "https://example.invalid/mcp")
    b.fill_sel("#mcp-timeout", "5"); time.sleep(0.3)
    clear_toasts(b)
    c.ok("保存自定义 Server", dialog_click("保存", 0.8))
    c.ok("保存成功", wait_toast(b, "MCP Server 已保存", 8), str(toasts(b)))
    wait_until(lambda: MCP_NAME in body_text(b), timeout=8, interval=0.3)
    row = "[...document.querySelectorAll('tr')].filter(r => r.getBoundingClientRect().width > 0 && (r.innerText||'').includes(%s)).sort((a,b)=>(a.innerText||'').length-(b.innerText||'').length)[0]" % json.dumps(MCP_NAME)
    clear_toasts(b)
    c.ok("点击该 Server 的「测试」", click_expr("(() => { const row=(" + row + "); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='测试'); })()", 0.8))
    got = wait_until(lambda: bool(toasts(b)), timeout=12, interval=0.3)
    tf = toasts(b)
    c.ok("测试有反馈", bool(got), str(tf))
    if any("连接成功" in t or "连接失败" in t for t in tf):
        c.block("环境：实例已启用 MCP 运行时", "测试走了真实连通性（%s）；本用例仅在 MCP 未启用的实例上断言" % tf)
    else:
        c.ok("提示为中文本地化文案", any("MCP 运行时未启用" in t for t in tf), str(tf))
        c.ok("不再直接透出英文 mcp is not enabled", not any("mcp is not enabled" in t for t in tf), str(tf))
    st_l, body_l = api.get("/v1/projects/%s/mcp/servers" % P1)
    mine = next((s for s in ((body_l or {}).get("servers") or []) if s.get("name") == MCP_NAME), None) if isinstance(body_l, dict) else None
    if mine:
        api.delete("/v1/projects/%s/mcp/servers/%s" % (P1, mine.get("id")))
    c.ok("清理自定义 Server", mine is not None, str(st_l))

# ================================================================ S3-02 / S3-03
with rec.case("S3-02", "S3 单文件输入支持多选，依次上传并汇总结果（round3）", "P1", "S3") as c:
    names = ["bcli_r3_s3_%d_%d.txt" % (TS, i) for i in range(3)]
    paths = []
    for n in names:
        p = os.path.join(TMP, n)
        with open(p, "w", encoding="utf-8") as f:
            f.write("round3 multi upload %s\n" % n)
        paths.append(p)
    prepare(b, "/console/s3", P1)
    goto("/console/s3", 1.2)
    multiple = b.eval_value("(() => { const i=[...document.querySelectorAll('input[type=file]')].find(x=>!x.webkitdirectory); return i ? Boolean(i.multiple) : null; })()")
    c.ok("文件输入带 multiple", multiple is True, str(multiple))
    clear_toasts(b)
    ok_up, out_up, err_up = b.ok(["upload", "input[type=file]:not([webkitdirectory])"] + paths)
    c.ok("一次选择 3 个文件", ok_up, (out_up + err_up)[:200])
    c.ok("出现汇总提示「已上传 3 个文件」", wait_toast(b, "已上传 3 个文件", 15), str(toasts(b)))
    wait_until(lambda: all(n in body_text(b) for n in names), timeout=10, interval=0.4)
    t = body_text(b)
    c.ok("三个文件都出现在列表", all(n in t for n in names), t[:200])
    c.shot("s3-multi")
    for n in names:
        row_click(b, n, "删除")
        danger_confirm(b)
        time.sleep(0.5)
    c.ok("清理上传的测试文件", wait_until(lambda: not any(n in body_text(b) for n in names), timeout=8, interval=0.4), body_text(b)[:160])

with rec.case("S3-03", "S3 单文件上传中可取消（round3，尽力而为）", "P2", "S3") as c:
    big = os.path.join(TMP, "bcli_r3_big_%d.bin" % TS)
    with open(big, "wb") as f:
        f.write(os.urandom(1024 * 1024) * 96)
    prepare(b, "/console/s3", P1)
    goto("/console/s3", 1.2)
    clear_toasts(b)
    b.ok(["upload", "input[type=file]:not([webkitdirectory])", big])
    seen = wait_until(lambda: bool(b.eval_value("Boolean(%s)" % btn_expr("取消上传"))), timeout=6, interval=0.1)
    if seen:
        c.ok("上传中出现「取消上传」", True)
        c.ok("点击取消上传", click_btn("取消上传", True, 0.8))
        c.ok("提示已取消并给出已完成数", wait_toast(b, "已取消上传", 8), str(toasts(b)))
        c.ok("取消后界面恢复", not b.eval_value("Boolean(%s)" % btn_expr("取消上传")))
    else:
        c.obs("本机回环上传过快", "96MB 文件在按钮出现前已传完，未能点到「取消上传」；取消链路由 S3Manager.test.ts 的 S3-03 用例覆盖")
        name = os.path.basename(big)
        wait_until(lambda: name in body_text(b), timeout=8, interval=0.4)
        if name in body_text(b):
            row_click(b, name, "删除"); danger_confirm(b); time.sleep(0.6)
        c.ok("页面无异常", b.errors() == "", b.errors()[:200])

# ================================================================ A-08
with rec.case("A-08", "云助手回复不含内核元数据告警（round3）", "P2", "A") as c:
    if os.environ.get("BCLI_ACP_READY") != "1":
        c.block("环境：需真实 codex-acp 与未收录模型", "本环境未启用 ACP / 未配置真实模型，无法发起带告警的真实对话；修复由 gocloudagent/acp 的 TestCodexSplitNotice、TestTranslatorKernelNoticeNeverEntersReply、TestRunnerKernelNoticeStaysOutOfReply 覆盖。有真实环境时设 BCLI_ACP_READY=1 并指定 BCLI_A08_THREAD 复测")
    else:
        tid = os.environ.get("BCLI_A08_THREAD", "")
        st_m, body_m = api.get("/v1/projects/%s/agent-threads/%s/messages" % (P1, tid))
        msgs = body_m.get("messages") if st_m == 200 and isinstance(body_m, dict) else []
        asss = [m for m in (msgs or []) if str(m.get("role", "")).lower() in ("assistant", "agent")]
        c.ok("线程里有助手回复", bool(asss), "status=%s" % st_m)
        c.ok("助手回复不以内核元数据告警开头", not any(str(m.get("content") or "").lstrip().startswith("Model metadata for") for m in asss), str([str(m.get("content"))[:80] for m in asss[-3:]]))

# ================================================================ SB-02
with rec.case("SB-02", "新建沙盒：模板下拉初始非空且展示名一致（round3）", "P1", "SB") as c:
    prepare(b, "/console/sandboxes", P1)
    goto("/console/sandboxes", 1.3)
    t = body_text(b)
    if "未配置云沙盒" in t:
        c.block("环境：未配置云沙盒", "页面提示未配置；本用例需要可用的沙盒后端")
    else:
        c.ok("打开新建沙盒弹窗", click_btn("新建沙盒", True, 0.8) and dialog_open(b), dialog_title(b))
        shown = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const cb=d.querySelector('[role=combobox]'); return cb ? (cb.innerText||'').trim() : null; })()")
        c.ok("模板下拉初始不是空白", bool(shown), repr(shown))
        c.obs("模板下拉初始显示", repr(shown))
        listed = b.eval_json("[...document.querySelectorAll('tbody tr')].filter(r=>r.getBoundingClientRect().width>0).map(r=>[...r.querySelectorAll('td')][2]?.innerText?.trim()||'')") or []
        c.obs("列表「模板」列", repr(listed[:4]))
        if shown and listed:
            c.ok("列表「模板」列与弹窗展示名一致（同一镜像）", shown in listed, "dialog=%r list=%r" % (shown, listed[:4]))
        c.shot("sandbox-create")
        cancel_dialog(b)

# ================================================================ A-18
with rec.case("A-18", "Trace 日志：状态 / 来源下拉改动即自动请求并可选「全部」（round3）", "P1", "A") as c:
    prepare(b, "/console/agents?tab=traces", P1)
    goto("/console/agents?tab=traces", 1.4)
    wait_until(lambda: "Trace" in body_text(b), timeout=8, interval=0.3)
    base = req_count("trace")
    c.ok("选择状态「失败」", pick_near("状态", "失败"))
    time.sleep(0.8)
    after1 = req_count("trace")
    c.ok("无需点刷新，切换状态自动发出新请求", after1 > base, "before=%d after=%d" % (base, after1))
    c.ok("选择来源「定时」", pick_near("来源", "定时"))
    time.sleep(0.8)
    after2 = req_count("trace")
    c.ok("切换来源同样自动请求", after2 > after1, "before=%d after=%d" % (after1, after2))
    c.ok("状态下拉可选回「全部状态」", pick_near("状态", "全部状态"))
    time.sleep(0.6)
    c.ok("选「全部状态」后自动请求", req_count("trace") > after2, "count=%d" % req_count("trace"))
    c.ok("来源下拉可选回「全部来源」", pick_near("来源", "全部来源"))
    c.shot("trace-filters")

# ================================================================ KV-09
with rec.case("KV-09", "KV：切换类型自动重新 SCAN，创建 Key 后复位筛选（round3）", "P1", "KV") as c:
    ks, kh = "r3s:%d" % TS, "r3h:%d" % TS
    kv(["SET", ks, "v"]); kv(["HSET", kh, "f", "v"])
    try:
        prepare(b, "/console/key-value", P1)
        goto("/console/key-value", 1.3)
        wait_until(lambda: ks in body_text(b) or "暂无" in body_text(b), timeout=8, interval=0.3)
        set_nth_input("input[placeholder]", 0, "r3*:%d" % TS)
        b.press("Enter"); time.sleep(0.8)
        t0 = body_text(b)
        c.ok("按 pattern 同时列出 string 与 hash 两个 Key", ks in t0 and kh in t0, t0[:200])
        base = req_count("/kv")
        c.ok("选择类型 hash", choose_option(b, lambda: click_expr("[...document.querySelectorAll('[role=combobox]')].find(x=>/类型/.test(x.innerText||''))", 0.35), "hash", exact=True))
        time.sleep(1.0)
        t1 = body_text(b)
        c.ok("无需回车/刷新，列表只剩 hash 类型", kh in t1 and ks not in t1, t1[:200])
        c.ok("切换类型触发了新的 SCAN 请求", req_count("/kv") > base, "before=%d after=%d" % (base, req_count("/kv")))
        c.shot("kv-type-filter")
    finally:
        kv(["DEL", ks]); kv(["DEL", kh])

# ================================================================ LG-05
with rec.case("LG-05", "日志：开始晚于结束时给出提示并禁用查询/导出（round3）", "P1", "LG") as c:
    prepare(b, "/console/logs", P1)
    goto("/console/logs", 1.3)
    c.ok("初始无区间提示", not b.eval_value("Boolean(document.querySelector('[data-range-invalid]'))"))
    c.ok("写入开始时间", set_nth_input("input[type=datetime-local]", 0, "2024-01-02T00:00"))
    c.ok("写入更早的结束时间", set_nth_input("input[type=datetime-local]", 1, "2024-01-01T00:00"))
    time.sleep(0.4)
    c.ok("出现区间提示", bool(b.eval_value("Boolean(document.querySelector('[data-range-invalid]'))")), body_text(b)[:160])
    c.contains("提示文案", "开始时间不能晚于结束时间", body_text(b))
    c.eq("「查询」被禁用", True, btn_disabled("查询"))
    c.eq("「导出 CSV」被禁用", True, btn_disabled("导出 CSV"))
    c.shot("logs-range-invalid")
    c.ok("修正结束时间", set_nth_input("input[type=datetime-local]", 1, "2024-01-03T00:00"))
    time.sleep(0.4)
    c.ok("提示消失", not b.eval_value("Boolean(document.querySelector('[data-range-invalid]'))"))
    c.eq("「查询」恢复可用", False, btn_disabled("查询"))
    c.eq("「导出 CSV」恢复可用", False, btn_disabled("导出 CSV"))
    c.ok("只填一端不提示", set_nth_input("input[type=datetime-local]", 0, "") and not b.eval_value("Boolean(document.querySelector('[data-range-invalid]'))"))

# ================================================================ CR-06
CR_NAME = "bcli_r3cron_%d" % TS
CR_ID = ""
with rec.case("CR-06", "定时任务：运行记录弹窗里的执行次数随触发刷新（round3）", "P1", "CR") as c:
    st, body = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": CR_NAME, "schedule_kind": "cron", "cron_expr": "30 3 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{\"a\":1,\"b\":2}"}, token=FKEY)
    c.ok("创建测试任务", st in (200, 201) and isinstance(body, dict), "status=%s %s" % (st, str(body)[:160]))
    CR_ID = (body or {}).get("id", "") if isinstance(body, dict) else ""
    try:
        prepare(b, "/console/cron-jobs", P1)
        goto("/console/cron-jobs", 1.3)
        wait_until(lambda: CR_NAME in body_text(b), timeout=8, interval=0.3)
        row_click(b, CR_NAME, "记录")
        time.sleep(0.8)
        c.ok("点击该任务的「记录」打开弹窗", dialog_open(b), dialog_title(b))
        m0 = re.search(r"已执行 (\d+) 次", dialog_text(b))
        c.ok("弹窗副标题展示执行次数", bool(m0), dialog_text(b)[:160])
        n0 = int(m0.group(1)) if m0 else -1
        c.ok("弹窗内点「立即执行」", dialog_click("立即执行", 0.8))
        c.ok("执行次数随列表刷新递增", wait_until(lambda: (lambda m: bool(m) and int(m.group(1)) > n0)(re.search(r"已执行 (\d+) 次", dialog_text(b))), timeout=20, interval=0.5), dialog_text(b)[:160])
        c.shot("cron-runs-count")
        b.press("Escape"); time.sleep(0.4)
    finally:
        if CR_ID:
            api.delete("/v1/projects/%s/cron-jobs/%s" % (P1, CR_ID), token=FKEY)

# ================================================================ TR-01
TR_IDS = []
with rec.case("TR-01", "触发器列表：类型 / 启停筛选与无匹配空态（round3）", "P1", "TR") as c:
    seeds = [
        {"kind": "http", "target": "", "events": ["http"], "func_file": "bcli_math", "func_export": "Add", "filter": "", "enabled": True},
        {"kind": "http", "target": "", "events": ["http"], "func_file": "bcli_math", "func_export": "Add", "filter": "", "enabled": False},
        {"kind": "object_event", "target": "r3-%d/" % TS, "events": ["put"], "func_file": "bcli_math", "func_export": "Add", "filter": "", "enabled": True},
    ]
    for s in seeds:
        st, body = api.post("/v1/projects/%s/function-triggers" % P1, s, token=FKEY)
        if st in (200, 201) and isinstance(body, dict) and body.get("id"):
            TR_IDS.append(body["id"])
    try:
        c.ok("造数 3 个触发器", len(TR_IDS) == 3, "created=%d" % len(TR_IDS))
        prepare(b, "/console/function-triggers", P1)
        goto("/console/function-triggers", 1.3)
        wait_until(lambda: "触发器列表" in body_text(b), timeout=8, interval=0.3)
        total0 = len(vis_rows())
        c.ok("工具栏出现类型与启用两个筛选", bool(b.eval_value("document.querySelectorAll('[data-filter=kind],[data-filter=enabled]').length === 2")))
        c.ok("按类型 object_event 筛选", pick_near("事件类型", "object_event"))
        time.sleep(0.5)
        rows = vis_rows()
        c.ok("只剩 object_event 行", bool(rows) and all("object_event" in r for r in rows), str(rows)[:240])
        c.ok("再按已停用筛选得到无匹配", pick_near("启用", "已停用"))
        time.sleep(0.5)
        c.contains("无匹配空态", "没有符合当前筛选条件的结果", body_text(b))
        c.shot("trigger-no-match")
        c.ok("点「清除筛选」", click_btn("清除筛选", True, 0.8))
        c.ok("清除后恢复全部行", len(vis_rows()) >= total0 and total0 >= 3, "before=%d after=%d" % (total0, len(vis_rows())))
        c.ok("按启用状态筛选「已停用」", pick_near("启用", "已停用"))
        time.sleep(0.5)
        # 种子里本来就有一个已停用的 record_change 触发器，所以不能假设「已停用 = 只有 http」：
        # 以后端的已停用数量为准，且本用例造的、已启用的 object_event 不应出现
        st_l, body_l = api.get("/v1/projects/%s/function-triggers" % P1, token=FKEY)
        items_l = body_l.get("items", []) if st_l == 200 and isinstance(body_l, dict) else []
        disabled_n = len([x for x in items_l if not x.get("enabled")])
        rows = vis_rows()
        c.ok("只剩已停用触发器（行数等于后端已停用数）", disabled_n >= 2 and len(rows) == disabled_n and not any("r3-%d/" % TS in r for r in rows), "rows=%s disabled=%d" % (str(rows)[:200], disabled_n))
    finally:
        for tid in TR_IDS:
            api.delete("/v1/projects/%s/function-triggers/%s" % (P1, tid), token=FKEY)

# ================================================================ A-16
def get_llm():
    st, body = api.get("/v1/projects/%s/llm/settings" % P1)
    return body if st == 200 and isinstance(body, dict) else {}


ORIG = get_llm()
try:
    with rec.case("A-16", "模型设置：Max Tokens 越界钳制并回填输入框（round3）", "P1", "A") as c:
        prepare(b, "/console/agents?tab=models", P1)
        goto("/console/agents?tab=models", 1.4)
        wait_until(lambda: "Max Tokens" in body_text(b), timeout=10, interval=0.3)

        def field():
            return b.eval_value("document.querySelector('#max-tokens')?.value") or ""

        for typed, expected in (("0", "1"), ("999999", "128000"), ("2048", "2048"), ("999999", "128000"), ("", "1024")):
            ok_set = set_nth_input("#max-tokens", 0, typed)
            time.sleep(0.9)
            c.ok("输入 %r" % typed, ok_set)
            c.eq("输入 %r → 输入框回填 %s" % (typed, expected), expected, field())
            saved = str(get_llm().get("max_tokens"))
            c.eq("输入 %r → 后端保存 %s" % (typed, expected), expected, saved)
        c.shot("max-tokens")
finally:
    if ORIG:
        # PUT 要完整载荷；api_key 留空表示沿用既有值
        restore = {"default_provider": ORIG.get("default_provider", ""), "default_model": ORIG.get("default_model", ""), "api_key": "",
                   "base_url": ORIG.get("base_url", ""), "temperature": ORIG.get("temperature", 0.7), "max_tokens": ORIG.get("max_tokens", 1024)}
        st_r, _ = api.put("/v1/projects/%s/llm/settings" % P1, restore)
        print("[A-16] restored settings status=%s" % st_r, flush=True)

# ================================================================ DB-04
with rec.case("DB-04", "SQL 工作台：行数上限报错为本地化提示（round3）", "P1", "DB") as c:
    prepare(b, "/console/databases", P1)
    clear_errors(b)
    goto("/console/databases", 1.0)
    row_click(b, "bcli_main", "SQL"); time.sleep(1.0)
    snap = b.snap()
    ed = b.ref(r'textbox .*SELECT')
    c.ok("编辑器可定位", bool(ed), snap[:160])
    b.fill_sel(ed, "SELECT id, name, city FROM customers ORDER BY id"); time.sleep(0.3)
    lim = b.ref(r'spinbutton "行数上限"')
    c.ok("行数上限输入存在", bool(lim))
    if lim:
        b.fill_sel(lim, "2"); time.sleep(0.2)
        b.click_button("执行查询"); time.sleep(1.4)
        t = body_text(b)
        c.contains("提示指出超过行数上限", "行数上限", t)
        c.ok("提示带当前上限数值", "（2）" in t or "(2)" in t, t[-300:])
        c.ok("不再露出英文内部错误", "internal error" not in t and "query row limit exceeded" not in t, t[-300:])
        c.shot("db-row-limit")
        lim2 = b.ref(r'spinbutton "行数上限"')
        if lim2:
            b.fill_sel(lim2, "10"); time.sleep(0.2)
            b.click_button("执行查询"); time.sleep(1.2)
            c.ok("上限足够时查询成功", "张伟" in body_text(b))

print("DONE retest-round3")
