#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
P = b.base
FKEY = fx["projects"][P1]["full_key"]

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
    return click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); if (!x || x.disabled) return null; return x; })()" % json.dumps(label), wait)

def fn_rows():
    v = b.eval_json("[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\\s+/g,' ').trim())")
    return v if isinstance(v, list) else []

def dialog_buttons():
    v = b.eval_json("[...(" + DIALOG_JS + ").querySelectorAll('button')].map(x=>({t:(x.innerText||'').trim(), d:!!x.disabled}))")
    return v if isinstance(v, list) else []

def find_dialog_btn(pred_js):
    return "(() => { const d=" + DIALOG_JS + "; if(!d) return null; return [...d.querySelectorAll('button')].find(x => { const t=(x.innerText||'').trim(); return " + pred_js + "; }); })()"

# ================= FN-03 retest =================
with rec.case("FN-03", "测试试跑面板：版本/函数/JSON 校验/发送响应（修正脚本：v2 版本按钮含生效标记，改用前缀匹配）", "P1", "FN") as c:
    st, det = api.get("/v1/projects/%s/gofunctions/bcli_math" % P1, token=FKEY)
    c.ok("前置：bcli_math 存在且 active 版本为 v2", st == 200 and det.get("active_version") == 2, str(det)[:220])
    prepare(b, "/console/gofunctions", P1)
    b.goto("/console/gofunctions", wait_ms=1200)
    wait_until(lambda: any("bcli_math.go" in r for r in fn_rows()), timeout=9, interval=0.3)
    time.sleep(0.4)
    c.ok("点击测试打开面板", row_click(b, "bcli_math.go", "测试"))
    time.sleep(0.35)
    c.ok("测试弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "测试 · bcli_math.go", timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(0.9)
    dtxt = dialog_text(b)
    c.contains("展示左栏说明", "左栏选择「版本 / 导出函数」；试跑不会改变生效版本。", dtxt)
    c.ok("展示版本 v1/v2 与当前生效标记", "v1" in dtxt and "v2" in dtxt and "生效" in dtxt, dtxt[:400])
    c.obs("测试弹窗版本按钮文本", json.dumps(dialog_buttons(), ensure_ascii=False)[:400])
    c.ok("默认导出函数包含 Add 与 Sub", "导出函数（v2）" in dtxt and "Add" in dtxt and "Sub" in dtxt, dtxt[:500])
    # click v1 (exact innerText, no 生效 badge)
    ok_v1 = click_expr(find_dialog_btn("t==='v1'"), 0.55)
    time.sleep(0.3)
    v1txt = dialog_text(b)
    c.ok("切换到 v1 后仅显示 Add", ok_v1 and "导出函数（v1）" in v1txt and "Add" in v1txt and "Sub" not in v1txt.split("响应")[0], v1txt[:400])
    # click v2 by prefix (button contains 生效 badge)
    ok_v2 = click_expr(find_dialog_btn("t.startsWith('v2')"), 0.55)
    time.sleep(0.3)
    v2txt = dialog_text(b)
    c.ok("切回 v2 后恢复 Add/Sub", ok_v2 and "导出函数（v2）" in v2txt and "Sub" in v2txt, v2txt[:400])
    okfn = click_expr(find_dialog_btn("t==='Sub'"), 0.5)
    time.sleep(0.3)
    dtxt2 = dialog_text(b)
    c.ok("选择导出函数 Sub 后调用 URL 更新", okfn and ("/go/%s/bcli_math/Sub" % P1) in dtxt2, dtxt2[:400])
    # invalid JSON validate
    b.fill_sel("[role=dialog] textarea", "{bad"); time.sleep(0.3)
    clear_toasts(b)
    dialog_click("校验", 0.5)
    dtxt3 = dialog_text(b)
    c.ok("非法 JSON 校验报错", any(k in dtxt3 for k in ["JSON 无效", "Expected", "invalid", "JSON"]) and not any("JSON 合法" in t for t in toasts(b)), dtxt3[-300:])
    # valid JSON validate
    b.fill_sel("[role=dialog] textarea", '{"a":10,"b":3}'); time.sleep(0.3)
    clear_toasts(b)
    dialog_click("校验", 0.4)
    c.ok("合法 JSON 校验通过提示", wait_toast(b, "JSON 合法", 5), str(toasts(b)))
    # send invalid must not produce response
    b.fill_sel("[role=dialog] textarea", "{bad"); time.sleep(0.3)
    clear_toasts(b)
    dialog_click("发送请求", 0.6)
    c.ok("非法 JSON 发送被拦截不产生响应", "暂无请求" in dialog_text(b) or "200" not in dialog_text(b), dialog_text(b)[-260:])
    # send valid request
    b.fill_sel("[role=dialog] textarea", '{"a":10,"b":3}'); time.sleep(0.3)
    clear_toasts(b)
    dialog_click("发送请求", 0.7)
    ok_res = wait_until(lambda: "version=2" in dialog_text(b) and "7" in dialog_text(b), timeout=9, interval=0.3)
    dtxt4 = dialog_text(b)
    c.ok("发送请求返回 version=2 且结果含差值 7", bool(ok_res), dtxt4[-700:])
    c.ok("响应区展示状态码与耗时元信息", ("200" in dtxt4) and ("channel=test" in dtxt4), dtxt4[-400:])
    c.shot("fn-test-retest")
    b.press("Escape"); time.sleep(0.4)

# ================= G-23 retest =================
with rec.case("G-23", "旧路由兼容重定向（复核 /gofunctions 与 /runs）", "P1", "G") as c:
    prepare(b, "/console/agents", P1)
    for src, target in [("/gofunctions", "/console/gofunctions"),
                        ("/gofunctions?x=1", "/console/gofunctions"),
                        ("/runs", "/console/agent-runs"),
                        ("/console/runs", "/console/agent-runs")]:
        b.goto(src, wait_ms=1000)
        time.sleep(0.5)
        u = b.url().strip()
        t = body_text(b)
        c.ok("重定向 %s → %s" % (src, target), target in u, "url=%s body_len=%d body=%s" % (u, len(t), t[:160].replace("\n", " ")))
        if target not in u:
            c.shot("g23-" + re.sub(r"[^a-zA-Z0-9]+", "-", src).strip("-"))
    b.goto("/gofunctions", wait_ms=1200); time.sleep(0.4)
    c.obs("/gofunctions 页面内容抽查", "url=%s body=%s" % (b.url().strip(), body_text(b)[:220].replace("\n", " ")))
    b.goto("/runs", wait_ms=1200); time.sleep(0.4)
    c.obs("/runs 页面内容抽查", "url=%s body_len=%d body=%s" % (b.url().strip(), len(body_text(b)), body_text(b)[:220].replace("\n", " ")))

# ================= G-26 retest =================
with rec.case("G-26", "375px 导航抽屉：点击菜单项（含当前选中项）应自动关闭", "P2", "G") as c:
    prepare(b, "/console/dashboard", P1, viewport=(375, 812))
    time.sleep(0.5)
    b.snap()
    snap0 = b.last_snap
    line = next((l for l in snap0.splitlines() if 'button "打开导航"' in l), None) or next((l for l in snap0.splitlines() if 'button "Toggle Sidebar"' in l), None)
    c.ok("375px 顶栏存在打开导航按钮", bool(line), (line or "")[:160])
    ok_open = False
    if line:
        m = re.search(r"ref=(e\d+)\]", line)
        if m:
            ok_open = b.click_ref("@" + m.group(1))[0]
    if not ok_open:
        ok_open = click_expr("(document.querySelector('button[aria-label=\"打开导航\"]') || document.querySelector('[data-slot=sidebar-trigger]'))", 0.6)
    time.sleep(0.6)
    snap1 = b.snap()
    link_line = next((l for l in snap1.splitlines() if 'link "数据管理"' in l), None)
    c.ok("抽屉打开且显示导航链接", bool(link_line), snap1[-400:])
    dlg_before = b.eval_value("[...document.querySelectorAll('[role=dialog]')].filter(e => e.getBoundingClientRect().width > 0).length")
    c.obs("抽屉打开时可见 dialog 数", str(dlg_before))
    if link_line:
        m = re.search(r"ref=(e\d+)\]", link_line)
        if m:
            b.click_ref("@" + m.group(1))
        time.sleep(0.9)
        c.ok("点击数据管理后路由生效", "/console/databases" in b.url(), b.url())
        dlg_after = b.eval_value("[...document.querySelectorAll('[role=dialog]')].filter(e => e.getBoundingClientRect().width > 0).length")
        snap2 = b.snap()
        still_link = any('link "数据管理"' in l for l in snap2.splitlines())
        c.ok("点击菜单项后抽屉自动关闭", dlg_after == 0 and not still_link, "visible_dialogs=%s still_link=%s" % (dlg_after, still_link))
        c.shot("mobile-drawer-retest")
    # selected current item behavior: if drawer still open, click 数据管理 again
    b.snap()
    cur_line = next((l for l in b.last_snap.splitlines() if 'link "数据管理"' in l), None)
    if cur_line:
        m = re.search(r"ref=(e\d+)\]", cur_line)
        pre = b.url().strip()
        if m:
            b.click_ref("@" + m.group(1))
        time.sleep(0.7)
        dlg_cur = b.eval_value("[...document.querySelectorAll('[role=dialog]')].filter(e => e.getBoundingClientRect().width > 0).length")
        c.ok("点击当前选中项后抽屉关闭", dlg_cur == 0, "before=%s after=%s visible_dialogs=%s" % (pre, b.url().strip(), dlg_cur))
    else:
        c.obs("点击当前选中项", "抽屉已关闭，无需二次验证")
    b.set_viewport(1280, 800)

print("DONE retest-fn-g")
