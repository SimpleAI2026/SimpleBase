#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base

def goto(path, wait=1.2):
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
    return click_expr(visible_btn_expr(text, exact), wait)

def dialog_click(label, wait=0.45):
    return click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); })()" % json.dumps(label), wait)

def open_near_combobox_expr(label):
    return "(() => { const sp=[...document.querySelectorAll('span,label,div')].filter(x=>(x.innerText||'').trim()===%s).find(x=>{const f=x.parentElement; return f&&f.querySelector('[role=combobox]');}); if(!sp) return null; const cb=sp.parentElement.querySelector('[role=combobox]'); const r=cb&&cb.getBoundingClientRect(); if(!cb||r.width<=0) return null; return cb; })()" % json.dumps(label)

def el_value(sel):
    return b.eval_value("(() => { const e=document.querySelector(%s); return e ? e.value : null; })()" % json.dumps(sel))

def get_settings():
    st, body = api.get("/v1/projects/%s/llm/settings" % P1)
    return body if st == 200 and isinstance(body, dict) else {}

def put_settings(orig):
    payload = {"default_provider": orig.get("default_provider", ""), "default_model": orig.get("default_model", ""), "api_key": "", "base_url": orig.get("base_url", ""), "temperature": orig.get("temperature", 0.7), "max_tokens": orig.get("max_tokens", 1024)}
    return api.put("/v1/projects/%s/llm/settings" % P1, payload)

# ================= A-11 retest =================
with rec.case("A-11", "助手页签：卡片渲染/运行与设置入口/新建助手入口（重测）", "P1", "A") as c:
    prepare(b, "/console/agents", P1)
    goto("/console/agents", 1.3)
    wait_until(lambda: bool(b.eval_value("document.querySelectorAll('[data-agent-id]').length >= 6")), timeout=12, interval=0.3)
    cards = b.eval_json("[...document.querySelectorAll('[data-agent-id]')].filter(x=>x.getBoundingClientRect().width>0).map(x=>({id:x.getAttribute('data-agent-id'), text:(x.innerText||'').replace(/\\s+/g,' ').trim(), run:Boolean(x.querySelector('[data-agent-run]')), set:Boolean(x.querySelector('[data-agent-settings]'))}))") or []
    c.ok("助手卡片列表加载", len(cards) >= 6, "count=%d" % len(cards))
    first = next((x for x in cards if "通用助手" in x["text"]), cards[0] if cards else None)
    c.ok("卡片展示名称/标签/描述", bool(first) and all(k in first["text"] for k in ["通用助手", "自主", "codex-acp", "跨数据库"]), str(first)[:260] if first else "")
    c.ok("卡片提供运行与设置按钮", bool(first and first["run"] and first["set"]))
    c.shot("fleet-cards")
    aid = first["id"]
    c.ok("点击卡片设置打开配置助手弹窗", click_expr("document.querySelector('[data-agent-id=\"%s\"] [data-agent-settings]')" % aid, 0.8) and dialog_open(b) and "配置助手" in dialog_title(b), dialog_title(b))
    time.sleep(0.5)
    c.eq("配置弹窗第1步预填助手名称", "通用助手", str(el_value("#sb-builder-name")))
    c.ok("第1步身份含模块与身份模式字段", bool(b.eval_value("Boolean(document.querySelector('#sb-builder-module') && document.querySelector('#sb-builder-identity'))")))
    c.ok("下一步进入第2步", click_btn("下一步", True, 0.7))
    c.ok("第2步含模型与系统提示词字段", bool(b.eval_value("Boolean(document.querySelector('#sb-builder-model') && document.querySelector('#sb-builder-instruction'))")))
    c.ok("下一步进入第3步（工具与 MCP）", click_btn("下一步", True, 0.7) and ("MCP" in dialog_text(b) or "工具" in dialog_text(b)), dialog_text(b)[:160])
    c.ok("下一步进入第4步（护栏与并发）", click_btn("下一步", True, 0.7) and len(dialog_text(b)) > 10)
    c.ok("下一步进入第5步确认", click_btn("下一步", True, 0.7) and ("通用助手" in dialog_text(b) and ("确认" in dialog_text(b) or "创建" in dialog_text(b) or "保存" in dialog_text(b))), dialog_text(b)[:200])
    c.shot("configure-step5")
    c.ok("取消关闭配置弹窗", dialog_click("取消", 0.5) and wait_until(lambda: not dialog_open(b), timeout=5, interval=0.2))
    c.ok("打开新建助手弹窗", click_expr("document.querySelector('[data-fleet-create]')", 0.7) and dialog_open(b) and "新建助手" in dialog_title(b), dialog_title(b))
    c.eq("新建助手名称为空时下一步禁用", True, b.eval_value("(() => { const x=document.querySelector('[data-builder-next]'); return x ? x.disabled : null; })()"))
    b.fill_sel("#sb-builder-name", "bcli_agent_%d" % TS); time.sleep(0.4)
    c.eq("仅填名称未选模块时下一步仍禁用", True, b.eval_value("(() => { const x=document.querySelector('[data-builder-next]'); return x ? x.disabled : null; })()"))
    c.ok("选择能力模块 通用助手", choose_option(b, "#sb-builder-module", "通用助手", exact=True))
    time.sleep(0.4)
    c.ok("填写名称并选择模块后下一步可用", bool(b.eval_value("(() => { const x=document.querySelector('[data-builder-next]'); return Boolean(x && !x.disabled); })()")))
    c.shot("create-agent")
    c.ok("取消新建弹窗关闭", click_btn("取消", True, 0.5) and wait_until(lambda: not dialog_open(b), timeout=5, interval=0.2))
    st_a, ag = api.get("/v1/projects/%s/agents" % P1)
    c.ok("取消新建不落库", not any((a or {}).get("name") == ("bcli_agent_%d" % TS) for a in ((ag or {}).get("agents") or [])))
    c.ok("点击卡片运行打开一键运行弹窗", click_expr("document.querySelector('[data-agent-id=\"%s\"] [data-agent-run]')" % aid, 0.7) and dialog_open(b) and "一键运行" in dialog_title(b), dialog_title(b))
    c.ok("空指令点击开始运行提示必填", dialog_click("开始运行", 0.6) and "请先输入指令" in dialog_text(b), dialog_text(b)[:160])
    c.ok("关闭运行弹窗", dialog_click("取消", 0.5) and wait_until(lambda: not dialog_open(b), timeout=5, interval=0.2))

