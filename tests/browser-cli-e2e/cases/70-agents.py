#!/usr/bin/env python3
import os, sys, re, time, json
from urllib.parse import urlparse, parse_qs
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
import ui as _ui

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
TAG_NAME = "bcli_tag_%d" % TS
TAG_RENAMED = "bcli_tagr_%d" % TS
TH_TITLE = "bcli_th_%d" % TS
MSG_MARK = "bcli_msg_%d" % TS

def goto(path, wait=1.0):
    b.goto(path, wait_ms=int(wait * 1000))
    time.sleep(0.35)

def txt():
    return body_text(b)

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

def visible_btn_expr(text, exact=True):
    cond = "(x.innerText||'').trim() === %s" % json.dumps(text) if exact else "(x.innerText||'').includes(%s)" % json.dumps(text)
    return "[...document.querySelectorAll('button,[role=button],a')].filter(x => { const r = x.getBoundingClientRect(); return r.width > 0 && r.height > 0; }).find(x => %s)" % cond

def click_btn(text, exact=True, wait=0.5):
    ok, _, _ = b.click_button(text, exact=exact)
    if ok:
        time.sleep(wait)
        return True
    return click_expr(visible_btn_expr(text, exact), wait)

def click_sel(sel, wait=0.5):
    return click_expr("document.querySelector(%s)" % json.dumps(sel), wait)

def js_click(expr, wait=0.4):
    ok = b.eval_value("(() => { const el = (%s); if (!el) return false; el.click(); return true; })()" % expr)
    time.sleep(wait)
    return bool(ok)

def dialog_btn_state(label):
    return _ui.dialog_button_state(b, label)

def dialog_click(label, wait=0.45):
    return _ui.dialog_click(b, label, wait=wait)

def url_info():
    u = urlparse(b.url())
    return u.path, parse_qs(u.query)

def url_thread_id():
    p, q = url_info()
    return (q.get("thread") or [""])[0]

def url_tab():
    p, q = url_info()
    return (q.get("tab") or [""])[0]

