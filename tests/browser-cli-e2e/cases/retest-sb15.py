#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
FKEY = fx["projects"][P1]["full_key"]
RAW = Api()

def hdr(key):
    return {"X-API-Key": key, "X-SimpleBase-Project": P1}

def goto_sb():
    prepare(b, "/console/sandboxes", P1)
    b.goto("/console/sandboxes", wait_ms=1000)
    b.wait_sel("table", timeout_ms=9000)
    wait_until(lambda: "云沙盒列表" in body_text(b), timeout=8, interval=0.3)
    time.sleep(0.4)

def rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim()).filter(t=>t && !t.includes('暂无数据') && !t.includes('没有符合当前筛选条件的结果'))""")
    return v if isinstance(v, list) else []

def all_rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def wait_rows(timeout=12, needle=None):
    wait_until(lambda: bool(rows()), timeout=timeout, interval=0.3)
    if needle:
        wait_until(lambda: bool(row_of(needle)), timeout=timeout, interval=0.3)

def row_of(needle):
    for r in rows():
        if needle in r:
            return r
    return None

def sel_option(label, option):
    return choose_option(b, '[aria-label="%s"]' % label, option, exact=True)

def dialog_btn_state(label):
    return b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); return x ? x.disabled : null; })()" % json.dumps(label))

def dialog_click(label):
    pt = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); if(!x||x.disabled) return null; const r=x.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()" % json.dumps(label))
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(0.4)
    return rc == 0

def el_value(sel):
    return b.eval_value("(() => { const e=document.querySelector(%s); return e ? e.value : null; })()" % json.dumps(sel))

def sb_create(name, timeout_s=300, template="host"):
    st, body = RAW.post("/e2b/sandboxes", {"templateID": template, "timeout": timeout_s, "metadata": {"name": name}}, headers=hdr(FKEY))
    return st, (body.get("sandboxID") if isinstance(body, dict) else None), body

def sb_list():
    st, body = RAW.get("/e2b/v2/sandboxes", headers=hdr(FKEY))
    return st, (body if isinstance(body, list) else [])

# ================= SB-01 retest =================
with rec.case("SB-01", "沙盒列表：表头八列、状态/来源筛选、空态、刷新（重测）", "P1", "SB") as c:
    goto_sb()
    wait_rows(12)
    h = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("表头八列", ["名称", "状态", "模板", "规格", "来源", "最近活跃", "到期", "操作"], h if isinstance(h, list) else h)
    txt = body_text(b)
    c.contains("加载云沙盒列表卡片标题", "云沙盒列表", txt)
    rs = rows()
    c.ok("存在遗留沙盒行", bool(rs), str(rs)[:400])
    r0 = rs[0] if rs else ""
    c.contains("行含模板 alias base", "base", r0)
    c.contains("行含规格 1C / 256M", "1C / 256M", r0)
    c.ok("行含来源与状态", ("running" in r0 or "paused" in r0) and ("控制台" in r0 or "API" in r0), r0[:250])
    c.obs("模板列展示 alias", "列表模板列展示接口 alias（base）；创建弹窗模板选项来自 capabilities.images（host），两处展示不同名")
    c.shot("list")
    # 状态筛选 running：若当前无 running 行则为空（SB-02/04 后已有 running）
    has_running = any("running" in r for r in rs)
    c.ok("按状态筛选选 running", sel_option("按状态过滤", "running"))
    time.sleep(0.6)
    rs_run = rows()
    if has_running:
        c.ok("running 筛选仅展示运行中行", bool(rs_run) and all("running" in r for r in rs_run), str(rs_run)[:300])
    else:
        c.ok("running 筛选展示空态", not rs_run and "没有符合当前筛选条件的结果" in body_text(b), str(all_rows())[:300])
    # 状态筛选 paused
    c.ok("按状态筛选选 paused", sel_option("按状态过滤", "paused"))
    time.sleep(0.6)
    rs_p = rows()
    c.ok("paused 筛选仅展示 paused 行", all("paused" in r for r in rs_p) and any("bcli-sandbox" in r for r in rs_p), str(rs_p)[:300])
    # 来源筛选 Agent -> 空态（过滤掉空态占位行后）
    c.ok("按来源筛选选 Agent", sel_option("按来源过滤", "Agent"))
    time.sleep(0.6)
    txt2 = body_text(b)
    c.ok("Agent 来源筛选结果为空态", not rows() and "没有符合当前筛选条件的结果" in txt2, "rows=%s" % str(all_rows())[:300])
    c.contains("空态提供清除筛选", "清除筛选", txt2)
    c.shot("filter-empty")
    okc, _, _ = b.click_button("清除筛选")
    time.sleep(0.7)
    c.ok("点击清除筛选恢复列表", okc and bool(rows()), str(rows())[:300])
    # 来源 控制台
    c.ok("按来源筛选选 控制台", sel_option("按来源过滤", "控制台"))
    time.sleep(0.6)
    c.ok("控制台来源筛选仅展示控制台行", bool(rows()) and all("控制台" in r for r in rows()), str(rows())[:300])
    sel_option("按状态过滤", "全部"); time.sleep(0.3)
    sel_option("按来源过滤", "全部"); time.sleep(0.3)
    okr, _, _ = b.click_button("刷新")
    time.sleep(1.0)
    c.ok("刷新按钮可用且列表保持", okr and bool(rows()), str(rows())[:300])

# ================= SB-05 retest =================
DEL_NAME = "bcli-sb-del2-%d" % TS
with rec.case("SB-05", "状态/来源筛选与删除确认/取消/移除（重测）", "P1", "SB") as c:
    st, sid, body = sb_create(DEL_NAME, timeout_s=180)
    c.eq("API 创建临时待删沙盒", 201, st, str(body)[:300])
    c.ok("返回 sandboxID", bool(sid), str(sid))
    goto_sb()
    b.click_button("刷新"); time.sleep(1.0)
    wait_rows(10, DEL_NAME)
    c.ok("刷新后列表出现待删沙盒", bool(row_of(DEL_NAME)), str(rows())[:500])
    c.ok("筛选状态 running", sel_option("按状态过滤", "running")); time.sleep(0.5)
    c.ok("筛选来源 API", sel_option("按来源过滤", "API")); time.sleep(0.5)
    rs = rows()
    c.ok("筛选中包含 API 新建沙盒", any(DEL_NAME in r for r in rs), str(rs)[:400])
    c.ok("筛选排除控制台沙盒", not any("bcli-sandbox" in r for r in rs), str(rs)[:400])
    c.shot("filter-api-running")
    okc = row_click(b, DEL_NAME, "删除"); time.sleep(0.6)
    c.ok("打开删除确认弹窗", okc and dialog_open(b), "dialog=" + dialog_title(b))
    c.contains("删除确认包含沙盒名", DEL_NAME, dialog_text(b))
    okcancel, _, _ = b.click_button("取消"); time.sleep(0.5)
    c.ok("取消删除后弹窗关闭", okcancel and not dialog_open(b))
    c.ok("取消后沙盒仍存在", bool(row_of(DEL_NAME)), str(rows())[:300])
    clear_toasts(b)
    row_click(b, DEL_NAME, "删除"); time.sleep(0.6)
    okd = dialog_click("确定")
    c.ok("点击确定确认删除", okd)
    got = wait_until(lambda: any("沙盒已删除" in t for t in toasts(b)), timeout=10, interval=0.3)
    c.ok("删除成功 toast", bool(got), str(toasts(b)))
    wait_until(lambda: not row_of(DEL_NAME), timeout=10, interval=0.35)
    c.ok("删除后列表行消失", not row_of(DEL_NAME), str(rows())[:400])
    stl, lst = sb_list()
    c.ok("API 列表不含已删除沙盒", sid not in [x.get("sandboxID") for x in lst], "sid=" + str(sid))
    # 重置筛选后确认主测试沙盒仍保留
    sel_option("按状态过滤", "全部"); time.sleep(0.3)
    sel_option("按来源过滤", "全部"); time.sleep(0.4)
    main_name = (load_fixtures().get("sandbox") or {}).get("name") or ""
    c.ok("主测试沙盒仍保留", bool(main_name) and bool(row_of(main_name)), "main=%s rows=%s" % (main_name, str(rows())[:400]))
    c.shot("after-delete")
    fx2 = load_fixtures(); fx2["sandbox_deleted"] = {"name": DEL_NAME, "id": sid}; save_fixtures(fx2)

print("DONE retest-sb")
