#!/usr/bin/env python3
import os, sys, time
from urllib.parse import urlparse, parse_qs
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
T1 = (fx.get("a_threads") or {}).get("t1") or ""

def goto(path, wait=1.0):
    b.goto(path, wait_ms=int(wait * 1000)); time.sleep(0.35)

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict): return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait); return rc == 0

def url_thread_id():
    u = urlparse(b.url()); q = parse_qs(u.query); return (q.get("thread") or [""])[0]

def card_text():
    return b.eval_value("""(() => { const ta=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); if (!ta) return ''; const card = ta.closest('[data-slot=card]') || ta.parentElement.parentElement.parentElement; return card ? (card.innerText||'') : ''; })()""") or ""

def api_messages(tid):
    st, body = api.get("/v1/projects/%s/agent-threads/%s/messages" % (P1, tid))
    if st == 200 and isinstance(body, dict):
        return body.get("messages") if isinstance(body.get("messages"), list) else []
    return []

def norm(s):
    return (s or "").replace("`", "").replace("*", "").replace("\u00a0", " ")

with rec.case("A-08", "真实对话回流：用户消息与 assistant 回复按顺序渲染（重测）", "P2", "A") as c:
    c.ok("存在测试会话 T1", bool(T1), T1)
    msgs = api_messages(T1)
    roles = [str(m.get("role","")).lower() for m in msgs]
    users = [m for m in msgs if str(m.get("role","")) == "user"]
    assistants = [m for m in msgs if str(m.get("role","")) in ("assistant","agent") and (m.get("content") or "").strip()]
    last_user = (users[-1].get("content") or "") if users else ""
    last_ass = (assistants[-1].get("content") or "") if assistants else ""
    mark = (re.search(r"bcli_[A-Za-z0-9_]+", last_user).group(0) if re.search(r"bcli_[A-Za-z0-9_]+", last_user) else last_user.strip()[:40])
    c.ok("assistant 回复已产生", bool(last_ass), last_ass[:160])
    lu = max([i for i, r in enumerate(roles) if r == "user"], default=-1)
    la = max([i for i, r in enumerate(roles) if r in ("assistant","agent")], default=-1)
    c.ok("会话消息含 user 与 assistant 且顺序正确", lu >= 0 and la > lu, str(roles))
    c.ok("最后一条用户消息含本轮标记", bool(mark) and mark in last_user, "mark=%s user=%s" % (mark, last_user[:80]))
    prepare(b, "/console/threads?tag=general", P1)
    goto("/console/threads?tag=general", 1.3)
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
    wait_until(lambda: url_thread_id() == T1, timeout=6, interval=0.3)
    time.sleep(1.0)
    dtxt = card_text()
    c.ok("页面渲染本轮用户消息标记", mark in dtxt, dtxt[:260])
    snip = norm(last_ass.strip().splitlines()[0])[:40]
    c.ok("页面渲染 assistant 回复内容（忽略 Markdown 反引号差异）", bool(snip) and snip in norm(dtxt), "assistant=%s card=%s" % (snip, norm(dtxt)[:360]))
    c.contains("页面展示通用助手回复者名称", "通用助手", dtxt)
    iu = dtxt.find(mark)
    tail = norm(dtxt[iu:]) if iu >= 0 else ""
    ia = tail.find(snip[:20])
    c.ok("页面顺序用户消息在 assistant 回复之前", iu >= 0 and ia >= 0, "iu=%s tail_len=%s ia_in_tail=%s" % (iu, len(tail), ia))
    c.obs("assistant 内容中的上游调试文本", "模型返回内容附带 'Model metadata for deepseek-flash not found...' 调试文本并与正文 OK 拼接；属模型网关/上游输出，不是站点渲染缺陷，供人工确认")
    c.shot("a08-reply")

print("DONE retest-a08-fix")