def tabs_info():
    v = b.eval_json("[...document.querySelectorAll('[data-agent-tab]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    return v if isinstance(v, list) else []

def active_tab():
    return b.eval_value("(() => { const t=[...document.querySelectorAll('[data-agent-tab]')].find(x=>x.getAttribute('aria-selected')==='true' || x.getAttribute('data-state')==='active'); return t ? t.getAttribute('data-agent-tab') : ''; })()") or ""

def click_tab(key, wait=1.0):
    return click_expr("document.querySelector('[data-agent-tab=\"%s\"]')" % key, wait)

def sidebar_text():
    return b.eval_value("(document.querySelector('[data-agent-workspace-sidebar]')?.innerText||'')") or ""

def sidebar_groups():
    return b.eval_json("""[...document.querySelectorAll('[data-sidebar-group]')].filter(g=>{const r=g.getBoundingClientRect();return r.width>0&&r.height>0;}).map(g=>({id:g.getAttribute('data-sidebar-group'), text:(g.innerText||'').replace(/\s+/g,' ').trim()}))""") or []

def card_text():
    return b.eval_value("""(() => { const ta=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); if (!ta) return ''; const card = ta.closest('[data-slot=card]') || ta.parentElement.parentElement.parentElement; return card ? (card.innerText||'') : ''; })()""") or ""

def select_near(label, option, timeout=5):
    return choose_near(b, label, option, exact=True, timeout=timeout)

def api_agents():
    st, body = api.get("/v1/projects/%s/agents" % P1)
    return body.get("agents") if st == 200 and isinstance(body, dict) else []

def api_tags():
    st, body = api.get("/v1/projects/%s/agent-tags" % P1)
    return body.get("tags") if st == 200 and isinstance(body, dict) else []

def api_tag_by_name(name):
    for t in api_tags() or []:
        if t.get("name") == name:
            return t
    return None

def api_threads(tag_id=None):
    path = "/v1/projects/%s/agent-threads?limit=50" % P1 + ("&tag_id=" + tag_id if tag_id else "")
    st, body = api.get(path)
    return body.get("threads") if st == 200 and isinstance(body, dict) else []

def api_messages(tid):
    st, body = api.get("/v1/projects/%s/agent-threads/%s/messages" % (P1, tid))
    if st == 200 and isinstance(body, dict):
        return body.get("messages") if isinstance(body.get("messages"), list) else (body.get("items") if isinstance(body.get("items"), list) else [])
    return []

def api_runs():
    st, body = api.get("/v1/projects/%s/agent-runs?limit=50" % P1)
    return body.get("runs") if st == 200 and isinstance(body, dict) else []

def msg_text(m):
    if isinstance(m, str):
        return m
    return str(m.get("content") or m.get("text") or "")

def msg_role(m):
    if not isinstance(m, dict):
        return ""
    return str(m.get("role") or m.get("kind") or "")

def open_thread_menu(tid):
    return js_click("document.querySelector('[data-sidebar-thread-more=\"%s\"]')" % tid, 0.5)

def new_thread_in(group):
    click_expr("document.querySelector('[data-sidebar-group-add=\"%s\"]')" % group, 0.45)
    ok = click_expr("document.querySelector('[data-group-new-thread=\"%s\"]')" % group, 0.6)
    return ok

# ================= A-01 =================
with rec.case("A-01", "六个胶囊页签顺序固定/切换后 URL 同步/默认落点", "P0", "A") as c:
    prepare(b, "/console/agents", P1)
    goto("/console/agents", 1.2)
    wait_until(lambda: len(tabs_info()) == 6, timeout=10, interval=0.3)
    c.eq("六个页签顺序固定", ["协作群", "助手", "审批队列", "模型", "MCP", "Trace 日志"], tabs_info())
    p, q = url_info()
    c.ok("默认落点 /console/agents 且选中助手页签", p == "/console/agents" and url_tab() == "" and active_tab() == "fleet", "path=%s query=%s active=%s" % (p, q, active_tab()))
    c.ok("页签常显（助手页签默认内容）", "管理与观测项目内的 Codex Agent" in txt())
    # 协作群
    c.ok("点击协作群页签", click_tab("workspace", 1.2))
    wait_until(lambda: url_info()[0] == "/console/threads", timeout=6, interval=0.3)
    p, q = url_info()
    c.ok("协作群 URL 同步为 /console/threads", p == "/console/threads", b.url())
    c.eq("协作群页签选中态", "workspace", active_tab())
    # 审批队列
    c.ok("点击审批队列页签", click_tab("approvals", 1.0))
    wait_until(lambda: url_tab() == "approvals", timeout=6, interval=0.3)
    c.ok("审批队列 URL 带 ?tab=approvals", url_info()[0] == "/console/agents" and url_tab() == "approvals", b.url())
    c.eq("审批队列页签选中态", "approvals", active_tab())
    c.contains("审批队列内容渲染", "审批队列", txt())
    # 模型
    c.ok("点击模型页签", click_tab("models", 1.0))
    wait_until(lambda: url_tab() == "models", timeout=6, interval=0.3)
    c.ok("模型 URL 带 ?tab=models", url_tab() == "models", b.url())
    c.eq("模型页签选中态", "models", active_tab())
    c.contains("模型内容渲染", "API Key", txt())
    # MCP
    c.ok("点击 MCP 页签", click_tab("mcp", 1.0))
    wait_until(lambda: url_tab() == "mcp", timeout=6, interval=0.3)
    c.ok("MCP URL 带 ?tab=mcp", url_tab() == "mcp", b.url())
    c.eq("MCP 页签选中态", "mcp", active_tab())
    c.contains("MCP 内容渲染", "内置 MCP", txt())
    # Trace
    c.ok("点击 Trace 日志页签", click_tab("traces", 1.0))
    wait_until(lambda: url_tab() == "traces", timeout=6, interval=0.3)
    c.ok("Trace URL 带 ?tab=traces", url_tab() == "traces", b.url())
    c.eq("Trace 日志页签选中态", "traces", active_tab())
    c.contains("Trace 内容渲染", "模型调用 Trace", txt())
    c.shot("traces")
    # 助手
    c.ok("点击助手页签", click_tab("fleet", 1.0))
    wait_until(lambda: url_tab() == "" and url_info()[0] == "/console/agents", timeout=6, interval=0.3)
    p, q = url_info()
    c.ok("助手 URL 清除 tab 参数", p == "/console/agents" and url_tab() == "", b.url())
    c.eq("助手页签选中态", "fleet", active_tab())
    c.shot("fleet")

# ================= A-02 =================
with rec.case("A-02", "协作群标签树与会话列表：分组/搜索/空态/清空恢复", "P1", "A") as c:
    prepare(b, "/console/threads", P1)
    goto("/console/threads?tag=general", 1.3)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    gs = sidebar_groups()
    gids = [g["id"] for g in gs]
    joined = " ".join(g["text"] for g in gs)
    c.ok("内置四个分组齐全（通用/告警/统计/定时）", all(k in gids for k in ["general", "alerts", "stats", "scheduled"]) and all(n in joined for n in ["通用", "告警", "统计", "定时"]), str(gs)[:400])
    c.ok("分组展示会话数", bool(b.eval_value("document.querySelectorAll('[data-sidebar-group] [data-sidebar-count]').length >= 4")))
    c.ok("搜索框存在", bool(b.eval_value("Boolean(document.querySelector('input[placeholder=\"搜索标签或会话\"]'))")))
    c.contains("默认展示分组总览", "通用", txt())
    # 搜索命中
    b.fill_sel('input[placeholder="搜索标签或会话"]', "告警"); time.sleep(0.7)
    hit = sidebar_groups()
    c.ok("搜索过滤标签为告警", len(hit) >= 1 and all("告警" in g["text"] for g in hit), str(hit)[:300])
    # 搜索无结果
    b.fill_sel('input[placeholder="搜索标签或会话"]', "bcli_nomatch_zz"); time.sleep(0.7)
    nohit = sidebar_groups()
    c.ok("搜索无结果有空态", (not nohit) and ("没有匹配的助手" in txt() or "没有匹配" in txt()), "groups=%s body=%s" % (str(nohit)[:100], txt()[-200:]))
    c.shot("search-empty")
    # 清空恢复
    b.fill_sel('input[placeholder="搜索标签或会话"]', ""); time.sleep(0.8)
    restored = sidebar_groups()
    c.ok("清空搜索恢复分组", len(restored) >= len(gs) and any(g["id"] == "general" for g in restored), str(restored)[:300])
    c.shot("workspace")

# ================= A-03 =================
agents = api_agents()
A_IDS = [a.get("id") for a in agents if a.get("id")]
with rec.case("A-03", "新建标签：名称必填校验/成员多选/创建后入树", "P1", "A") as c:
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    c.ok("打开新建标签弹窗", click_expr("document.querySelector('[data-sidebar-new-tag]')", 0.7) and dialog_open(b) and "新建标签" in dialog_title(b), dialog_title(b))
    c.eq("名称为空时确定按钮禁用", True, dialog_btn_state("确定"))
    cb_count = b.eval_value("document.querySelectorAll('[data-tag-agent-check]').length")
    c.ok("弹窗展示助手多选列表", isinstance(cb_count, (int, float)) and cb_count >= 4, "count=%s" % cb_count)
    b.fill_sel("#agent-tag-name", TAG_NAME); time.sleep(0.5)
    c.eq("填写名称后确定按钮可用", False, dialog_btn_state("确定"))
    a0, a1, a2 = A_IDS[0], A_IDS[1], A_IDS[2]
    c.ok("勾选成员1", click_sel('input[data-tag-agent-check="%s"]' % a0, 0.3), a0)
    c.ok("勾选成员2", click_sel('input[data-tag-agent-check="%s"]' % a1, 0.3), a1)
    checked = b.eval_value("(() => { const a=document.querySelector('input[data-tag-agent-check=\"%s\"]'), b=document.querySelector('input[data-tag-agent-check=\"%s\"]'); return Boolean(a&&a.checked&&b&&b.checked); })()" % (a0, a1))
    c.ok("两个成员复选框已选中", bool(checked))
    c.shot("create-tag")
    c.ok("点击确定提交新建", dialog_click("确定", 0.6))
    c.ok("创建后弹窗关闭", wait_until(lambda: not dialog_open(b), timeout=6, interval=0.2))
    wait_until(lambda: TAG_NAME in sidebar_text(), timeout=8, interval=0.3)
    c.contains("新标签出现在树中", TAG_NAME, sidebar_text())
    tag = wait_until(lambda: api_tag_by_name(TAG_NAME), timeout=8, interval=0.3) or {}
    ids = tag.get("agent_ids") or []
    c.ok("后端已创建标签且成员正确", bool(tag.get("id")) and set(ids) == {a0, a1}, "tag=%s" % str(tag)[:300])
    fx2 = load_fixtures(); fx2["agent_tag"] = {"id": tag.get("id"), "name": TAG_NAME, "agents": [a0, a1]}; save_fixtures(fx2)
    c.shot("tag-created")

# ================= A-04 =================
with rec.case("A-04", "标签群设置：预填/重命名/成员增删/保存并持久", "P1", "A") as c:
    tag = (load_fixtures().get("agent_tag") or {})
    tag_id = tag.get("id") or ""
    c.ok("存在待测标签", bool(tag_id), str(tag))
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    c.ok("打开群更多菜单", click_expr("document.querySelector('[data-sidebar-group-more=\"%s\"]')" % tag_id, 0.5))
    c.ok("点击群设置", click_btn("群设置", True, 0.7) and dialog_open(b), dialog_title(b))
    c.contains("群设置弹窗标题含原标签名", "#" + TAG_NAME, dialog_title(b) + " " + dialog_text(b))
    c.eq("名称输入框预填正确", TAG_NAME, str(b.eval_value("document.querySelector('#agent-tag-name')?.value")))
    a0, a1, a2 = A_IDS[0], A_IDS[1], A_IDS[2]
    states = b.eval_value("""(() => { const m={}; document.querySelectorAll('input[data-tag-agent-check]').forEach(x=>{ m[x.getAttribute('data-tag-agent-check')]=Boolean(x.checked); }); return m; })()""")
    c.ok("成员预填为已选两位", isinstance(states, dict) and states.get(a0) is True and states.get(a1) is True and states.get(a2) is False, str(states)[:200])
    # 取消一个旧成员 + 新增一个成员
    c.ok("取消勾选成员2", click_sel('input[data-tag-agent-check="%s"]' % a1, 0.3))
    c.ok("勾选成员3", click_sel('input[data-tag-agent-check="%s"]' % a2, 0.3))
    b.fill_sel("#agent-tag-name", TAG_RENAMED); time.sleep(0.5)
    c.shot("edit-tag")
    c.ok("点击确定保存群设置", dialog_click("确定", 0.6))
    c.ok("保存后弹窗关闭", wait_until(lambda: not dialog_open(b), timeout=6, interval=0.2))
    wait_until(lambda: TAG_RENAMED in sidebar_text(), timeout=8, interval=0.3)
    c.contains("标签树展示重命名后名称", TAG_RENAMED, sidebar_text())
    t2 = wait_until(lambda: api_tag_by_name(TAG_RENAMED), timeout=8, interval=0.3) or {}
    ids = set(t2.get("agent_ids") or [])
    c.ok("后端成员增删已持久", ids == {a0, a2}, "ids=%s" % str(t2.get("agent_ids")))
    b.reload(wait_ms=1300); time.sleep(0.8)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=8, interval=0.3)
    c.ok("刷新后重命名与成员状态保持", TAG_RENAMED in sidebar_text(), sidebar_text()[:200])
    fx2 = load_fixtures(); fx2["agent_tag"]["name"] = TAG_RENAMED; fx2["agent_tag"]["agents"] = [a0, a2]; save_fixtures(fx2)

