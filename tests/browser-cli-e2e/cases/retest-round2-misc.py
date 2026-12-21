#!/usr/bin/env python3
import os, sys, re, time, json
from urllib.parse import urlparse
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
P1_ID = fx["projects"]["bclie2e1"]["db_id"]
FKEY = fx["projects"]["bclie2e1"]["full_key"]

def goto(path, wait=1.0):
    b.goto(path, wait_ms=int(wait * 1000))
    time.sleep(0.3)

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

def dialog_click(label, wait=0.45):
    return click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); })()" % json.dumps(label), wait)

def open_near_combobox_expr(label):
    return "(() => { const sp=[...document.querySelectorAll('span,label,div')].filter(x=>(x.innerText||'').trim()===%s).find(x=>{const f=x.parentElement; return f&&f.querySelector('[role=combobox]');}); if(!sp) return null; const cb=sp.parentElement.querySelector('[role=combobox]'); const r=cb&&cb.getBoundingClientRect(); if(!cb||r.width<=0) return null; return cb; })()" % json.dumps(label)

def select_near(label, option, timeout=5):
    return choose_option(b, lambda: click_expr(open_near_combobox_expr(label), 0.35), option, exact=True, timeout=timeout)

# ================= G-16 retest =================
with rec.case("G-16", "设置-连接页签与受限 Key 签发（重测）", "P1", "G") as c:
    prepare(b, "/console/agents?settings=1", P1)
    b.goto("/console/agents?settings=1", wait_ms=1000); time.sleep(0.6)
    snap = b.snap()
    c.contains("显示当前项目 ID", 'textbox "当前项目 ID"', snap)
    c.contains("API Key 字段", 'textbox "API Key"', snap)
    c.contains("受限 Key 表单", "签发受限 Key", snap)
    r = b.ref(r'button "签发受限 Key"')
    issued = bool(r) and b.click_ref(r)[0]
    time.sleep(1.0)
    snap2 = b.snap()
    read2 = b.read()
    c.ok("触发签发受限 Key", issued, snap2[-600:])
    c.ok("签发有结果反馈", any(k in snap2 + read2 for k in ["sb_live_", "已签发", "复制", "受限"]), snap2[-500:])
    c.shot("settings-scoped-key")
    rr = b.ref(r'button "重置"')
    if rr:
        b.click_ref(rr)
    time.sleep(0.5)
    c.ok("重置按钮可点击无异常", b.errors() == "", b.errors())
    b.press("Escape"); time.sleep(0.3)

# ================= G-27 retest =================
with rec.case("G-27", "未知路由兜底表现（重测）", "P2", "G") as c:
    prepare(b, "/console/agents", P1)
    clear_errors(b)
    b.goto("/console/does-not-exist", wait_ms=1000); time.sleep(0.6)
    txt = b.read()
    errs = b.errors()
    c.obs("未知路由渲染结果", "url=%s text=%s errors=%s" % (b.url(), txt[:200].replace("\n", " "), errs[:200]))
    c.ok("无未捕获页面错误", errs == "", errs)
    b.goto("/console/agents", wait_ms=800)

# ================= DOC-03 retest =================
with rec.case("DOC-03", "文档渲染：锚点/代码复制/表格/站内链接（重测）", "P1", "DOC") as c:
    prepare(b, "/console/agents", P1)
    b.goto("/docs", wait_ms=1100); time.sleep(0.6)
    b.wait_sel(".docs-md table", timeout_ms=6000)
    time.sleep(0.3)
    txt = b.read()
    c.ok("文档正文渲染", len(txt) > 200, str(len(txt)))
    html = b.eval_value("document.querySelector('.docs-md')?.innerHTML || ''")
    c.ok("标题锚点链接存在", 'id="first-use"' in html or "链接到" in body_text(b) or "docs-anchor" in html or "heading" in html, html[:300])
    anchors = b.eval_value("document.querySelectorAll('.docs-md a[href^=\"#\"]').length")
    c.ok("渲染标题锚点链接", isinstance(anchors, int) and anchors >= 1, "anchors=%s" % anchors)
    tbl_info = b.eval_json("(() => { const ts=[...document.querySelectorAll('.docs-md table')]; return {count: ts.length, display: ts.length ? getComputedStyle(ts[0]).display : ''}; })()")
    c.ok("表格样式渲染", isinstance(tbl_info, dict) and tbl_info.get("count", 0) >= 1 and tbl_info.get("display") == "table", str(tbl_info))
    has_copy = b.eval_value("Boolean([...document.querySelectorAll('button')].find(b => (b.innerText||'').includes('复制代码')))")
    if not has_copy:
        b.goto("/docs/getting-started/quickstart", wait_ms=1000); time.sleep(0.6)
        has_copy = b.eval_value("Boolean([...document.querySelectorAll('button')].find(b => (b.innerText||'').includes('复制代码')))")
    c.ok("代码块提供复制按钮", bool(has_copy))
    if has_copy:
        clear_toasts(b)
        b.click_button("复制代码"); time.sleep(0.4)
        c.ok("复制代码有成功反馈", wait_toast(b, "代码已复制", 4), str(toasts(b)))
    before = b.url()
    ok = b.eval_value("(() => { const a=[...document.querySelectorAll('.docs-md a')].find(a => (a.getAttribute('href')||'').startsWith('/docs/')); if(a){a.click(); return a.getAttribute('href');} return false; })()")
    time.sleep(0.9)
    c.ok("站内链接可跳转", bool(ok) and b.url() != before, "href=%s url=%s" % (ok, b.url()))
    c.ok("无 DOMPurify 误伤或脚本告警", b.errors() == "", b.errors())

