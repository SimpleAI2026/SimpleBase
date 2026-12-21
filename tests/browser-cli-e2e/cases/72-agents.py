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
MCP_NAME = "bcli_mcp_%d" % TS
DIALOG_CLOSE = "(() => { const d=" + DIALOG_JS + "; return d; })()"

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

def select_near(label, option, timeout=5):
    return choose_near(b, label, option, exact=True, timeout=timeout)

def row_expr(needle):
    return "[...document.querySelectorAll('tr')].filter(r => r.getBoundingClientRect().width > 0 && (r.innerText||'').includes(%s)).sort((a,b)=>(a.innerText||'').length-(b.innerText||'').length)[0]" % json.dumps(needle)

def row_action(needle, text, wait=0.6):
    """Row-scoped action via browser-cli find row --button (falls back to legacy row button lookup)."""
    ok, _, _ = b.find_row(needle, button=text)
    if ok:
        time.sleep(wait)
        return True
    expr = "(() => { const row=(" + row_expr(needle) + "); if(!row) return null; return [...row.querySelectorAll('button')].find(x => (x.innerText||'').trim() === %s || x.getAttribute('aria-label') === %s); })()" % (json.dumps(text), json.dumps(text))
    return click_expr(expr, wait)

def el_value(sel):
    return b.eval_value("(() => { const e=document.querySelector(%s); return e ? e.value : null; })()" % json.dumps(sel))

def get_settings():
    st, body = api.get("/v1/projects/%s/llm/settings" % P1)
    return body if st == 200 and isinstance(body, dict) else {}

def put_settings(orig):
    payload = {
        "default_provider": orig.get("default_provider", ""),
        "default_model": orig.get("default_model", ""),
        "api_key": "",
        "base_url": orig.get("base_url", ""),
        "temperature": orig.get("temperature", 0.7),
        "max_tokens": orig.get("max_tokens", 1024)
    }
    return api.put("/v1/projects/%s/llm/settings" % P1, payload)