# ================= A-05 =================
with rec.case("A-05", "新建会话/重命名/删除会话与 URL thread 参数同步", "P1", "A") as c:
    tag = (load_fixtures().get("agent_tag") or {})
    tag_id = tag.get("id") or ""
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    c.ok("侧栏群+菜单打开", click_expr("document.querySelector('[data-sidebar-group-add=\"%s\"]')" % tag_id, 0.5))
    c.ok("点击新建会话", click_expr("document.querySelector('[data-group-new-thread=\"%s\"]')" % tag_id, 0.8))
    tid = wait_until(lambda: url_thread_id() or None, timeout=9, interval=0.3) or ""
    c.ok("新建会话后 URL 带 thread 参数", bool(tid) and ("thread=" + tid) in b.url(), b.url())
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % tid)), timeout=8, interval=0.3)
    c.ok("新会话出现在侧栏列表", bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % tid)))
    st_t, th = api.get("/v1/projects/%s/agent-threads/%s" % (P1, tid))
    c.eq("后端会话详情可读", 200, st_t)
    # 重命名
    c.ok("打开会话更多菜单", open_thread_menu(tid))
    c.ok("点击重命名会话", click_btn("重命名会话", True, 0.6) and dialog_open(b), dialog_title(b))
    c.eq("重命名弹窗预填当前标题", str((th or {}).get("title") or ""), str(b.eval_value("document.querySelector('#thread-rename')?.value")))
    b.fill_sel("#thread-rename", TH_TITLE); time.sleep(0.4)
    c.ok("提交重命名", dialog_click("确定", 0.6))
    c.ok("重命名后弹窗关闭", wait_until(lambda: not dialog_open(b), timeout=6, interval=0.2))
    wait_until(lambda: TH_TITLE in sidebar_text(), timeout=8, interval=0.3)
    c.contains("侧栏展示新会话标题", TH_TITLE, sidebar_text())
    st_t2, th2 = api.get("/v1/projects/%s/agent-threads/%s" % (P1, tid))
    c.eq("后端会话标题已更新", TH_TITLE, (th2 or {}).get("title") if isinstance(th2, dict) else None)
    c.shot("thread-renamed")
    b.reload(wait_ms=1300); time.sleep(0.8)
    wait_until(lambda: TH_TITLE in sidebar_text(), timeout=8, interval=0.3)
    c.ok("刷新后标题与 thread 参数保持", TH_TITLE in sidebar_text() and url_thread_id() == tid, "url=%s side=%s" % (b.url(), sidebar_text()[:120]))
    # 删除
    c.ok("再次打开会话更多菜单", open_thread_menu(tid))
    c.ok("点击归档会话", click_btn("归档会话", True, 0.5))
    c.ok("出现删除确认弹窗", dialog_open(b) and "确认删除当前会话" in dialog_text(b), dialog_text(b)[:120])
    c.ok("确认删除", dialog_click("确定", 0.7))
    gone = wait_until(lambda: not b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % tid), timeout=8, interval=0.3)
    c.ok("删除后会话从侧栏移除", bool(gone), sidebar_text()[:200])
    st_t3, _ = api.get("/v1/projects/%s/agent-threads/%s" % (P1, tid))
    still = any(x.get("id") == tid for x in api_threads(tag_id) or [])
    c.ok("后端会话已删除", st_t3 != 200 and not still, "status=%s" % st_t3)
    c.ok("删除后 URL 不再指向已删会话", url_thread_id() != tid, b.url())
    c.ok("删除最后一个会话后 URL 清除 thread 参数", "thread=" not in b.url(), b.url())