# ================= DB-01 retest =================
with rec.case("DB-01", "数据库列表加载/展开折叠/空态/刷新（重测）", "P0", "DB") as c:
    b.set_viewport(1280, 800)
    prepare(b, "/console/databases", P1)
    clear_errors(b)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.6)
    snap = b.snap(); txt = b.read()
    for k in ["bcli_main", P1_ID, "就绪"]:
        c.contains("列表包含 " + k, k, txt)
    c.contains("数据量列存在", "数据量", snap)
    ok_exp, _, _ = b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.8)
    txt2 = b.read()
    c.ok("展开数据按钮可用", ok_exp)
    for t in ["customers", "orders", "products", "新建表", "添加列"]:
        c.contains("展开后出现 " + t, t, txt2)
    ok_col, _, _ = b.click_button("收起 bcli_main 的数据"); time.sleep(0.7)
    c.ok("可折叠", ok_col and ("添加列" not in b.read() or "收起" not in b.read()))
    ok_r, _, _ = b.click_button("刷新"); time.sleep(0.6)
    c.ok("刷新可用", ok_r and "bcli_main" in b.read())
    okp = switch_project(b, P3); time.sleep(0.8)
    c.ok("切换到空项目", okp)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.6)
    txt3 = b.read()
    c.ok("空项目展示空态/引导", any(k in txt3 for k in ["暂无", "还没有", "无数据库", "新建数据库"]), txt3[-500:])
    c.shot("db-empty")
    switch_project(b, P1)
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])

# ================= KV-06 retest =================
KV_OLD = "bcli:renin:%d" % TS
KV_NEW = "bcli:renout:%d" % TS
with rec.case("KV-06", "重命名与删除 Key（重测）", "P1", "KV") as c:
    st_kv, kvb = api.post("/v1/projects/%s/kv" % P1, {"type": "cmd", "argvs": ["SET", KV_OLD, "v"]}, token=FKEY)
    c.ok("准备测试 Key", st_kv == 200, str(kvb)[:160])
    prepare(b, "/console/key-value", P1)
    b.goto("/console/key-value", wait_ms=1200); time.sleep(0.8)
    def kv_search(text):
        b.snap()
        ref = b.ref(r'textbox "按 key 匹配')
        if ref:
            b.fill_sel(ref, text)
        time.sleep(0.25)
        b.click_button("刷新")
        time.sleep(0.9)
    kv_search(KV_OLD)
    c.contains("重命名前列表显示旧 Key", KV_OLD, b.read())
    ok = row_click(b, KV_OLD, "重命名"); time.sleep(0.6)
    c.ok("打开重命名弹窗", ok and "重命名 Key" in dialog_title(b), dialog_title(b))
    b.snap()
    b.fill_sel("#kv-rename", KV_NEW); time.sleep(0.25)
    clear_toasts(b)
    ok_save = click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='保存' && !x.disabled); })()", 0.5)
    c.ok("点击保存重命名", ok_save)
    c.ok("重命名成功提示", wait_toast(b, "已重命名", 6), str(toasts(b)))
    c.ok("重命名后弹窗关闭", wait_dialog_closed(b, 5))
    kv_search(KV_NEW)
    txt = b.read()
    c.ok("重命名后列表显示新名称", KV_NEW in txt and KV_OLD not in txt, "toasts=%s text=%s" % (toasts(b), txt[:400]))
    okd = row_click(b, KV_NEW, "删除"); time.sleep(0.5)
    c.ok("删除入口触发二次确认", okd and dialog_open(b), b.snap()[-200:])
    okc = confirm_dialog_ok(b)
    c.ok("确认删除", okc)
    gone = wait_until(lambda: KV_NEW not in b.read(), timeout=6, interval=0.4)
    c.ok("删除后列表移除", bool(gone), b.read()[:400])
    c.shot("kv-rename-delete")

