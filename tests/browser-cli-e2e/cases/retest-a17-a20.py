#!/usr/bin/env python3
import os, sys, re, time, json
from urllib.parse import urlparse, parse_qs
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

# ================= A-17 retest =================
MCP_NAME = "bcli_mcp2_%d" % TS
MCP_ID = ""
try:
    with rec.case("A-17", "MCP 页签：内置服务清单/启停/复制/配置/测试与自定义 MCP 增删（重测）", "P1", "A") as c:
        prepare(b, "/console/agents?tab=mcp", P1)
        goto("/console/agents?tab=mcp", 1.4)
        wait_until(lambda: "内置 MCP" in txt() and "simplebase" in txt(), timeout=10, interval=0.3)
        c.contains("内置 MCP 说明", "由当前项目 API 封装", txt())
        btxt = b.eval_value("(() => { const rs=[...document.querySelectorAll('tbody tr')].filter(r=>r.getBoundingClientRect().width>0); const r=rs.find(x=>(x.innerText||'').includes('simplebase')); return r ? r.innerText : ''; })()") or ""
        c.contains("内置 simplebase 端点展示", "http://localhost:8080/v1/projects/%s/mcp" % P1, btxt)
        c.contains("内置服务标记", "内置", btxt)
        c.ok("展开内置工具清单", click_expr("(() => { const rs=[...document.querySelectorAll('tbody tr')].filter(r=>r.getBoundingClientRect().width>0); const row=rs.find(x=>(x.innerText||'').includes('simplebase')); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>/^\\d+$/.test((x.innerText||'').trim())); })()", 0.7))
        exp = txt()
        c.ok("工具清单展示只读/破坏性标记", ("list_databases" in exp) and ("只读" in exp) and ("破坏性" in exp), "")
        clear_toasts(b)
        c.ok("点击内置服务测试", click_expr("(() => { const rs=[...document.querySelectorAll('tbody tr')].filter(r=>r.getBoundingClientRect().width>0); const row=rs.find(x=>(x.innerText||'').includes('simplebase')); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='测试'); })()", 0.6))
        c.ok("内置测试连接成功并返回工具数", wait_until(lambda: any("连接成功，发现" in t for t in toasts(b)), timeout=15, interval=0.3), str(toasts(b)))
        clear_toasts(b)
        c.ok("点击复制内置端点", click_expr("(() => { const rs=[...document.querySelectorAll('tbody tr')].filter(r=>r.getBoundingClientRect().width>0); const row=rs.find(x=>(x.innerText||'').includes('simplebase')); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>x.getAttribute('aria-label')==='复制端点'); })()", 0.7))
        c.ok("复制端点有成功提示", wait_until(lambda: any("已复制" in t for t in toasts(b)), timeout=5, interval=0.25), str(toasts(b)))
        c.ok("打开展示接入配置弹窗", click_expr("(() => { const rs=[...document.querySelectorAll('tbody tr')].filter(r=>r.getBoundingClientRect().width>0); const row=rs.find(x=>(x.innerText||'').includes('simplebase')); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='接入配置'); })()", 0.6) and dialog_open(b) and "接入配置" in dialog_title(b), dialog_title(b))
        c.ok("接入配置片段内容完整", ("mcpServers" in dialog_text(b)) and ("simplebase" in dialog_text(b)) and ("SIMPLEBASE_API_KEY" in dialog_text(b)), dialog_text(b)[:200])
        b.press("Escape"); time.sleep(0.4)
        c.ok("打开新增 Server 弹窗", click_btn("新增 Server", True, 0.7) and dialog_open(b) and "新增 MCP Server" in dialog_title(b), dialog_title(b))
        c.ok("空表单保存被拒绝并提示必填", dialog_click("保存", 0.6) and wait_toast(b, "名称与端点 URL 必填", 5), str(toasts(b)))
        c.ok("校验失败弹窗保持打开", dialog_open(b))
        b.fill_sel("#mcp-name", MCP_NAME)
        b.fill_sel("#mcp-url", "https://example.invalid/mcp")
        b.fill_sel("#mcp-token", "bcli-token-%d" % TS)
        b.fill_sel("#mcp-timeout", "5"); time.sleep(0.4)
        clear_toasts(b)
        c.ok("填写合法字段后保存", dialog_click("保存", 0.8))
        c.ok("新增 MCP 成功 toast", wait_toast(b, "MCP Server 已保存", 8), str(toasts(b)))
        c.ok("保存后弹窗关闭", wait_until(lambda: not dialog_open(b), timeout=6, interval=0.2))
        wait_until(lambda: MCP_NAME in txt(), timeout=8, interval=0.3)
        c.contains("列表展示新增 MCP 行", MCP_NAME, txt())
        stm3, mb3 = api.get("/v1/projects/%s/mcp/servers" % P1)
        srvs = mb3.get("servers") if stm3 == 200 and isinstance(mb3, dict) else []
        rec_mcp = next((x for x in (srvs or []) if x.get("name") == MCP_NAME), {})
        MCP_ID = rec_mcp.get("id") or ""
        c.ok("后端保存 MCP 配置（timeout/credential/enabled）", bool(rec_mcp) and rec_mcp.get("timeout_s") == 5 and rec_mcp.get("has_credential") is True and rec_mcp.get("enabled") is True, str(rec_mcp)[:240])
        c.shot("mcp-custom")
        row_expr = "[...document.querySelectorAll('tr')].filter(r => r.getBoundingClientRect().width > 0 && (r.innerText||'').includes(%s)).sort((a,b)=>(a.innerText||'').length-(b.innerText||'').length)[0]" % json.dumps(MCP_NAME)
        b.clear_console()
        clear_toasts(b)
        ok_find, fout, ferr = b.find_row(MCP_NAME, button="测试", timeout_ms=4000)
        if not ok_find:
            click_expr("(() => { const row=(" + row_expr + "); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='测试'); })()", 0.8)
        c.ok("点击自定义 MCP 测试", bool(ok_find), "find_row ok=%s out=%s err=%s" % (ok_find, fout[:120], ferr[:120]))
        got_fb = wait_until(lambda: bool(toasts(b)), timeout=10, interval=0.3)
        tfs = toasts(b)
        c.ok("自定义 MCP 测试点击有反馈", bool(got_fb), str(tfs))
        if any("mcp is not enabled" in t for t in tfs):
            c.add("自定义 MCP 连通性测试（环境限制）", "blocked", "后端返回 503「mcp is not enabled」：当前后端进程未启用 MCP 运行时（mcp_handler.Test 中 testConnect==nil），无法完成真实连通性测试；且前端直接透出英文内部错误而非「连接失败」稳定分类提示，建议部署启用 MCP 或前端归一化")
        elif any("连接失败" in t for t in tfs):
            c.ok("不可达端点返回连接失败提示", True, str(tfs))
        elif any("连接成功，发现" in t for t in tfs):
            c.ok("自定义 MCP 测试连接成功返回工具数", True, str(tfs))
        csw = "(() => { const row=(" + row_expr + "); if(!row) return null; return row.querySelector('button[role=switch]'); })()"
        clear_toasts(b)
        c.ok("停用自定义 MCP 开关", click_expr(csw, 0.8))
        wait_toast(b, "MCP Server 已保存", 5)
        stm4, mb4 = api.get("/v1/projects/%s/mcp/servers" % P1)
        rm4 = next((x for x in ((mb4 or {}).get("servers") or []) if x.get("name") == MCP_NAME), {}) if isinstance(mb4, dict) else {}
        c.eq("后端自定义 MCP 已停用", False, rm4.get("enabled"))
        c.ok("重新启用自定义 MCP 开关", click_expr(csw, 0.8))
        wait_toast(b, "MCP Server 已保存", 5)
        stm5, mb5 = api.get("/v1/projects/%s/mcp/servers" % P1)
        rm5 = next((x for x in ((mb5 or {}).get("servers") or []) if x.get("name") == MCP_NAME), {}) if isinstance(mb5, dict) else {}
        c.eq("后端自定义 MCP 已恢复启用", True, rm5.get("enabled"))
        c.ok("点击自定义 MCP 删除", click_expr("(() => { const row=(" + row_expr + "); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='删除'); })()", 0.7))
        c.ok("出现删除确认弹窗", dialog_open(b) and ("删除 MCP Server" in dialog_text(b)) and (MCP_NAME in dialog_text(b)), dialog_text(b)[:140])
        c.ok("确认删除", dialog_click("确定", 0.8))
        c.ok("删除成功 toast", wait_toast(b, "MCP Server 已删除", 8), str(toasts(b)))
        wait_until(lambda: not b.eval_value("Boolean(" + row_expr + ")"), timeout=8, interval=0.3)
        c.ok("列表移除已删 MCP 行", not b.eval_value("Boolean(" + row_expr + ")"))
        stm6, mb6 = api.get("/v1/projects/%s/mcp/servers" % P1)
        c.ok("后端已删除自定义 MCP", not any(x.get("name") == MCP_NAME for x in (((mb6 or {}).get("servers") or []) if isinstance(mb6, dict) else [])))
        c.shot("mcp-after-delete")