# ================= setup two threads (no record) =================
prepare(b, "/console/threads?tag=general", P1)
goto("/console/threads?tag=general", 1.2)
wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
click_expr("document.querySelector('[data-sidebar-group-add=\"general\"]')", 0.5)
click_expr("document.querySelector('[data-group-new-thread=\"general\"]')", 0.8)
T1 = wait_until(lambda: url_thread_id() or None, timeout=9, interval=0.3) or ""
time.sleep(0.5)
click_expr("document.querySelector('[data-sidebar-group-add=\"general\"]')", 0.5)
click_expr("document.querySelector('[data-group-new-thread=\"general\"]')", 0.8)
def _pick_t2():
    cur = url_thread_id()
    return cur if cur and cur != T1 else None
T2 = wait_until(_pick_t2, timeout=9, interval=0.3) or ""
wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)) and bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T2)), timeout=8, interval=0.3)
print("[SETUP] a_threads t1=%s t2=%s" % (T1, T2), flush=True)
if T1 and T2:
    fx2 = load_fixtures(); fx2["a_threads"] = {"t1": T1, "t2": T2}; save_fixtures(fx2)

# ================= A-07 send =================
SEND_INFO = {}
with rec.case("A-07", "消息输入与发送：@ 点名成员/发送按钮/失败提示与可继续编辑", "P1", "A") as c:
    ths = (load_fixtures().get("a_threads") or {})
    t1 = ths.get("t1") or ""
    c.ok("存在待测会话", bool(t1), str(ths))
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 0.9)
    wait_until(lambda: url_thread_id() == t1, timeout=6, interval=0.3)
    wait_until(lambda: bool(b.eval_value("Boolean([...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}))")), timeout=8, interval=0.3)
    ph = str(b.eval_value("(() => { const t=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return t?t.placeholder:''; })()"))
    c.ok("输入框可用并展示占位提示", ("输入消息" in ph or "点名" in ph), ph)
    # @ 点名
    b.fill_sel("textarea", "@"); time.sleep(0.8)
    opts = b.eval_json("[...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').replace(/\s+/g,' ').trim())")
    opts = opts if isinstance(opts, list) else []
    c.ok("@ 触发助手候选列表", any("通用助手" in o for o in opts), str(opts)[:300])
    c.shot("mention")
    pick = click_expr("([...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').includes('通用助手')))", 0.6)
    val = str(b.eval_value("(() => { const t=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return t?t.value:''; })()"))
    c.ok("选择 @ 候选后写入输入框", bool(pick) and "@通用助手" in val, "val=%s" % val)
    msg = "@通用助手 请只回复 OK，不要调用任何工具。%s" % MSG_MARK
    b.fill_sel("textarea", msg); time.sleep(0.4)
    c.ok("发送按钮可用（非禁用）", bool(b.eval_value("(() => { const x=document.querySelector('button[aria-label=\"发送\"]'); return Boolean(x && !x.disabled); })()")))
    c.shot("composer")
    before_msgs = len(api_messages(t1))
    before_runs = len(api_runs() or [])
    clear_toasts(b)
    sent_ok = click_expr("document.querySelector('button[aria-label=\"发送\"]')", 0.25)
    c.ok("点击发送按钮", sent_ok)
    # 观察发送状态与结果
    started = time.time()
    stop_seen = False
    changed = False
    assistant = ""
    err_toasts = []
    msgs_now = []
    for _ in range(42):
        if b.eval_value("Boolean(document.querySelector('button[aria-label=\"停止生成\"]'))"):
            stop_seen = True
        ts = toasts(b)
        for t in ts:
            if any(k in t for k in ["失败", "错误", "不可用", "未配置", "超时"]):
                if t not in err_toasts:
                    err_toasts.append(t)
        msgs_now = api_messages(t1)
        runs_now = api_runs() or []
        if len(msgs_now) > before_msgs or len(runs_now) > before_runs:
            changed = True
        ass = [m for m in msgs_now if msg_role(m).lower() in ("assistant", "agent") and msg_text(m).strip()]
        if ass:
            assistant = msg_text(ass[-1])
        dom_txt = card_text()
        if "OK" in dom_txt and not assistant:
            assistant = "OK"
        if not stop_seen and b.eval_value("Boolean(document.querySelector('button[aria-label=\"发送\"]'))") and (changed or assistant or err_toasts):
            break
        if assistant and not b.eval_value("Boolean(document.querySelector('button[aria-label=\"停止生成\"]'))"):
            break
        if err_toasts and not stop_seen:
            break
        if time.time() - started > 30:
            break
        time.sleep(0.7)
    elapsed = time.time() - started
    still_sending = bool(b.eval_value("Boolean(document.querySelector('button[aria-label=\"停止生成\"]'))"))
    request_triggered = bool(stop_seen or changed or assistant or err_toasts or still_sending)
    c.ok("发送触发请求（有发送态/消息或运行记录/错误提示）", request_triggered,
         "stop_seen=%s changed=%s msgs=%d runs=%d toasts=%s elapsed=%.1f" % (stop_seen, changed, len(msgs_now), len(api_runs() or []), str(toasts(b))[:200], elapsed))
    c.shot("after-send")
    if still_sending:
        js_click("document.querySelector('button[aria-label=\"停止生成\"]')", 0.5)
        time.sleep(1.0)
    # 发送后仍可编辑
    b.fill_sel("textarea", "bcli_draft_check_%d" % TS); time.sleep(0.35)
    draft_val = str(b.eval_value("(() => { const t=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return t?t.value:''; })()"))
    c.ok("发送后输入框可继续编辑", ("bcli_draft_check_%d" % TS) in draft_val, draft_val[:80])
    c.shot("editable")
    SEND_INFO.update({"assistant": assistant, "err_toasts": err_toasts, "msgs": len(msgs_now), "elapsed": elapsed, "still_sending": still_sending})

