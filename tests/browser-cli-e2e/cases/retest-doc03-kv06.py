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

# ================= DOC-03 retest =================
with rec.case("DOC-03", "文档渲染：锚点/代码复制/表格/站内链接（重测）", "P1", "DOC") as c:
    prepare(b, "/console/agents", P1)
    b.goto("/docs", wait_ms=1100); time.sleep(0.6)
    b.wait_sel(".docs-md table", timeout_ms=6000)
    time.sleep(0.3)
    txt = b.read()
    c.ok("文档正文渲染", len(txt) > 200, str(len(txt)))
    html = b.eval_value("document.querySelector('.docs-md')?.innerHTML || ''")
    anchors = b.eval_value("document.querySelectorAll('.docs-md a[href^=\"#\"]').length")
    c.ok("渲染标题锚点链接", isinstance(anchors, int) and anchors >= 1, "anchors=%s html=%s" % (anchors, html[:200]))
    tbl_info = b.eval_json("(() => { const ts=[...document.querySelectorAll('.docs-md table')]; return {count: ts.length, display: ts.length ? getComputedStyle(ts[0]).display : ''}; })()")
    c.ok("表格样式渲染", isinstance(tbl_info, dict) and tbl_info.get("count", 0) >= 1 and tbl_info.get("display") == "table", str(tbl_info))
    has_copy = b.eval_value("Boolean(document.querySelector('.docs-md [data-copy]'))")
    if not has_copy:
        b.goto("/docs/getting-started/quickstart", wait_ms=1000); time.sleep(0.7)
        b.wait_sel(".docs-md [data-copy]", timeout_ms=6000)
        has_copy = b.eval_value("Boolean(document.querySelector('.docs-md [data-copy]'))")
    c.ok("代码块提供复制按钮（data-copy，文案「复制」）", bool(has_copy), "url=%s" % b.url())
    if has_copy:
        clear_toasts(b)
        clicked = b.eval_value("(() => { const el=document.querySelector('.docs-md [data-copy]'); if(!el) return false; el.click(); return true; })()")
        c.ok("点击复制代码", bool(clicked))
        c.ok("复制代码有成功反馈", wait_toast(b, "代码已复制", 4), str(toasts(b)))
    before = b.url()
    ok = b.eval_value("(() => { const a=[...document.querySelectorAll('.docs-md a')].find(a => (a.getAttribute('href')||'').startsWith('/docs/')); if(a){a.click(); return a.getAttribute('href');} return false; })()")
    time.sleep(0.9)
    c.ok("站内链接可跳转", bool(ok) and b.url() != before, "href=%s url=%s" % (ok, b.url()))
    c.ok("无 DOMPurify 误伤或脚本告警", b.errors() == "", b.errors()[:300])
    c.shot("docs-render")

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
    ok_save = dialog_click("确定", 0.6)
    c.ok("点击确定重命名", ok_save)
    c.ok("重命名成功提示", wait_toast(b, "已重命名", 6), str(toasts(b)))
    c.ok("重命名后弹窗关闭", wait_dialog_closed(b, 5))
    kv_search(KV_NEW)
    txt = b.read()
    c.ok("重命名后列表显示新名称", KV_NEW in txt and KV_OLD not in txt, "toasts=%s text=%s" % (toasts(b), txt[-500:]))
    clear_toasts(b)
    okd = row_click(b, KV_NEW, "删除"); time.sleep(0.5)
    c.ok("删除入口触发二次确认", okd and dialog_open(b), b.snap()[-200:])
    okc = confirm_dialog_ok(b)
    c.ok("确认删除", okc)
    gone = wait_until(lambda: KV_NEW not in b.read(), timeout=6, interval=0.4)
    c.ok("删除后列表移除", bool(gone), b.read()[-400:])
    st_g, gb = api.post("/v1/projects/%s/kv" % P1, {"type": "cmd", "argvs": ["GET", KV_NEW]}, token=FKEY)
    c.obs("删除后后端 GET 结果", "status=%s body=%s" % (st_g, str(gb)[:160]))
    c.shot("kv-rename-delete")

print("DONE retest-doc03-kv06")