# ================= A-16 retest =================
ORIG = get_settings()
try:
    with rec.case("A-16", "模型页签：供应商/Key/BaseURL/模型建议/温度/MaxTokens/保存与恢复（重测）", "P1", "A") as c:
        prepare(b, "/console/agents?tab=models", P1)
        goto("/console/agents?tab=models", 1.4)
        wait_until(lambda: "Temperature" in txt() and "Max Tokens" in txt(), timeout=10, interval=0.3)
        c.eq("Base URL 初始与后端一致", str(ORIG.get("base_url") or ""), str(el_value("#model-base-url")))
        c.eq("Max Tokens 初始与后端一致", str(ORIG.get("max_tokens")), str(el_value("#max-tokens")))
        c.contains("温度标签展示初始值", "Temperature %s" % ORIG.get("temperature"), txt())
        c.ok("选择默认供应商 OpenAI", choose_option(b, lambda: click_expr(open_near_combobox_expr("默认供应商"), 0.35), "OpenAI", exact=True))
        time.sleep(1.0)
        c.eq("切换供应商已持久化到后端", "openai", get_settings().get("default_provider"))
        pt = b.eval_value("(() => { const el=document.querySelector('input[placeholder=\"如 gpt-4o-mini\"]'); if(!el) return null; el.scrollIntoView({block:'center'}); const r=el.getBoundingClientRect(); return {x:r.left+r.width/2,y:r.top+r.height/2}; })()")
        if isinstance(pt, dict):
            b.run(["click", "--at", str(int(pt["x"])), str(int(pt["y"]))]); time.sleep(0.4)
        b.press("ArrowDown"); time.sleep(0.6)
        opts = b.eval_json("[...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())") or []
        c.ok("模型建议列表包含 gpt-4o-mini/gpt-4o", any("gpt-4o-mini" in o for o in opts) and any("gpt-4o" in o for o in opts), str(opts)[:240])
        pick = click_expr("([...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').trim()==='gpt-4o-mini'))", 0.8)
        time.sleep(0.8)
        s2 = get_settings()
        if s2.get("default_model") != "gpt-4o-mini":
            if isinstance(pt, dict):
                b.run(["click", "--at", str(int(pt["x"])), str(int(pt["y"]))]); time.sleep(0.3)
            b.press("ArrowDown"); time.sleep(0.4); b.press("Enter"); time.sleep(0.8)
            s2 = get_settings()
        c.eq("选择建议模型后已保存", "gpt-4o-mini", s2.get("default_model"))
        b.fill_sel("#model-base-url", "https://api.openai.com/v1"); time.sleep(0.9)
        c.eq("Base URL 修改后自动保存", "https://api.openai.com/v1", get_settings().get("base_url"))
        b.fill_sel("#max-tokens", "0"); time.sleep(0.9)
        c.eq("Max Tokens 输入 0 钳制到下限 1", 1, get_settings().get("max_tokens"))
        c.eq("Max Tokens 输入框回显钳制值 1", "1", str(el_value("#max-tokens")))
        c.obs("Max Tokens 越界值钳制与回填", "输入 0 后前端按 [1,128000] 钳制为 1 并立即回填输入框（服务端 max_tokens=1）；原有暂显越界值问题已在新版 UI 修复")
        b.fill_sel("#max-tokens", "2048"); time.sleep(0.9)
        c.eq("Max Tokens 修改为 2048 并保存", 2048, get_settings().get("max_tokens"))
        c.ok("温度滑杆渲染", bool(b.eval_value("Boolean(document.querySelector('[role=slider]'))")))
        click_expr("document.querySelector('[role=slider]')", 0.3)
        b.press("ArrowRight"); time.sleep(0.9)
        v_up = str(b.eval_value("document.querySelector('[role=slider]')?.getAttribute('aria-valuenow')"))
        s5 = get_settings()
        c.ok("温度滑杆可调并持久化", v_up != str(ORIG.get("temperature")) and abs(float(s5.get("temperature") or 0) - float(v_up or 0)) < 0.001, "before=%s after=%s api=%s" % (ORIG.get("temperature"), v_up, s5.get("temperature")))
        b.press("ArrowLeft"); time.sleep(0.9)
        c.ok("温度滑杆可恢复原值", abs(float(get_settings().get("temperature") or 0) - float(ORIG.get("temperature") or 0.7)) < 0.001)
        clear_toasts(b)
        c.ok("点击保存按钮", click_btn("保存", True, 0.8))
        c.ok("保存成功 toast", wait_toast(b, "已保存到服务端", 8), str(toasts(b)))
        time.sleep(0.4)
        b.reload(wait_ms=1400); time.sleep(0.8)
        wait_until(lambda: "Temperature" in txt(), timeout=8, interval=0.3)
        c.eq("刷新后 Max Tokens 保持测试值 2048", "2048", str(el_value("#max-tokens")))
        c.eq("刷新后 Base URL 保持测试值", "https://api.openai.com/v1", str(el_value("#model-base-url")))
        c.eq("刷新后默认模型保持测试值", "gpt-4o-mini", str(el_value('input[placeholder="如 gpt-4o-mini"]')))
        prov_txt = str(b.eval_value("(() => { const cb=(" + open_near_combobox_expr("默认供应商") + "); return cb ? (cb.innerText||'') : ''; })()"))
        c.ok("刷新后供应商仍为 OpenAI", "OpenAI" in prov_txt, prov_txt[:120])
        c.shot("models-persisted")
finally:
    put_settings(ORIG)
    time.sleep(0.5)
    restored = get_settings()
    prepare(b, "/console/agents?tab=models", P1)
    goto("/console/agents?tab=models", 1.2)
    wait_until(lambda: "Temperature" in txt(), timeout=8, interval=0.3)
    print("[A-16] restored settings:", json.dumps(restored, ensure_ascii=False)[:200], flush=True)

print("DONE retest-a11-a16")
