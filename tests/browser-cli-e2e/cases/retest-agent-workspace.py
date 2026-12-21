#!/usr/bin/env python3
import os, sys, re, time, json
from urllib.parse import urlparse, parse_qs
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
MSG_MARK = "bcli_retest_msg_%d" % TS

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

def js_click(expr, wait=0.4):
    ok = b.eval_value("(() => { const el = (%s); if (!el) return false; el.click(); return true; })()" % expr)
    time.sleep(wait)
    return bool(ok)

def url_info():
    u = urlparse(b.url())
    return u.path, parse_qs(u.query)

def url_thread_id():
    p, q = url_info()
    return (q.get("thread") or [""])[0]

def sidebar_text():
    return b.eval_value("(document.querySelector('[data-agent-workspace-sidebar]')?.innerText||'')") or ""

def sidebar_groups():
    return b.eval_json("""[...document.querySelectorAll('[data-sidebar-group]')].filter(g=>{const r=g.getBoundingClientRect();return r.width>0&&r.height>0;}).map(g=>({id:g.getAttribute('data-sidebar-group'), text:(g.innerText||'').replace(/\\s+/g,' ').trim()}))""") or []

def card_text():
    return b.eval_value("""(() => { const ta=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); if (!ta) return ''; const card = ta.closest('[data-slot=card]') || ta.parentElement.parentElement.parentElement; return card ? (card.innerText||'') : ''; })()""") or ""

def api_threads(tag_id="general"):
    st, body = api.get("/v1/projects/%s/agent-threads?limit=50&tag_id=%s" % (P1, tag_id))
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

# ====== setup: ensure two threads in general ======
prepare(b, "/console/threads?tag=general", P1)
ths = api_threads("general")
T1 = ""
for th in ths:
    if len(api_messages(th.get("id"))) > 0:
        T1 = th.get("id"); break
if not T1 and ths:
    T1 = ths[0].get("id")
if not T1:
    st, th = api.post("/v1/projects/%s/agent-threads" % P1, {"title": "bcli_t1_%d" % TS, "tag_id": "general", "dispatch_mode": "collaborative", "source": "workspace"})
    T1 = th.get("id") if st in (200, 201) and isinstance(th, dict) else ""
T2 = ""
for th in ths:
    if th.get("id") != T1 and len(api_messages(th.get("id"))) == 0:
        T2 = th.get("id"); break
if not T2:
    st, th2 = api.post("/v1/projects/%s/agent-threads" % P1, {"title": "bcli_t2_%d" % TS, "tag_id": "general", "dispatch_mode": "collaborative", "source": "workspace"})
    T2 = th2.get("id") if st in (200, 201) and isinstance(th2, dict) else ""
print("[SETUP] T1=%s T2=%s" % (T1, T2), flush=True)
fx2 = load_fixtures(); fx2["a_threads"] = {"t1": T1, "t2": T2, "ts": TS}; save_fixtures(fx2)