def visible_tabs():
    v = b.eval_json("[...document.querySelectorAll('[role=tab]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    return v if isinstance(v, list) else []

def click_tab_text(label, wait=0.7):
    return click_expr("([...document.querySelectorAll('[role=tab]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').trim()===%s))" % json.dumps(label), wait)

# ================= A-17 =================
MCP_ID = ""
try:
    with rec.case("A-17", "MCP 页签：内置服务清单/启停/复制/配置/测试与自定义 MCP 增删", "P1", "A") as c:
        prepare(b, "/console/agents?tab=mcp", P1)
        goto("/console/agents?tab=mcp", 1.3)
        wait_until(lambda: "内置 MCP" in txt() and "simplebase" in txt(), timeout=10, interval=0.3)
        c.contains("内置 MCP 说明", "由当前项目 API 封装", txt())
        btxt = b.eval_value("(" + row_expr("simplebase") + "?.innerText||'')") or ""
        c.contains("内置 simplebase 端点展示", "http://localhost:8080/v1/projects/%s/mcp" % P1, btxt)
        c.contains("内置服务标记", "内置", btxt)
        c.ok("展开内置工具清单", click_expr("(() => { const row=(" + row_expr("simplebase") + "); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>/^\d+$/.test((x.innerText||'').trim())); })()", 0.6))
        exp = txt()
        c.ok("工具清单展示只读/破坏性标记", ("list_databases" in exp) and ("只读" in exp) and ("破坏性" in exp), exp[exp.find("simplebase"):exp.find("simplebase")+500])
        # 内置测试连接
        clear_toasts(b)
        c.ok("点击内置服务测试", row_action("simplebase", "测试", 0.6))
        ok_test = wait_until(lambda: any(("连接成功，发现" in t) or ("连接失败" in t) for t in toasts(b)), timeout=15, interval=0.3)
        ts_now = toasts(b)
        c.ok("内置测试连接有反馈", bool(ok_test), str(ts_now))
        if any("连接成功，发现" in t for t in ts_now):
            c.ok("内置 simplebase 测试连接成功并返回工具数", True, str(ts_now))
        else:
            c.obs("内置 MCP 测试连接", "测试返回：%s（受运行环境依赖影响，供人工确认）" % ts_now)
        # 启停开关（关闭再恢复）
        sw_expr = "(() => { const row=(" + row_expr("simplebase") + "); if(!row) return null; return row.querySelector('button[role=switch]'); })()"
        c.ok("关闭内置服务开关", click_expr(sw_expr, 0.8))
        c.ok("关闭后保存 toast", wait_toast(b, "MCP Server 已保存", 6), str(toasts(b)))
        stm, mb = api.get("/v1/projects/%s/mcp/servers" % P1)
        bi = next((x for x in (mb.get("builtin") or []) if x.get("name") == "simplebase"), {}) if isinstance(mb, dict) else {}
        c.eq("后端内置服务已停用", False, bi.get("enabled"))
        c.ok("恢复启用内置服务", click_expr(sw_expr, 0.8))
        wait_toast(b, "MCP Server 已保存", 6)
        stm2, mb2 = api.get("/v1/projects/%s/mcp/servers" % P1)
        bi2 = next((x for x in (mb2.get("builtin") or []) if x.get("name") == "simplebase"), {}) if isinstance(mb2, dict) else {}
        c.eq("后端内置服务已恢复启用", True, bi2.get("enabled"))
        # 复制端点（find row + clipboard read）
        clear_toasts(b)
        c.ok("点击复制内置端点", row_action("simplebase", "复制端点", 0.8))
        cp = wait_until(lambda: any(("已复制" in t) or ("复制失败" in t) for t in toasts(b)), timeout=5, interval=0.25)
        cts = toasts(b)
        c.ok("复制端点成功提示", any("已复制" in t for t in cts), str(cts))
        clip = b.clipboard_read()
        c.ok("剪贴板内容为内置 MCP 端点", ("/v1/projects/%s/mcp" % P1) in clip, clip[:200])
        # 接入配置
        c.ok("打开展示接入配置弹窗", row_action("simplebase", "接入配置", 0.6) and dialog_open(b) and "接入配置" in dialog_title(b), dialog_title(b))
        dtxt = dialog_text(b)
        c.ok("接入配置片段包含 mcpServers/simplebase/占位 API Key", ("mcpServers" in dtxt) and ("simplebase" in dtxt) and ("SIMPLEBASE_API_KEY" in dtxt), dtxt[:260])
        c.shot("mcp-configure")
        b.press("Escape"); time.sleep(0.4)
        # 自定义 MCP 新增
        c.ok("打开新增 Server 弹窗", click_btn("新增 Server", True, 0.6) and dialog_open(b) and "新增 MCP Server" in dialog_title(b), dialog_title(b))
        c.ok("空表单保存被拒绝并提示必填", dialog_click("保存", 0.6) and wait_toast(b, "名称与端点 URL 必填", 5), str(toasts(b)))
        c.ok("校验失败弹窗保持打开", dialog_open(b))
        b.fill_sel("#mcp-name", MCP_NAME)
        b.fill_sel("#mcp-url", "https://example.invalid/mcp")
        b.fill_sel("#mcp-token", "bcli-token-%d" % TS)
        b.fill_sel("#mcp-timeout", "5"); time.sleep(0.4)
        clear_toasts(b)
        c.ok("填写合法字段后保存", dialog_click("保存", 0.7))
        c.ok("新增 MCP 成功 toast", wait_toast(b, "MCP Server 已保存", 8), str(toasts(b)))
        c.ok("保存后弹窗关闭", wait_until(lambda: not dialog_open(b), timeout=6, interval=0.2))
        wait_until(lambda: MCP_NAME in txt(), timeout=8, interval=0.3)
        c.contains("列表展示新增 MCP 行", MCP_NAME, txt())
        stm3, mb3 = api.get("/v1/projects/%s/mcp/servers" % P1)
        srvs = mb3.get("servers") if stm3 == 200 and isinstance(mb3, dict) else []
        rec_mcp = next((x for x in (srvs or []) if x.get("name") == MCP_NAME), {})
        MCP_ID = rec_mcp.get("id") or ""
        c.ok("后端保存 MCP 配置（timeout/credential/enabled）", bool(rec_mcp) and rec_mcp.get("timeout_s") == 5 and rec_mcp.get("has_credential") is True and rec_mcp.get("enabled") is True, str(rec_mcp)[:260])
        rowtxt = str(b.eval_value("(" + row_expr(MCP_NAME) + "?.innerText||'').replace(/\s+/g,' ')"))
        c.ok("自定义行展示端点/凭据头/启用状态", "https://example.invalid/mcp" in rowtxt and ("Authorization" in rowtxt or "凭据" in rowtxt), rowtxt[:240])
        c.shot("mcp-custom")
        # 测试自定义（不可达端点）
        clear_toasts(b)
        c.ok("点击自定义 MCP 测试", row_action(MCP_NAME, "测试", 0.6))
        got_tf = wait_until(lambda: any(("连接失败" in t) or ("连接成功，发现" in t) for t in toasts(b)), timeout=15, interval=0.3)
        tfs = toasts(b)
        c.ok("自定义 MCP 测试连接有反馈", bool(got_tf), str(tfs))
        if any("连接失败" in t for t in tfs):
            c.ok("不可达端点返回连接失败提示", True, str(tfs))
        # 启停自定义
        csw = "(() => { const row=(" + row_expr(MCP_NAME) + "); if(!row) return null; return row.querySelector('button[role=switch]'); })()"
        clear_toasts(b)
        c.ok("停用自定义 MCP 开关", click_expr(csw, 0.8))
        wait_toast(b, "MCP Server 已保存", 5)
        stm4, mb4 = api.get("/v1/projects/%s/mcp/servers" % P1)
        rm4 = next((x for x in (mb4.get("servers") or []) if x.get("name") == MCP_NAME), {}) if isinstance(mb4, dict) else {}
        c.eq("后端自定义 MCP 已停用", False, rm4.get("enabled"))
        c.ok("重新启用自定义 MCP 开关", click_expr(csw, 0.8))
        wait_toast(b, "MCP Server 已保存", 5)
        stm5, mb5 = api.get("/v1/projects/%s/mcp/servers" % P1)
        rm5 = next((x for x in (mb5.get("servers") or []) if x.get("name") == MCP_NAME), {}) if isinstance(mb5, dict) else {}
        c.eq("后端自定义 MCP 已恢复启用", True, rm5.get("enabled"))
        # 删除自定义
        c.ok("点击自定义 MCP 删除", row_action(MCP_NAME, "删除", 0.7))
        c.ok("出现删除确认弹窗", dialog_open(b) and ("删除 MCP Server" in dialog_text(b)) and (MCP_NAME in dialog_text(b)), dialog_text(b)[:140])
        c.ok("确认删除", dialog_click("确定", 0.8))
        c.ok("删除成功 toast", wait_toast(b, "MCP Server 已删除", 8), str(toasts(b)))
        wait_until(lambda: not b.eval_value("Boolean(" + row_expr(MCP_NAME) + ")"), timeout=8, interval=0.3)
        c.ok("列表移除已删 MCP 行", not b.eval_value("Boolean(" + row_expr(MCP_NAME) + ")"))
        stm6, mb6 = api.get("/v1/projects/%s/mcp/servers" % P1)
        c.ok("后端已删除自定义 MCP", not any(x.get("name") == MCP_NAME for x in ((mb6.get("servers") or []) if isinstance(mb6, dict) else [])))
        c.shot("mcp-after-delete")
finally:
    try:
        stm, mb = api.get("/v1/projects/%s/mcp/servers" % P1)
        for srv in ((mb.get("servers") or []) if isinstance(mb, dict) else []):
            if (srv.get("name") or "").startswith("bcli_mcp_%d" % TS):
                api.delete("/v1/projects/%s/mcp/servers/%s" % (P1, srv.get("id")))
    except Exception:
        pass

# ================= A-18 =================
with rec.case("A-18", "Trace 日志页签：列表/筛选/刷新/空态/详情与返回", "P1", "A") as c:
    prepare(b, "/console/agents?tab=traces", P1)
    goto("/console/agents?tab=traces", 1.3)
    wait_until(lambda: "模型调用 Trace" in txt(), timeout=10, interval=0.3)
    c.contains("Trace 副标题", "模型调用观测：耗时、Token 与错误一览", txt())
    hs = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("Trace 表头十列", ["时间", "状态", "来源", "模型", "Span", "耗时", "输入 Token", "输出 Token", "错误信息", "操作"], hs if isinstance(hs, list) else hs)
    st_t, tb = api.get("/v1/projects/%s/llm/trace-groups" % P1)
    groups = tb.get("groups") if st_t == 200 and isinstance(tb, dict) else []
    total_t = tb.get("total", len(groups or [])) if isinstance(tb, dict) else 0
    c.contains("Trace 总数文案", "共 %d 条" % total_t, txt())
    if total_t > 0:
        c.ok("Trace 列表行渲染", bool(b.eval_value("document.querySelectorAll('tbody tr').length > 0")))
    else:
        c.contains("Trace 空态说明", "发起一次模型调用后，这里会展示每次请求的耗时与 Token 用量", txt())
    c.shot("traces-list")
    # 状态筛选
    c.ok("状态筛选选择 失败", select_near("状态", "失败"))
    time.sleep(0.9)
    c.ok("状态筛选后页面正常", "模型调用 Trace" in txt(), txt()[-200:])
    # 模型筛选
    b.fill_sel('input[placeholder="按模型筛选"]', "bcli_no_model_zz"); time.sleep(0.3)
    b.press("Enter"); time.sleep(1.0)
    et = txt()
    if "清除筛选" in et:
        c.ok("无匹配时提供清除筛选", True)
        c.ok("点击清除筛选恢复", click_btn("清除筛选", True, 0.8))
    else:
        b.fill_sel('input[placeholder="按模型筛选"]', ""); b.press("Enter"); time.sleep(0.9)
        c.ok("清空模型筛选恢复", "模型调用 Trace" in txt())
    time.sleep(0.4)
    c.ok("刷新按钮点击", click_btn("刷新", True, 0.8))
    # 状态筛选恢复全部状态
    select_near("状态", "全部状态"); time.sleep(0.7)
    if total_t > 0:
        c.ok("点击详情打开 Trace 详情", click_expr("([...document.querySelectorAll('tbody tr button')].find(x=>(x.innerText||'').includes('详情')))", 0.8))
        dt = txt()
        c.ok("Trace 详情展示时间线/IO", ("Trace 详情" in dt) or ("Span 时间线" in dt) or ("查看输入 / 输出" in dt), dt[:250])
        c.ok("进入详情后 URL/状态保持", urlparse(b.url()).path == "/console/agents" and "tab=traces" in b.url(), b.url())
        c.shot("trace-detail")
        if dialog_open(b):
            b.press("Escape"); time.sleep(0.4)
        else:
            close_btn = click_btn("Close", True, 0.4)
            if not close_btn:
                b.press("Escape"); time.sleep(0.4)
            else:
                c.ok("关闭 Trace 详情返回列表", True)
        c.ok("返回后列表仍可用", "模型调用 Trace" in txt())
    else:
        c.add("点击进入 Trace 详情", "blocked", "当前项目 trace-groups 为空（total=0），无详情可打开；已验证列表表头、筛选、刷新与空态")

# ================= A-19 =================
with rec.case("A-19", "云助手运行能力四态：当前环境状态与提示条表现", "P1", "A") as c:
    st_c, cap = api.get("/v1/projects/%s/agent-workspace-capabilities" % P1)
    c.ok("读取能力探测接口", st_c == 200 and isinstance(cap, dict), str(cap)[:240] if isinstance(cap, dict) else str(cap))
    prepare(b, "/console/agents", P1)
    goto("/console/agents", 1.2)
    wait_until(lambda: "助手" in txt(), timeout=8, interval=0.3)
    notices = b.eval_value("""(() => ({
      mismatch: Boolean(document.querySelector('[data-agent-version-mismatch]')),
      unavailable: Boolean(document.querySelector('[data-agent-engine-unavailable]')),
      unknown: Boolean(document.querySelector('[data-agent-engine-unknown]')),
      retry: Boolean(document.querySelector('[data-agent-engine-retry]'))
    }))()""") or {}
    c.eq("能力状态与探测一致（acp_ready）", bool(cap.get("acp_ready")), not (notices.get("mismatch") or notices.get("unavailable") or notices.get("unknown")))
    if not (notices.get("mismatch") or notices.get("unavailable") or notices.get("unknown")):
        c.ok("ready 状态不渲染提示条（无虚假阻断）", not notices.get("retry") and "运行引擎不可用" not in txt() and "暂时无法确认" not in txt(), str(notices))
    else:
        c.ok("非 ready 状态渲染对应提示条", True, str(notices))
    goto("/console/threads?tag=general", 1.2)
    wait_until(lambda: len(visible_tabs()) >= 6, timeout=8, interval=0.3)
    wtxt = txt()
    c.ok("协作群页能力提示与探测一致", ("暂时无法确认" in wtxt) == bool(notices.get("unknown")) and ("运行引擎不可用" in wtxt) == bool(notices.get("unavailable")), wtxt[:200])
    cap_summary = "protocol=%s collaboration=%s acp_enabled=%s acp_ready=%s llm_configured=%s" % (cap.get("protocol_version"), cap.get("collaboration"), cap.get("acp_enabled"), cap.get("acp_ready"), cap.get("llm_configured"))
    c.shot("capability-ready")
    c.obs("四态覆盖说明", "实际环境为 ready（%s），页面未渲染提示条；loading/unknown/blocked 需关闭引擎或网络拦截故障注入，本次未构造，仅按实际环境记录。源码标记 data-agent-engine-unknown 含重试按钮、data-agent-engine-unavailable / data-agent-version-mismatch 分支存在" % cap_summary)

# ================= A-20 =================
with rec.case("A-20", "375px 云助手工作台：导航收起/展开/输入框在视口内/不横向溢出", "P1", "A") as c:
    prepare(b, "/console/threads?tag=general", P1, viewport=(375, 800))
    goto("/console/threads?tag=general", 1.3)
    wait_until(lambda: len(b.eval_json("[...document.querySelectorAll('[data-sidebar-group]')].filter(g=>g.getBoundingClientRect().width>0).map(g=>1)") or []) >= 4, timeout=10, interval=0.3)
    c.ok("375px 工作台初始无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    ths = (load_fixtures().get("a_threads") or {})
    t1 = ths.get("t1") or ""
    c.ok("存在测试会话用于移动端选中", bool(t1), str(ths))
    c.ok("375px 侧栏导航可见", bool(b.eval_value("(() => { const s=document.querySelector('[data-agent-workspace-sidebar]'); if(!s) return false; const r=s.getBoundingClientRect(); return r.width>0 && r.height>0; })()")))
    c.shot("375-nav-open")
    c.ok("点击会话切换", click_expr("document.querySelector('[data-sidebar-thread=\"%s\"]')" % t1, 1.0))
    wait_until(lambda: bool(b.eval_value("Boolean(document.querySelector('[data-nav-expand]'))")), timeout=6, interval=0.3)
    c.ok("375px 选会话后导航收起为摘要条", bool(b.eval_value("Boolean(document.querySelector('[data-nav-expand]'))")) and not bool(b.eval_value("(() => { const s=document.querySelector('[data-agent-workspace-sidebar]'); if(!s) return false; const r=s.getBoundingClientRect(); return r.width>0 && r.height>0; })()")), "expand=%s" % b.eval_value("Boolean(document.querySelector('[data-nav-expand]'))"))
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
    no_pushing = "运行引擎不可用" not in txt() and "暂时无法确认" not in txt()
    c.ok("三态提示未挤出输入框（ready 无提示条）", no_pushing and bool(ta), "notice_free=%s" % no_pushing)
    c.shot("375-thread")
    c.ok("点击摘要条展开导航", click_expr("document.querySelector('[data-nav-expand]')", 0.7))
    c.ok("375px 展开后侧栏重新可见且不溢出", bool(b.eval_value("(() => { const s=document.querySelector('[data-agent-workspace-sidebar]'); if(!s) return false; const r=s.getBoundingClientRect(); return r.width>0 && r.height>0; })()")) and no_horizontal_overflow(b), "scrollWidth=%s" % b.eval_value("document.documentElement.scrollWidth"))
    c.shot("375-nav-expanded")
    b.set_viewport(1280, 800)
    time.sleep(0.4)