finally:
    try:
        stm, mb = api.get("/v1/projects/%s/mcp/servers" % P1)
        for srv in ((mb.get("servers") or []) if isinstance(mb, dict) else []):
            if (srv.get("name") or "").startswith(MCP_NAME):
                api.delete("/v1/projects/%s/mcp/servers/%s" % (P1, srv.get("id")))
    except Exception:
        pass

# ================= A-20 retest =================
with rec.case("A-20", "375px 云助手工作台：导航收起/展开/输入框在视口内/不横向溢出（重测）", "P1", "A") as c:
    prepare(b, "/console/threads?tag=general", P1, viewport=(375, 800))
    goto("/console/threads?tag=general", 1.4)
    wait_until(lambda: len(b.eval_json("[...document.querySelectorAll('[data-sidebar-group]')].filter(g=>g.getBoundingClientRect().width>0).map(g=>1)") or []) >= 4 or bool(b.eval_value("Boolean(document.querySelector('[data-nav-expand]'))")), timeout=10, interval=0.3)
    ths = (load_fixtures().get("a_threads") or {})
    t1 = ths.get("t1") or ""
    c.ok("存在测试会话用于移动端选中", bool(t1), str(ths))
    c.ok("375px 工作台无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    collapsed = bool(b.eval_value("Boolean(document.querySelector('[data-nav-expand]'))"))
    c.obs("375px 初始导航状态", "窄屏打开 /console/threads?tag=general 时会自动选中分区内会话，导航默认收起为摘要条（data-nav-expand 可见），符合移动端收起设计")
    if collapsed:
        c.ok("点击摘要条展开导航", click_expr("document.querySelector('[data-nav-expand]')", 0.8))
    c.ok("375px 侧栏导航可见", bool(b.eval_value("(() => { const s=document.querySelector('[data-agent-workspace-sidebar]'); if(!s) return false; const r=s.getBoundingClientRect(); return r.width>0 && r.height>0; })()")))
    c.ok("375px 导航展开无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s" % b.eval_value("document.documentElement.scrollWidth"))
    c.shot("375-nav-open")
    c.ok("点击会话切换", click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 1.0) and wait_until(lambda: t1 in b.url(), timeout=6, interval=0.3), b.url())
    c.ok("375px 选会话后导航收起为摘要条", bool(b.eval_value("Boolean(document.querySelector('[data-nav-expand]'))")) and not bool(b.eval_value("(() => { const s=document.querySelector('[data-agent-workspace-sidebar]'); if(!s) return false; const r=s.getBoundingClientRect(); return r.width>0 && r.height>0; })()")))
    c.ok("375px 收起后无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    pos = b.eval_value("""(() => {
      const vis = el => { if(!el) return null; const r=el.getBoundingClientRect(); return {l:r.left, t:r.top, r:r.right, b:r.bottom, w:r.width, h:r.height, vw:window.innerWidth, vh:window.innerHeight}; };
      const ta=[...document.querySelectorAll('textarea')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0 && r.height>0;});
      const sb=document.querySelector('button[aria-label="发送"]');
      return {ta: vis(ta), sb: vis(sb)};
    })()""") or {}
    ta, sb = pos.get("ta") or {}, pos.get("sb") or {}
    c.ok("375px 输入框在视口内且可见", bool(ta) and ta.get("w", 0) > 0 and ta.get("l", -1) >= -1 and ta.get("r", 999) <= ta.get("vw", 375) + 1 and ta.get("t", -1) >= -1 and ta.get("b", 9999) <= ta.get("vh", 800) + 1, str(ta))
    c.ok("375px 发送按钮在视口内", bool(sb) and sb.get("w", 0) > 0 and sb.get("r", 999) <= sb.get("vw", 375) + 1 and sb.get("b", 9999) <= sb.get("vh", 800) + 1, str(sb))
    c.ok("ready 无提示条挤出输入框", "运行引擎不可用" not in txt() and "暂时无法确认" not in txt(), "")
    c.shot("375-thread")
    c.ok("点击摘要条展开导航", click_expr("document.querySelector('[data-nav-expand]')", 0.8))
    c.ok("375px 展开后侧栏重新可见且不溢出", bool(b.eval_value("(() => { const s=document.querySelector('[data-agent-workspace-sidebar]'); if(!s) return false; const r=s.getBoundingClientRect(); return r.width>0 && r.height>0; })()")) and no_horizontal_overflow(b), "scrollWidth=%s" % b.eval_value("document.documentElement.scrollWidth"))
    c.shot("375-nav-expanded")
    b.set_viewport(1280, 800); time.sleep(0.4)

print("DONE retest-a17-a20")