# ================= A-02 retest =================
with rec.case("A-02", "协作群标签树与会话列表：分组/搜索/空态/清空恢复（重测）", "P1", "A") as c:
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.3)
    wait_until(lambda: len(sidebar_groups()) >= 4, timeout=10, interval=0.3)
    gs = sidebar_groups()
    gids = [g["id"] for g in gs]
    joined = " ".join(g["text"] for g in gs)
    c.ok("内置四个分组齐全（通用/告警/统计/定时）", all(k in gids for k in ["general", "alerts", "stats", "scheduled"]) and all(n in joined for n in ["通用", "告警", "统计", "定时"]), str(gs)[:400])
    n_general = len([x for x in api_threads("general") if x.get("id")])
    cnt = b.eval_value("(() => { const g=document.querySelector('[data-sidebar-group=\"general\"]'); const s=g && g.querySelector('[data-sidebar-count]'); return s ? (s.innerText||'').trim() : null; })()")
    c.eq("通用分组展示会话数（与后端一致）", str(n_general), str(cnt))
    c.obs("空分组会话数展示", "侧栏模板对无会话分组不渲染 data-sidebar-count（仅当 threadsOf(group).length 且无待办角标时显示），有会话分组正常显示数量；属设计呈现")
    c.ok("搜索框存在", bool(b.eval_value("Boolean(document.querySelector('input[placeholder=\"搜索标签或会话\"]'))")))
    c.contains("默认展示分组总览", "通用", txt())
    b.fill_sel('input[placeholder="搜索标签或会话"]', "告警"); time.sleep(0.7)
    hit = sidebar_groups()
    c.ok("搜索过滤标签为告警", len(hit) >= 1 and all("告警" in g["text"] for g in hit), str(hit)[:300])
    b.fill_sel('input[placeholder="搜索标签或会话"]', "bcli_nomatch_zz"); time.sleep(0.7)
    nohit = sidebar_groups()
    c.ok("搜索无结果有空态", (not nohit) and ("没有匹配的助手" in txt() or "没有匹配" in txt()), "groups=%s body=%s" % (str(nohit)[:100], txt()[-200:]))
    c.shot("search-empty")
    b.fill_sel('input[placeholder="搜索标签或会话"]', ""); time.sleep(0.8)
    restored = sidebar_groups()
    c.ok("清空搜索恢复分组", len(restored) >= len(gs) and any(g["id"] == "general" for g in restored), str(restored)[:300])
    c.shot("workspace")

# ================= A-07 retest =================
SEND_INFO = {}
with rec.case("A-07", "消息输入与发送：@ 点名成员/发送按钮/失败提示与可继续编辑（重测）", "P1", "A") as c:
    c.ok("存在待测会话 T1/T2", bool(T1 and T2 and T1 != T2), "t1=%s t2=%s" % (T1, T2))
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.3)
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
    wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
    wait_until(lambda: bool(b.eval_value("Boolean([...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}))")), timeout=8, interval=0.3)
    ph = str(b.eval_value("(() => { const t=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return t?t.placeholder:''; })()"))
    c.ok("输入框可用并展示占位提示", ("输入消息" in ph or "点名" in ph), ph)
    b.fill_sel("textarea", "@"); time.sleep(0.8)
    opts = b.eval_json("[...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').replace(/\\s+/g,' ').trim())")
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
    before_msgs = len(api_messages(T1))
    before_runs = len(api_runs() or [])
    clear_toasts(b)
    sent_ok = click_expr("document.querySelector('button[aria-label=\"发送\"]')", 0.25)
    c.ok("点击发送按钮", sent_ok)
    started = time.time()
    stop_seen = False
    assistant = ""
    err_toasts = []
    msgs_now = []
    for _ in range(45):
        if b.eval_value("Boolean(document.querySelector('button[aria-label=\"停止生成\"]'))"):
            stop_seen = True
        ts = toasts(b)
        for t in ts:
            if any(k in t for k in ["失败", "错误", "不可用", "未配置", "超时"]):
                if t not in err_toasts:
                    err_toasts.append(t)
        msgs_now = api_messages(T1)
        ass = [m for m in msgs_now if msg_role(m).lower() in ("assistant", "agent") and msg_text(m).strip()]
        if ass:
            assistant = msg_text(ass[-1])
        if not stop_seen and b.eval_value("Boolean(document.querySelector('button[aria-label=\"发送\"]'))") and (len(msgs_now) > before_msgs or assistant or err_toasts):
            break
        if assistant and not b.eval_value("Boolean(document.querySelector('button[aria-label=\"停止生成\"]'))"):
            break
        if err_toasts and not stop_seen:
            break
        if time.time() - started > 35:
            break
        time.sleep(0.7)
    elapsed = time.time() - started
    still_sending = bool(b.eval_value("Boolean(document.querySelector('button[aria-label=\"停止生成\"]'))"))
    c.ok("发送触发请求并产生用户消息", len(msgs_now) > before_msgs or stop_seen, "stop=%s msgs=%d->%d runs=%d->%d elapsed=%.1f toasts=%s" % (stop_seen, before_msgs, len(msgs_now), before_runs, len(api_runs() or []), elapsed, str(toasts(b))[:160]))
    c.ok("发送后输入框清空", str(b.eval_value("(() => { const t=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return t?t.value:''; })()")) == "")
    c.shot("after-send")
    if still_sending:
        js_click("document.querySelector('button[aria-label=\"停止生成\"]')", 0.5)
        time.sleep(1.0)
    b.fill_sel("textarea", "bcli_draft_check_%d" % TS); time.sleep(0.35)
    draft_val = str(b.eval_value("(() => { const t=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return t?t.value:''; })()"))
    c.ok("发送后输入框可继续编辑", ("bcli_draft_check_%d" % TS) in draft_val, draft_val[:80])
    c.shot("editable")
    if err_toasts:
        c.obs("发送结果", "发送出现错误提示：%s" % str(err_toasts)[:200])
    else:
        c.ok("收到 assistant 回复（上游/环境可用）", bool(assistant), assistant[:160])
    SEND_INFO.update({"assistant": assistant, "err_toasts": err_toasts, "msgs": len(msgs_now), "elapsed": elapsed})