# ================= A-08 =================
with rec.case("A-08", "真实对话回流：用户消息与 assistant 回复按顺序渲染", "P2", "A") as c:
    info = SEND_INFO or {}
    t1 = (load_fixtures().get("a_threads") or {}).get("t1") or ""
    ass = info.get("assistant") or ""
    if ass:
        c.ok("assistant 回复已产生", True, ass[:160])
        msgs = api_messages(t1)
        roles = [msg_role(m).lower() for m in msgs]
        c.ok("会话消息含 user 与 assistant 且 user 在前", ("user" in roles) and any(r in ("assistant", "agent") for r in roles) and roles.index("user") < max(i for i, r in enumerate(roles) if r in ("assistant", "agent")), str(roles))
        prepare(b, "/console/threads?tag=general", P1)
        goto("/console/threads?tag=general", 1.2)
        wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
        click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 0.9)
        time.sleep(1.0)
        dtxt = card_text()
        c.ok("页面渲染用户消息标记", MSG_MARK in dtxt or "请只回复 OK" in dtxt, dtxt[:160])
        snip = ass.strip().splitlines()[0][:20]
        c.ok("页面渲染 assistant 回复内容", (snip in dtxt) if snip else True, "snip=%s" % snip)
        c.shot("reply")
    elif info.get("err_toasts"):
        c.add("模型回复（环境/上游影响）", "blocked", "发送已触发但出现错误提示：%s；无法验证真实对话回流" % str(info.get("err_toasts")))
    else:
        c.add("模型回复（环境/上游影响）", "blocked", "30s 内未收到 assistant 回复（msgs=%s elapsed=%.1fs still_sending=%s）；能力探测显示 llm_configured=true" % (info.get("msgs"), info.get("elapsed") or 0, info.get("still_sending")))

