#!/usr/bin/env python3
import os, sys, re, time, json, datetime
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
DL_DIR = os.path.join(rec.run_dir, "downloads")
os.makedirs(DL_DIR, exist_ok=True)

def goto_logs():
    prepare(b, "/console/logs", P1)
    b.goto("/console/logs", wait_ms=1200)
    wait_until(lambda: "按级别、关键字与时间范围过滤" in body_text(b), timeout=9, interval=0.3)
    wait_until(lambda: "已加载" in body_text(b), timeout=9, interval=0.3)
    time.sleep(0.5)

def log_rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r => { const q=r.getBoundingClientRect(); return q.width>0 && q.height>0; }).map(r => (r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def wait_rows(cond=None, timeout=12):
    def _ok():
        rs = log_rows()
        return cond(rs) if cond else bool(rs)
    ok = wait_until(_ok, timeout=timeout, interval=0.3)
    return log_rows() if ok else []

def loaded_text():
    m = re.search(r"已加载\s*(\d+)\s*条\s*/\s*最多\s*(\d+)", body_text(b))
    return (int(m.group(1)), int(m.group(2))) if m else (None, None)

def choose_level(option):
    return choose_near(b, "级别", option, exact=True)

def click_query():
    clear_toasts(b)
    ok, _, err = b.click_button("查询")
    time.sleep(0.8)
    return ok, err

def pager_info():
    return b.eval_value(r"""(() => { const p=[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); const prev=p.find(x=>(x.innerText||'').includes('上一页')); const next=p.find(x=>(x.innerText||'').includes('下一页')); const wrap=prev&&prev.parentElement ? prev.parentElement : document.body; const m=(wrap.innerText||'').match(/(\d+)\s*\/\s*(\d+)/); return {prev: prev?prev.disabled:null, next: next?next.disabled:null, page: m?Number(m[1]):null, count: m?Number(m[2]):null}; })()""")

def set_dt(idx, val):
    return b.eval_value("""(() => { const els=[...document.querySelectorAll('input[type=datetime-local]')]; const el=els[%d]; if(!el) return null; const setter=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set; setter.call(el, %s); el.dispatchEvent(new Event('input',{bubbles:true})); el.dispatchEvent(new Event('change',{bubbles:true})); return el.value; })()""" % (idx, json.dumps(val)))

def set_switch(on):
    cur = b.eval_value("(() => { const sw=document.querySelector('button[role=switch]'); return sw?sw.getAttribute('aria-checked'):null; })()")
    if (cur == "true") != on:
        b.click_sel("button[role=switch]")
        time.sleep(0.45)
    return b.eval_value("(() => { const sw=document.querySelector('button[role=switch]'); return sw?sw.getAttribute('aria-checked'):null; })()")

# ================= LG-01 =================
with rec.case("LG-01", "日志列表：表头/级别筛选/关键字搜索/查询/空态", "P1", "LG") as c:
    goto_logs()
    rs = wait_rows()
    c.ok("日志列表加载出行", bool(rs), str(rs[:2]))
    h = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("表头五列", ["时间", "级别", "来源", "消息", "Request ID"], h if isinstance(h, list) else h)
    n, cap = loaded_text()
    c.ok("已加载计数与上限 200 文案", n is not None and cap == 200 and n > 0, "loaded=%s cap=%s" % (n, cap))
    c.contains("按项目查询运行日志副标题", "按项目查询运行日志与保留策略", body_text(b))
    c.ok("行含级别/来源/Request ID 列", bool(rs) and len(rs) > 0 and ("info" in rs[0].lower() or "信息" in rs[0]), rs[0] if rs else "")
    c.shot("list")
    # 级别筛选：错误 -> 空态
    c.ok("级别下拉可选择", choose_level("错误"), "trigger=" + str(b.eval_value("(document.querySelector('[role=combobox]')?.innerText||'')")))
    time.sleep(0.4)
    okq, errq = click_query()
    c.ok("点击查询按钮", okq, errq)
    empty = wait_until(lambda: "暂无匹配日志" in body_text(b), timeout=8, interval=0.3)
    c.ok("错误级别筛选显示空态", bool(empty), body_text(b)[-500:])
    c.contains("空态提供清除筛选", "清除筛选", body_text(b))
    c.shot("empty-level")
    okc, _, _ = b.click_button("清除筛选")
    time.sleep(0.9)
    c.ok("清除筛选恢复日志", okc and bool(wait_rows()), str(log_rows()[:1]))
    # 关键字搜索
    b.fill_sel('input[placeholder="关键字"]', "gofunctions")
    time.sleep(0.3)
    okq2, _ = click_query()
    c.ok("关键字查询点击", okq2)
    hit = wait_until(lambda: (loaded_text()[0] is not None and loaded_text()[0] < 200 and all("gofunctions" in r for r in log_rows())), timeout=8, interval=0.35)
    rs2 = log_rows()
    c.ok("关键字 gofunctions 过滤结果全部命中", bool(hit) and bool(rs2), "loaded=%s rows=%s" % (loaded_text(), str(rs2[:2])))
    c.ok("过滤后条数小于 200", loaded_text()[0] is not None and loaded_text()[0] < 200, str(loaded_text()))
    c.shot("keyword")
    # 清空关键字恢复
    b.fill_sel('input[placeholder="关键字"]', "")
    time.sleep(0.3)
    click_query()
    wait_until(lambda: loaded_text()[0] == 200, timeout=8, interval=0.35)
    c.eq("清空关键字恢复 200 条", 200, loaded_text()[0])

# ================= LG-02 =================
with rec.case("LG-02", "保留策略：默认值/越界钳制/保存持久/恢复原值", "P1", "LG") as c:
    st0, ret0 = api.get("/v1/projects/%s/logs/retention" % P1)
    orig = ret0.get("keep_days") if isinstance(ret0, dict) else 14
    c.ok("读取后端原保留天数", st0 == 200 and isinstance(orig, int), "keep_days=%s" % orig)
    goto_logs()
    okp, _, errp = b.click_button("保留策略")
    time.sleep(0.6)
    has_input = bool(b.eval_value("Boolean(document.querySelector('#keep-days'))"))
    c.ok("打开保留策略面板", okp and has_input, errp)
    c.eq("面板默认值等于后端值", str(orig), str(b.eval_value("document.querySelector('#keep-days').value")))
    c.contains("面板展示保留天数标签", "保留天数", body_text(b))
    c.contains("面板展示更新时间", "更新于", body_text(b))
    # 越界钳制：0 -> 1，999 -> 365
    b.fill_sel("#keep-days", "0")
    time.sleep(0.5)
    v0 = str(b.eval_value("document.querySelector('#keep-days').value"))
    c.eq("输入 0 被钳制为 1", "1", v0)
    b.fill_sel("#keep-days", "999")
    time.sleep(0.5)
    v999 = str(b.eval_value("document.querySelector('#keep-days').value"))
    c.eq("输入 999 被钳制为 365", "365", v999)
    # 恢复原值并保存
    b.fill_sel("#keep-days", str(orig))
    time.sleep(0.4)
    clear_toasts(b)
    oks, _, errs = b.click_button("保存")
    c.ok("点击保存", oks, errs)
    got = wait_toast(b, "已保存保留策略", 6)
    c.ok("保存成功 toast", bool(got), str(toasts(b)))
    time.sleep(0.5)
    st1, ret1 = api.get("/v1/projects/%s/logs/retention" % P1)
    c.eq("后端保留天数恢复为原值", orig, ret1.get("keep_days") if isinstance(ret1, dict) else None)
    # 刷新后保持
    b.reload(wait_ms=1200)
    wait_until(lambda: "已加载" in body_text(b), timeout=8, interval=0.3)
    b.click_button("保留策略")
    time.sleep(0.6)
    vref = str(b.eval_value("(document.querySelector('#keep-days')?.value)||''"))
    c.eq("刷新后保留策略面板仍为原值", str(orig), vref)
    b.press("Escape")
    time.sleep(0.3)
    # 确保未污染
    if isinstance(ret1, dict) and ret1.get("keep_days") != orig:
        api.put("/v1/projects/%s/logs/retention" % P1, {"keep_days": orig})
    c.shot("retention")

# ================= LG-03 =================
with rec.case("LG-03", "日志分页上一页/下一页/首末页禁用与图表柱/线切换", "P1", "LG") as c:
    goto_logs()
    wait_rows()
    p0 = pager_info()
    c.ok("分页器显示页码与总页数", isinstance(p0, dict) and p0.get("page") == 1 and (p0.get("count") or 0) > 1, str(p0))
    c.eq("首页上一页禁用", True, p0.get("prev") if isinstance(p0, dict) else None)
    c.eq("首页下一页可用", False, p0.get("next") if isinstance(p0, dict) else None)
    first1 = log_rows()[0] if log_rows() else ""
    # 下一页
    okn, _, _ = b.click_button("下一页")
    time.sleep(0.5)
    p1 = pager_info()
    if okn and isinstance(p1, dict) and p1.get("page"):
        c.eq("点击下一页到第 2 页", 2, p1.get("page"))
        c.eq("第 2 页上一页可用", False, p1.get("prev"))
        first2 = log_rows()[0] if log_rows() else ""
        c.ok("翻页后行内容变化", first1 != first2, "p1=%s p2=%s" % (first1[:80], first2[:80]))
        # 回到第 1 页
        b.click_button("上一页")
        time.sleep(0.5)
        c.eq("点击上一页回到第 1 页", 1, pager_info().get("page"))
        # 连续点到末页
        count = p0.get("count") or 1
        for _ in range(min(count + 2, 25)):
            if not pager_info().get("next"):
                b.click_button("下一页")
                time.sleep(0.22)
            else:
                break
        pl = pager_info()
        c.eq("点击到末页页码等于总页数", count, pl.get("page"))
        c.eq("末页下一页禁用", True, pl.get("next"))
        c.eq("末页上一页可用", False, pl.get("prev"))
        c.shot("last-page")
    else:
        c.fail("点击下一页", "page=" + str(p1))
    # 图表切换（重载重置分页）
    goto_logs()
    wait_rows()
    chart = lambda: b.eval_value("(() => { const e=document.querySelector('[role=img]'); return e?e.getAttribute('aria-label'):''; })()") or ""
    c.contains("图表初始为折线图", "折线图", chart())
    clicked = b.eval_value("""(() => { const els=[...document.querySelectorAll('button,[role=radio]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); const el=els.find(x=>(x.innerText||'').trim()==='柱状图'); if(!el) return false; el.click(); return true; })()""")
    time.sleep(0.7)
    c.ok("点击柱状图切换", bool(clicked))
    c.contains("图表 aria-label 切换为柱状图", "柱状图", chart())
    clicked2 = b.eval_value("""(() => { const els=[...document.querySelectorAll('button,[role=radio]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); const el=els.find(x=>(x.innerText||'').trim()==='折线图'); if(!el) return false; el.click(); return true; })()""")
    time.sleep(0.7)
    c.ok("点击折线图切换", bool(clicked2))
    c.contains("图表 aria-label 切回折线图", "折线图", chart())
    c.ok("图表 canvas 已渲染", bool(b.eval_value("Boolean(document.querySelector('.trend-chart canvas'))")))

# ================= LG-04 =================
with rec.case("LG-04", "自动刷新开关状态恢复与导出 CSV", "P1", "LG") as c:
    goto_logs()
    wait_rows()
    txt = body_text(b)
    c.contains("初始为手动刷新文案", "手动刷新", txt)
    c.eq("初始开关关闭", "false", str(b.eval_value("document.querySelector('button[role=switch]')?.getAttribute('aria-checked')")))
    c.eq("打开自动刷新开关", "true", str(set_switch(True)))
    c.contains("开关打开显示 10 秒轮询文案", "每 10 秒轮询", body_text(b))
    c.shot("autorefresh-on")
    c.eq("关闭自动刷新开关恢复", "false", str(set_switch(False)))
    c.contains("关闭后显示手动刷新文案", "手动刷新", body_text(b))
    # 导出 CSV：browser-cli download 点击并保存文件，断言落盘与内容
    clear_toasts(b)
    b.snap()
    ref_exp = b.ref(r'button "导出 CSV"')
    dl_path = os.path.join(DL_DIR, "lg04-logs.csv")
    if os.path.exists(dl_path):
        os.remove(dl_path)
    ok, info, err = b.download(ref_exp, dl_path) if ref_exp else (False, {}, "no export ref")
    time.sleep(0.4)
    c.ok("点击导出 CSV 触发下载并落盘", ok and os.path.exists(dl_path) and info.get("filename") == "logs.csv" and info.get("size", 0) > 0, err or str(info))
    dl_txt = open(dl_path, encoding="utf-8", errors="replace").read() if os.path.exists(dl_path) else ""
    c.ok("下载 CSV 内容为日志表头与数据", "id,project_id,level,logger,message" in dl_txt[:200] and len(dl_txt) > 100, dl_txt[:160])
    c.ok("导出未出现失败提示", not any("导出失败" in t for t in toasts(b)), str(toasts(b)))
    now = datetime.datetime.now(datetime.timezone.utc)
    frm = (now - datetime.timedelta(hours=24)).isoformat().replace("+00:00", "Z")
    st, body = api.get("/v1/projects/%s/logs/export?from=%s&limit=200" % (P1, frm))
    c.eq("导出接口返回 200", 200, st)
    c.contains("导出接口内容为 CSV 表头", "id,project_id,level,logger,message", str(body)[:400])

# ================= LG-05 =================
with rec.case("LG-05", "时间范围筛选：未来区间空态、非法顺序与清空恢复", "P1", "LG") as c:
    goto_logs()
    wait_rows()
    total0 = loaded_text()[0]
    tomorrow = (datetime.datetime.now() + datetime.timedelta(days=1)).strftime("%Y-%m-%dT00:00")
    tomorrow_end = (datetime.datetime.now() + datetime.timedelta(days=1)).strftime("%Y-%m-%dT23:59")
    v1 = set_dt(0, tomorrow)
    v2 = set_dt(1, tomorrow_end)
    c.eq("填写开始时间", tomorrow, v1)
    c.eq("填写结束时间", tomorrow_end, v2)
    click_query()
    empty = wait_until(lambda: "暂无匹配日志" in body_text(b), timeout=8, interval=0.3)
    c.ok("未来时间范围结果为空态", bool(empty), "loaded=%s body=%s" % (loaded_text(), body_text(b)[-300:]))
    c.eq("空结果已加载计数为 0", 0, loaded_text()[0])
    c.shot("time-empty")
    okc, _, _ = b.click_button("清除筛选")
    time.sleep(0.9)
    restored = wait_until(lambda: bool(log_rows()) and loaded_text()[0] == total0, timeout=8, interval=0.3)
    c.ok("清除筛选恢复时间范围与结果", bool(restored), "loaded=%s" % str(loaded_text()))
    c.eq("清除后开始时间为空", "", str(b.eval_value("document.querySelectorAll('input[type=datetime-local]')[0]?.value")))
    # 起止倒置（开始晚于结束）
    today = datetime.datetime.now().strftime("%Y-%m-%dT00:00")
    set_dt(0, tomorrow)
    set_dt(1, today)
    click_query()
    time.sleep(1.0)
    st_after = loaded_text()[0]
    invalid_alert = bool(b.eval_value("Boolean(document.querySelector('[data-range-invalid]'))"))
    query_disabled = bool(b.eval_value("(() => { const btn=[...document.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='查询' && x.getBoundingClientRect().width>0); return Boolean(btn && btn.disabled); })()"))
    c.ok("起止倒置不崩溃（空结果、提示或禁用查询）", st_after == 0 or invalid_alert or query_disabled or any("失败" in t for t in toasts(b)), "loaded=%s alert=%s disabled=%s toasts=%s" % (st_after, invalid_alert, query_disabled, toasts(b)))
    if invalid_alert:
        c.obs("起止时间倒置校验", "UI 内联提示「开始时间不能晚于结束时间」并禁用查询/导出，未发起后端请求（loaded=%s）" % st_after)
    else:
        c.obs("起止时间倒置校验", "UI 未做前端起止先后校验；loaded=%s" % st_after)
    b.goto("/console/logs", wait_ms=1000)
    wait_rows()

# ================= LG-06 =================
with rec.case("LG-06", "375px 视口日志列表/图表不横向溢出", "P2", "LG") as c:
    prepare(b, "/console/logs", P1)
    b.set_viewport(375, 800)
    b.goto("/console/logs", wait_ms=1200)
    wait_rows(timeout=12)
    time.sleep(0.5)
    c.ok("375px 日志页无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (
        b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    c.ok("375px 查询/导出按钮可达", bool(b.eval_value("""(() => { const w=window.innerWidth; const bs=[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return ['查询','导出 CSV'].every(t=>bs.some(x=>(x.innerText||'').trim()===t && x.getBoundingClientRect().right<=w+1)); })()""")))
    c.ok("375px 图表可见", bool(b.eval_value("(() => { const e=document.querySelector('.trend-chart'); if(!e) return false; const r=e.getBoundingClientRect(); return r.width>0 && r.width<=window.innerWidth+1; })()")))
    c.shot("375-logs")
    b.set_viewport(1280, 800)