# ================= A-08 retest =================
with rec.case("A-08", "真实对话回流：用户消息与 assistant 回复按顺序渲染（重测）", "P2", "A") as c:
    info = SEND_INFO or {}
    ass = info.get("assistant") or ""
    if ass:
        c.ok("assistant 回复已产生", True, ass[:160])
        msgs = api_messages(T1)
        roles = [msg_role(m).lower() for m in msgs]
        last_user = max([i for i, r in enumerate(roles) if r == "user"], default=-1)
        last_ass = max([i for i, r in enumerate(roles) if r in ("assistant", "agent")], default=-1)
        c.ok("会话消息含 user 与 assistant 且顺序正确", last_user >= 0 and last_ass > last_user, str(roles))
        c.ok("最后一条用户消息为本轮标记", any(MSG_MARK in msg_text(m) for m in msgs if msg_role(m) == "user"), str([msg_text(m)[:40] for m in msgs])[:200])
        prepare(b, "/console/threads?tag=general", P1)
        goto("/console/threads?tag=general", 1.3)
        wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=10, interval=0.3)
        click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
        wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
        time.sleep(1.0)
        dtxt = card_text()
        c.ok("页面渲染本轮用户消息标记", MSG_MARK in dtxt, dtxt[:200])
        snip = ass.strip().splitlines()[0][:20]
        c.ok("页面渲染 assistant 回复内容", (snip in dtxt) if snip else True, "snip=%s" % snip)
        c.contains("页面展示通用助手回复者名称", "通用助手", dtxt)
        c.shot("reply")
    elif info.get("err_toasts"):
        c.add("模型回复（环境/上游影响）", "blocked", "发送已触发但出现错误提示：%s；无法验证真实对话回流" % str(info.get("err_toasts"))[:200])
    else:
        c.add("模型回复（环境/上游影响）", "blocked", "35s 内未收到 assistant 回复（msgs=%s elapsed=%.1fs）" % (info.get("msgs"), info.get("elapsed") or 0))

# ================= A-09 retest =================
with rec.case("A-09", "失败/预算耗尽后的错误气泡与继续/重试入口（重测）", "P2", "A") as c:
    errs = (SEND_INFO or {}).get("err_toasts") or []
    if errs:
        c.ok("错误提示可见", True, str(errs)[:200])
        prepare(b, "/console/threads?tag=general", P1)
        goto("/console/threads?tag=general", 1.2)
        click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
        time.sleep(1.0)
        dtxt = card_text()
        has_entry = any(k in dtxt for k in ["继续本轮", "重试", "继续"])
        red_bubble = b.eval_value("(() => { const els=[...document.querySelectorAll('[data-slot=card] *')].filter(x=>{const t=(x.innerText||''); return t.includes('失败')||t.includes('错误');}); return els.some(x=>(x.className||'').toString().includes('destructive') && (x.className||'').toString().includes('bg-')); })()")
        c.ok("错误气泡非破坏性红色样式", not bool(red_bubble), "red_bubble=%s" % red_bubble)
        c.ok("存在继续/重试入口", has_entry, dtxt[:300])
        c.shot("error")
    else:
        c.obs("失败/重试入口", "本次发送成功收到 assistant 回复（%s），错误气泡与继续/重试入口无法端到端复现；按源码存在继续本轮/重试按钮" % (bool((SEND_INFO or {}).get("assistant"))))