# ================= A-09 =================
with rec.case("A-09", "失败/预算耗尽后的错误气泡与继续/重试入口", "P2", "A") as c:
    errs = (SEND_INFO or {}).get("err_toasts") or []
    if errs:
        c.ok("错误提示可见", True, str(errs)[:200])
        prepare(b, "/console/threads?tag=general", P1)
        goto("/console/threads?tag=general", 1.2)
        t1 = (load_fixtures().get("a_threads") or {}).get("t1") or ""
        click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 0.9)
        time.sleep(1.0)
        dtxt = card_text()
        has_entry = any(k in dtxt for k in ["继续本轮", "重试", "继续"])
        red_bubble = b.eval_value("(() => { const els=[...document.querySelectorAll('[data-slot=card] *')].filter(x=>{const t=(x.innerText||''); return t.includes('失败')||t.includes('错误');}); return els.some(x=>(x.className||'').toString().includes('destructive') && (x.className||'').toString().includes('bg-')); })()")
        c.ok("错误气泡非破坏性红色样式", not bool(red_bubble), "red_bubble=%s" % red_bubble)
        c.ok("存在继续/重试入口", has_entry, dtxt[:300])
        c.shot("error")
    else:
        c.obs("失败/重试入口", "本次发送未触发失败或预算耗尽（assistant=%s），错误气泡与继续入口无法端到端复现；按源码存在继续本轮/重试按钮" % (bool((SEND_INFO or {}).get("assistant"))))