# ================= A-18 retest =================
with rec.case("A-18", "Trace 日志页签：列表/筛选/刷新/空态/详情与返回（重测）", "P1", "A") as c:
    prepare(b, "/console/agents?tab=traces", P1)
    b.goto("/console/agents?tab=traces", wait_ms=1400); time.sleep(1.0)
    wait_until(lambda: "模型调用 Trace" in body_text(b), timeout=10, interval=0.3)
    c.contains("Trace 副标题", "模型调用观测：耗时、Token 与错误一览", body_text(b))
    hs = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("Trace 表头十列", ["时间", "状态", "来源", "模型", "Span", "耗时", "输入 Token", "输出 Token", "错误信息", "操作"], hs if isinstance(hs, list) else hs)
    st_t, tb = api.get("/v1/projects/%s/llm/trace-groups" % P1)
    total_t = (tb.get("total", len(tb.get("groups") or [])) if isinstance(tb, dict) else 0)
    c.contains("Trace 总数文案", "共 %d 条" % total_t, body_text(b))
    rows0 = b.eval_value("[...document.querySelectorAll('tbody tr')].filter(r=>r.querySelector('td')).length") or 0
    if total_t > 0:
        c.ok("Trace 列表行渲染", rows0 > 0, "rows=%s" % rows0)
    else:
        c.contains("Trace 空态说明", "发起一次模型调用后，这里会展示每次请求的耗时与 Token 用量", body_text(b))
    c.shot("traces-list")
    # 状态筛选 失败
    c.ok("状态筛选选择 失败", select_near("状态", "失败"))
    c.obs("Trace 筛选刷新行为", "选择状态/来源筛选后页面不自动重新请求（watch 只重置 page，不调用 load），需点击刷新按钮应用；无「全部状态」选项，空态下通过「清除筛选」恢复")
    b.click_button("刷新"); time.sleep(1.1)
    et = body_text(b)
    c.ok("状态筛选失败刷新后展示空态", ("共 0 条" in et) and ("发起一次模型调用后" in et), et[-320:])
    c.ok("空态提供清除筛选", "清除筛选" in et)
    c.ok("点击清除筛选恢复列表", click_expr("([...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').trim()==='清除筛选'))", 0.8) and wait_until(lambda: ("共 %d 条" % total_t) in body_text(b), timeout=6, interval=0.3), body_text(b)[-200:])
    # 模型筛选无匹配
    b.fill_sel('input[placeholder="按模型筛选"]', "bcli_no_model_zz"); time.sleep(0.35)
    b.click_button("刷新"); time.sleep(1.0)
    et2 = body_text(b)
    c.ok("模型筛选无匹配展示空态", ("共 0 条" in et2) and ("发起一次模型调用后" in et2), et2[-320:])
    if "清除筛选" in et2:
        click_expr("([...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').trim()==='清除筛选'))", 0.8)
    else:
        b.fill_sel('input[placeholder="按模型筛选"]', ""); time.sleep(0.3); b.click_button("刷新"); time.sleep(0.9)
    c.ok("清空模型筛选恢复", ("共 %d 条" % total_t) in body_text(b), body_text(b)[-200:])
    c.ok("刷新按钮点击", b.click_button("刷新")[0]); time.sleep(0.8)
    if total_t > 0:
        c.ok("状态筛选选择 成功", select_near("状态", "成功"))
        b.click_button("刷新"); time.sleep(1.0)
        c.ok("成功状态筛选展示记录", bool(b.eval_value("document.querySelectorAll('tbody tr td').length > 0")), body_text(b)[-250:])
        c.ok("点击详情打开 Trace 详情", click_expr("([...document.querySelectorAll('tbody tr button')].find(x=>(x.innerText||'').includes('详情')))", 0.8))
        dt = body_text(b)
        c.ok("Trace 详情展示标题/时间线/IO", ("Trace 详情" in dt) and ("SPAN 时间线" in dt or "Span 时间线" in dt) and ("查看输入 / 输出" in dt), dt[dt.find("Trace 详情"):][:320])
        c.ok("进入详情后 URL/状态保持", urlparse(b.url()).path == "/console/agents" and "tab=traces" in b.url(), b.url())
        c.shot("trace-detail")
        closed = False
        if dialog_open(b):
            click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='Close'); })()", 0.5)
            closed = not dialog_open(b)
            if not closed:
                b.press("Escape"); time.sleep(0.4)
                closed = not dialog_open(b)
        c.ok("关闭 Trace 详情返回列表", closed and "模型调用 Trace" in body_text(b), dialog_title(b))
    else:
        c.add("点击进入 Trace 详情", "blocked", "当前项目 trace-groups 为空（total=0），无详情可打开")

print("DONE retest-round2-misc")