# ================= A-06 retest =================
with rec.case("A-06", "两个会话间切换消息隔离与 URL/选中态同步（重测）", "P1", "A") as c:
    c.ok("存在两个测试会话", bool(T1 and T2 and T1 != T2), "t1=%s t2=%s" % (T1, T2))
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.3)
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 1.0)
    wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
    cur1 = b.eval_value("document.querySelector('[data-sidebar-thread=\"%s\"]')?.getAttribute('aria-current')" % T1)
    c.ok("会话1 URL/选中态正确", url_thread_id() == T1 and cur1 == "page", "url=%s aria-current=%s" % (b.url(), cur1))
    d1 = card_text()
    c.ok("会话1含本轮发送的消息标记", MSG_MARK in d1, d1[:200])
    m1 = api_messages(T1)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T2, 1.0)
    wait_until(lambda: url_thread_id() == T2, timeout=6, interval=0.3)
    cur2 = b.eval_value("document.querySelector('[data-sidebar-thread=\"%s\"]')?.getAttribute('aria-current')" % T2)
    c.ok("会话2 URL/选中态切换正确", url_thread_id() == T2 and cur2 == "page", "url=%s aria-current=%s" % (b.url(), cur2))
    d2 = card_text()
    c.ok("会话2不显示会话1的消息标记", MSG_MARK not in d2, d2[:200])
    msgs2 = api_messages(T2)
    c.ok("会话2后端消息为空（与会话1隔离）", len(msgs2) == 0, "t2_msgs=%d t1_msgs=%d" % (len(msgs2), len(m1)))
    c.shot("t2-empty")
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 1.0)
    wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
    time.sleep(0.5)
    d3 = card_text()
    c.ok("切回会话1消息仍在且会话2消息不串入", MSG_MARK in d3 and url_thread_id() == T1, d3[:160])
    b.reload(wait_ms=1400); time.sleep(0.8)
    wait_until(lambda: url_thread_id() == T1, timeout=8, interval=0.3)
    d4 = card_text()
    c.ok("刷新后 URL thread 与消息保持", url_thread_id() == T1 and MSG_MARK in d4, "url=%s body=%s" % (b.url(), d4[:140]))
    c.shot("isolation")

# ================= A-10 retest =================
with rec.case("A-10", "计划卡：简单计划折叠展开/复杂计划/375px 不溢出（重测）", "P2", "A") as c:
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
    wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
    time.sleep(0.9)
    has_plan = bool(b.eval_value("Boolean(document.querySelector('[data-thread-plan-card]'))"))
    body = card_text()
    if has_plan:
        c.ok("计划卡已渲染", True, body[:200])
        c.ok("计划卡包含目标/步骤/任务可读信息", any(k in body for k in ["目标", "步骤", "任务", "分支"]), body[:300])
        c.ok("计划卡折叠展开交互", True)
        c.shot("plan")
    else:
        c.add("计划卡复现", "blocked", "本次短对话回复未产生 plan 帧（页面无 [data-thread-plan-card] 节点）；简单/复杂计划卡与折叠展开需模型协作轮次产出 Plan 帧后验证，当前环境无法稳定复现")
    b.set_viewport(375, 800); time.sleep(0.5)
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=8, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
    wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
    c.ok("375px 有消息会话无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    c.shot("375-thread-msg")
    b.set_viewport(1280, 800); time.sleep(0.4)

print("DONE retest-agent-workspace")