# ================= A-06 isolation =================
with rec.case("A-06", "两个会话间切换消息隔离与 URL/选中态同步", "P1", "A") as c:
    ths = (load_fixtures().get("a_threads") or {})
    t1, t2 = ths.get("t1") or "", ths.get("t2") or ""
    c.ok("存在两个测试会话", bool(t1 and t2 and t1 != t2), str(ths))
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 1.0)
    wait_until(lambda: url_thread_id() == t1, timeout=6, interval=0.3)
    c.ok("会话1 URL/选中态正确", url_thread_id() == t1 and b.eval_value("document.querySelector('[data-sidebar-thread=\"%s\"]')?.getAttribute('aria-current') === 'page'" % t1) is True, b.url())
    d1 = card_text()
    has_mark = MSG_MARK in d1 or ("请只回复 OK" in d1)
    if not has_mark:
        msgs1 = api_messages(t1)
        has_mark = any(MSG_MARK in msg_text(m) or "请只回复 OK" in msg_text(m) for m in msgs1)
    c.ok("会话1含本轮发送的消息", bool(has_mark), d1[:200])
    m1 = api_messages(t1)
    # 切换到会话2
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t2, 1.0)
    wait_until(lambda: url_thread_id() == t2, timeout=6, interval=0.3)
    c.ok("会话2 URL/选中态切换正确", url_thread_id() == t2 and b.eval_value("document.querySelector('[data-sidebar-thread=\"%s\"]')?.getAttribute('aria-current') === 'page'" % t2) is True, b.url())
    d2 = card_text()
    c.ok("会话2不显示会话1的消息标记", MSG_MARK not in d2 and "请只回复 OK" not in d2, d2[:200])
    msgs2 = api_messages(t2)
    c.ok("会话2后端消息为空（与会话1隔离）", len(msgs2) == 0, "t2_msgs=%d t1_msgs=%d" % (len(msgs2), len(m1)))
    c.shot("t2-empty")
    # 切回会话1
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 1.0)
    wait_until(lambda: url_thread_id() == t1, timeout=6, interval=0.3)
    d3 = card_text()
    c.ok("切回会话1消息仍在且会话2消息不串入", (MSG_MARK in d3 or "请只回复 OK" in d3) and url_thread_id() == t1, d3[:160])

# ================= A-10 =================
with rec.case("A-10", "计划卡：简单计划折叠展开/复杂计划/375px 不溢出", "P2", "A") as c:
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    t1 = (load_fixtures().get("a_threads") or {}).get("t1") or ""
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 0.9)
    time.sleep(0.8)
    has_plan = bool(b.eval_value("Boolean(document.querySelector('[data-thread-plan-card], [data-agent-turns] [class*=plan]'))"))
    body = card_text()
    if has_plan:
        c.ok("计划卡已渲染", True, body[:200])
        c.ok("计划卡包含目标/步骤/任务可读信息", any(k in body for k in ["目标", "步骤", "任务", "分支"]), body[:300])
        c.shot("plan")
    else:
        c.add("计划卡复现", "blocked", "本次短对话未产生 plan 帧（页面无 [data-thread-plan-card] 或计划卡节点）；计划卡折叠/展开/复杂计划需协作轮次产出 Plan 帧后验证，当前环境无法稳定复现")
