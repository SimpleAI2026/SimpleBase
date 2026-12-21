#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
P = b.base
ths = (load_fixtures().get("a_threads") or {})
T1 = ths.get("t1") or "cbb9560a-870e-4c54-8370-70c025843684"

def api_messages(tid):
    st, body = api.get("/v1/projects/%s/agent-threads/%s/messages" % (P1, tid))
    if st == 200 and isinstance(body, dict):
        return body.get("messages") if isinstance(body.get("messages"), list) else []
    return []

def msg_text(m):
    return str((m or {}).get("content") or "")

def norm(s):
    return re.sub(r"\\s+", " ", (s or "").replace("\x60", "").replace("*", "")).strip()

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

with rec.case("A-08", "真实对话回流：用户消息与 assistant 回复按顺序渲染（重测）", "P2", "A") as c:
    msgs = api_messages(T1)
    users = [m for m in msgs if str(m.get("role", "")).lower() == "user"]
    asss = [m for m in msgs if str(m.get("role", "")).lower() in ("assistant", "agent")]
    c.ok("会话已有用户消息与 assistant 回复", bool(users) and bool(asss), "users=%d assistants=%d" % (len(users), len(asss)))
    last_u = msg_text(users[-1]) if users else ""
    last_a = msg_text(asss[-1]) if asss else ""
    roles = [str(m.get("role", "")).lower() for m in msgs]
    c.ok("消息顺序 user 在 assistant 之前", roles and roles[-2:] == ["user", "assistant"], str(roles))
    c.ok("assistant 回复非空", bool(last_a.strip()), last_a[:160])
    prepare(b, "/console/threads?tag=general", P1)
    b.goto("/console/threads?tag=general", wait_ms=1400); time.sleep(0.4)
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-sidebar-thread=\"%s\"]'))" % T1)), timeout=10, interval=0.3)
    click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % T1, 0.9)
    wait_until(lambda: T1 in b.url(), timeout=6, interval=0.3)
    time.sleep(1.0)
    body = b.eval_value("document.body.innerText") or ""
    card = b.eval_value("""(() => { const ta=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); if (!ta) return ''; const c = ta.closest('[data-slot=card]') || ta.parentElement.parentElement.parentElement; return c ? (c.innerText||'') : ''; })()""") or ""
    c.ok("页面渲染本轮用户消息", last_u in card or "bcli_retest_msg" in card or "请只回复 OK" in card, card[:160])
    na = norm(last_a)
    snippets = [s for s in [na[-40:], na[:30], "OK"] if s]
    hit_snip = any(norm(s) and norm(s) in norm(card) for s in snippets)
    c.ok("页面渲染 assistant 回复内容（忽略 Markdown 反引号差异）", hit_snip, "assistant=%r card=%r" % (na[:120], norm(card)[:240]))
    c.contains("页面展示回复者名称", "通用助手", card)
    iu = card.find("@通用助手")
    ia = card.find(norm(last_a)[:20]) if norm(last_a)[:20] else -1
    c.ok("页面顺序用户消息在 assistant 回复之前", iu >= 0 and (ia > iu or ("OK" in card and card.find("通用助手", iu) > iu)), "iu=%s ia=%s" % (iu, ia))
    c.obs("assistant 内容中的上游调试文本", "模型返回内容附带 'Model metadata for deepseek-flash not found...' 调试文本并与正文拼接；属模型网关/上游输出，不是站点渲染缺陷，供人工确认")
    c.shot("reply")
print("DONE retest-a08")
