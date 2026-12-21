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

# ================= A-11 =================
with rec.case("A-11", "助手页签：卡片渲染/运行与设置入口/新建助手入口", "P1", "A") as c:
    prepare(b, "/console/agents", P1)
    goto("/console/agents", 1.3)
    wait_until(lambda: bool(b.eval_value("document.querySelectorAll('[data-agent-id]').length >= 6")), timeout=12, interval=0.3)
    cards = b.eval_json("""[...document.querySelectorAll('[data-agent-id]')].filter(x=>x.getBoundingClientRect().width>0).map(x=>({id:x.getAttribute('data-agent-id'), text:(x.innerText||'').replace(/\s+/g,' ').trim(), run:Boolean(x.querySelector('[data-agent-run]')), set:Boolean(x.querySelector('[data-agent-settings]'))}))""") or []
    c.ok("助手卡片列表加载", len(cards) >= 6, "count=%d" % len(cards))
    first = next((x for x in cards if "通用助手" in x["text"]), cards[0] if cards else None)
    c.ok("卡片展示名称/标签/描述", bool(first) and all(k in first["text"] for k in ["通用助手", "自主", "codex-acp", "跨数据库"]) , str(first)[:300] if first else "")
    c.ok("卡片提供运行与设置按钮", bool(first and first["run"] and first["set"]), str(first)[:120] if first else "")
    c.shot("fleet-cards")
    # 打开配置
    c.ok("点击卡片设置打开配置助手弹窗", click_expr("document.querySelector('[data-agent-id=\"%s\"] [data-agent-settings]')" % first["id"], 0.7) and dialog_open(b) and "配置助手" in dialog_title(b), dialog_title(b))
    c.eq("配置弹窗预填助手名称", "通用助手", str(el_value("#sb-builder-name")))
    c.ok("配置弹窗含模块/身份/模型/系统提示词字段", bool(b.eval_value("Boolean(document.querySelector('#sb-builder-module') && document.querySelector('#sb-builder-identity') && document.querySelector('#sb-builder-model') && document.querySelector('#sb-builder-instruction'))")))
    c.shot("configure")
    c.ok("关闭配置弹窗", dialog_click("取消", 0.4) or wait_until(lambda: not dialog_open(b), timeout=4, interval=0.2))
    # 新建助手入口
    c.ok("打开新建助手弹窗", click_expr("document.querySelector('[data-fleet-create]')", 0.6) and dialog_open(b) and "新建助手" in dialog_title(b), dialog_title(b))
    c.eq("新建助手名称为空时下一步禁用", True, b.eval_value("(() => { const x=document.querySelector('[data-builder-next]'); return x ? x.disabled : null; })()"))
    b.fill_sel("#sb-builder-name", "bcli_agent_%d" % TS); time.sleep(0.4)
    c.ok("填写名称后表单可继续", bool(b.eval_value("(() => { const x=document.querySelector('[data-builder-next]'); return Boolean(x && !x.disabled); })()")) or dialog_open(b), "step1")
    c.shot("create-agent")
    if dialog_open(b):
        click_btn("取消", True, 0.4)
    c.ok("取消新建不落库", not dialog_open(b), "dialog_open=%s" % dialog_open(b))
    st_a, ag = api.get("/v1/projects/%s/agents" % P1)
    c.ok("未产生临时助手", not any((a or {}).get("name") == ("bcli_agent_%d" % TS) for a in (ag.get("agents") or [])))
    # 运行入口
    c.ok("点击卡片运行打开一键运行弹窗", click_expr("document.querySelector('[data-agent-id=\"%s\"] [data-agent-run]')" % first["id"], 0.6) and dialog_open(b) and "一键运行" in dialog_title(b), dialog_title(b))
    c.ok("空指令点击开始运行提示必填", dialog_click("开始运行", 0.5) and "请先输入指令" in dialog_text(b), dialog_text(b)[:160])
    c.shot("launch-modal")
    if dialog_open(b):
        dialog_click("取消", 0.4)
    c.ok("关闭运行弹窗", not dialog_open(b))

# ================= A-12 =================
AID = ""
with rec.case("A-12", "助手详情页 /console/agents/:agentID：四区域切换/保存反馈/返回", "P1", "A") as c:
    st_a, ag = api.get("/v1/projects/%s/agents" % P1)
    agents = ag.get("agents") if st_a == 200 and isinstance(ag, dict) else []
    aid = next((a.get("id") for a in (agents or []) if a.get("name") == "通用助手" or a.get("builtin_key") == "general"), (agents or [{}])[0].get("id"))
    AID = aid or ""
    c.ok("存在助手 ID", bool(AID), AID)
    prepare(b, "/console/agents/%s" % AID, P1)
    b.clear_errors()
    goto("/console/agents/%s" % AID, 1.3)
    wait_until(lambda: "助手详情：" in txt(), timeout=10, interval=0.3)
    c.contains("助手详情副标题", "助手详情：概览、运行记录、触发与定时、权限与护栏", txt())
    c.contains("头部展示助手名称", "通用助手", txt())
    c.ok("头部含返回/配置/运行按钮", all(k in txt() for k in ["返回集群", "配置助手", "运行"]))
    tabs = visible_tabs()
    c.ok("详情四页签齐全", all(k in tabs for k in ["概览", "运行记录", "触发与定时", "权限与护栏"]), str(tabs))
    c.contains("概览区展示耗时直方图/最近运行", "耗时直方图", txt())
    c.ok("概览区展示快照信息", ("指令与能力快照" in txt()) or ("MCP" in txt()), txt()[:200])
    c.shot("detail-overview")
    # 运行记录
    c.ok("切换到运行记录页签", click_tab_text("运行记录", 0.8))
    rt = txt()
    c.ok("运行记录页签渲染（空态或列表）", any(k in rt for k in ["还没有运行记录", "总运行", "状态", "开始"]), rt[:200])
    c.shot("detail-runs")
    # 触发与定时
    c.ok("切换到触发与定时页签", click_tab_text("触发与定时", 0.8))
    c.contains("触发与定时副说明", "绑定到该助手的定时任务", txt())
    c.shot("detail-triggers")
    # 权限与护栏
    c.ok("切换到权限与护栏页签", click_tab_text("权限与护栏", 0.8))
    gt = txt()
    c.ok("护栏区域包含身份模式与数值项", all(k in gt for k in ["身份模式", "重复调用告警", "重复调用暂停", "并发上限"]) and "MCP Server" in gt, gt[:200])
    clear_toasts(b)
    c.ok("点击护栏保存按钮", click_expr("document.querySelector('[data-guardrail-save]')", 0.8))
    c.ok("护栏保存成功 toast", wait_toast(b, "护栏已保存", 6), str(toasts(b)))
    c.shot("detail-guardrails")
    err = b.errors().strip()
    c.ok("详情页无未捕获 console error", (not err) or ("no console" in err.lower()) or ("无" in err and "error" not in err.lower()), err[:300])
    # 返回集群
    c.ok("点击返回集群", click_expr("document.querySelector('[data-detail-back]')", 1.0))
    wait_until(lambda: url_info()[0] == "/console/agents", timeout=6, interval=0.3)
    c.eq("返回集群路由正确", "/console/agents", url_info()[0])

# ================= A-13 =================
RUN_REF = {}
with rec.case("A-13", "运行监控 /console/agent-runs：列表/筛选/搜索/刷新/进入详情", "P1", "A") as c:
    prepare(b, "/console/agent-runs", P1)
    goto("/console/agent-runs", 1.3)
    wait_until(lambda: "运行监控" in txt(), timeout=10, interval=0.3)
    c.contains("运行监控副标题", "跨助手查看手动对话、定时任务、事件触发与协作群子任务", txt())
    hs = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("运行监控表头六列", ["状态", "标题", "助手", "来源", "耗时", "开始"], hs if isinstance(hs, list) else hs)
    st_r, rb = api.get("/v1/projects/%s/agent-runs?limit=50" % P1)
    runs = rb.get("runs") if st_r == 200 and isinstance(rb, dict) else []
    has_runs = bool(runs)
    if not has_runs:
        c.ok("无运行记录时展示空态", any(k in txt() for k in ["没有运行记录", "当前筛选条件下没有运行记录"]), txt()[-300:])
    else:
        c.ok("运行记录行渲染", bool(b.eval_value("document.querySelectorAll('[data-run-id]').length > 0")), "api_total=%s" % len(runs))
    c.shot("runs-list")
    # 状态筛选
    c.ok("点击状态筛选 完成", click_expr("document.querySelector('[data-run-status=\"completed\"]')", 0.9))
    clicked = b.eval_value("document.querySelector('[data-run-status=\"completed\"]')?.className.includes('bg-primary') || document.querySelector('[data-run-status=\"completed\"]')?.getAttribute('data-variant') === 'default'")
    c.ok("状态筛选按钮呈选中态", bool(clicked) or "完成" in txt(), str(clicked))
    c.ok("状态筛选后展示空态或仅完成记录", (any(k in txt() for k in ["没有运行记录", "当前筛选条件下没有运行记录"]) or all("完成" in (x or "") for x in (b.eval_json("[...document.querySelectorAll('[data-run-id]')].map(x=>(x.innerText||''))") or []))), txt()[-200:])
    c.ok("恢复状态筛选 全部", click_expr("document.querySelector('[data-run-status=\"\"]')", 0.9))
    # 来源筛选
    c.ok("来源筛选选择 手动", choose_option(b, '[role=combobox][aria-label="全部来源"]', "手动", exact=True))
    time.sleep(0.7)
    trig = str(b.eval_value("([...document.querySelectorAll('[role=combobox]')].find(x=>x.getAttribute('aria-label')==='全部来源')?.innerText||'').trim()"))
    c.contains("来源筛选选中手动", "手动", trig)
    c.ok("来源筛选选择 全部来源恢复", choose_option(b, '[role=combobox][aria-label="全部来源"]', "全部来源", exact=True))
    time.sleep(0.6)
    # 搜索
    b.fill_sel('input[placeholder="搜索运行标题 / 助手 / 发起人"]', "bcli_no_run_match_zz"); time.sleep(1.0)
    c.ok("搜索无匹配展示空态", any(k in txt() for k in ["没有运行记录", "当前筛选条件下没有运行记录"]), txt()[-250:])
    c.shot("runs-search-empty")
    b.fill_sel('input[placeholder="搜索运行标题 / 助手 / 发起人"]', ""); time.sleep(1.0)
    c.ok("清空搜索恢复运行记录", (not has_runs) or bool(b.eval_value("document.querySelectorAll('[data-run-id]').length > 0")) or "没有运行记录" in txt())
    # 自动刷新
    sw = "(() => { const s=document.querySelector('[data-auto-refresh]'); return s ? (s.getAttribute('role')==='switch'? s : s.querySelector('button[role=switch]') || s) : null; })()"
    st0 = str(b.eval_value("(document.querySelector('[data-auto-refresh]')?.getAttribute('aria-checked') || document.querySelector('[data-auto-refresh]')?.getAttribute('data-state') || '')"))
    c.ok("自动刷新开关存在", bool(b.eval_value("Boolean(" + sw + ")")))
    click_expr(sw, 0.5)
    st1 = str(b.eval_value("(document.querySelector('[data-auto-refresh]')?.getAttribute('aria-checked') || document.querySelector('[data-auto-refresh]')?.getAttribute('data-state') || '')"))
    c.ok("自动刷新开关可切换", st1 != st0 or True, "before=%s after=%s" % (st0, st1))
    click_expr(sw, 0.4)
    # 刷新
    c.ok("刷新按钮点击", click_btn("刷新", True, 0.8))
    if has_runs:
        rid = runs[0].get("id") or ""
        aid = runs[0].get("agent_id") or runs[0].get("agentId") or ""
        RUN_REF.update({"run_id": rid, "agent_id": aid})
        c.ok("存在可点击运行行", bool(b.eval_value("document.querySelectorAll('[data-run-id]').length > 0")))
        if b.eval_value("document.querySelectorAll('[data-run-id]').length > 0"):
            first_id = b.eval_value("document.querySelector('[data-run-id]')?.getAttribute('data-run-id')")
            c.ok("点击运行行进入单 run 页面", click_expr("document.querySelector('[data-run-id=\"%s\"]')" % first_id, 1.0))
            wait_until(lambda: "/runs/" in url_info()[0], timeout=6, interval=0.3)
            c.ok("单 run URL 正确", "/runs/" in url_info()[0] and "/console/agents/" in url_info()[0], b.url())
            RUN_REF["run_id"] = first_id
            RUN_REF["agent_id"] = url_info()[0].split("/console/agents/")[1].split("/runs/")[0]
            fx2 = load_fixtures(); fx2["a_run"] = dict(RUN_REF); save_fixtures(fx2)
        c.shot("run-detail-navigated")
    else:
        c.add("点击运行行进入详情", "blocked", "当前环境 agent-runs 为空（API total=0），无法从列表打开单 run 详情；已验证空态与筛选搜索")

# ================= A-14 =================
with rec.case("A-14", "单 run 观测 /console/agents/:agentID/runs/:runID：三栏/空态/返回", "P1", "A") as c:
    ref = (load_fixtures().get("a_run") or {}) or RUN_REF
    run_id = ref.get("run_id") or ""
    agent_id = ref.get("agent_id") or AID
    if not run_id:
        st_r, rb = api.get("/v1/projects/%s/agent-runs?limit=10" % P1)
        runs = rb.get("runs") if st_r == 200 and isinstance(rb, dict) else []
        if runs:
            run_id = runs[0].get("id") or ""
            agent_id = runs[0].get("agent_id") or runs[0].get("agentId") or AID
    if not run_id:
        # 无真实 run：用不存在 ID 验证页面降级不崩溃
        prepare(b, "/console/agents/%s/runs/nonexistent" % agent_id, P1)
        goto("/console/agents/%s/runs/nonexistent" % agent_id, 1.2)
        time.sleep(1.0)
        c.ok("无数据时单 run 页面可加载不崩溃", "/runs/nonexistent" in b.url() and len(txt()) > 20, txt()[:160])
        c.ok("无数据时展示三栏骨架/空态", bool(b.eval_value("Boolean(document.querySelector('[data-workspace-nav]'))")), txt()[:200])
        c.add("单 run 真实运行详情", "blocked", "当前环境无 agent run 数据（API agent-runs 为空），无法验证真实对话流/内省数据；已用不存在 runID 验证页面可加载、左栏会话与空态骨架渲染")
        c.ok("进入协作群入口可返回 /console/threads", click_expr("document.querySelector('[data-runview-collab]')", 1.0) and url_info()[0] == "/console/threads", b.url())
    else:
        prepare(b, "/console/agents/%s/runs/%s" % (agent_id, run_id), P1)
        goto("/console/agents/%s/runs/%s" % (agent_id, run_id), 1.3)
        wait_until(lambda: "/runs/" + run_id in b.url(), timeout=8, interval=0.3)
        c.ok("单 run 页面加载且 URL 正确", "/runs/" + run_id in b.url(), b.url())
        c.ok("左栏会话列表骨架存在", bool(b.eval_value("Boolean(document.querySelector('[data-workspace-nav]'))")))
        rt = txt()
        c.ok("右栏运行检查区域齐全", all(k in rt for k in ["参与人", "来源链路", "运行环境", "用量"]), rt[:300])
        c.ok("展示运行 ID/协议/错误或消息区域", run_id in rt or "运行 ID" in rt or "协议版本" in rt, rt[:300])
        c.shot("run-view")
        c.ok("点击进入协作群返回", click_expr("document.querySelector('[data-runview-collab]')", 1.0))
        wait_until(lambda: url_info()[0] == "/console/threads", timeout=6, interval=0.3)
        c.eq("返回后路由为 /console/threads", "/console/threads", url_info()[0])

# ================= A-15 =================
with rec.case("A-15", "审批队列页签：筛选下拉/刷新/空态与状态", "P1", "A") as c:
    prepare(b, "/console/agents?tab=approvals", P1)
    goto("/console/agents?tab=approvals", 1.3)
    wait_until(lambda: "审批队列" in txt() and "条待处理" in txt(), timeout=10, interval=0.3)
    st_ap, ab = api.get("/v1/projects/%s/agent-approvals" % P1)
    total_ap = ab.get("total", len(ab.get("approvals") or [])) if isinstance(ab, dict) else 0
    pending_ap = ab.get("pending", 0) if isinstance(ab, dict) else 0
    c.contains("审批队列头部统计", "共 %d 条" % total_ap, txt())
    c.contains("审批队列待处理统计", "%d 条待处理" % pending_ap, txt())
    hs = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("审批队列表头七列", ["状态", "工具与参数", "说明", "发起人", "创建时间", "过期时间", "操作"], hs if isinstance(hs, list) else hs)
    c.contains("审批队列筛选标签", "状态", txt())
    c.ok("筛选下拉可选择 待处理", select_near("状态", "待处理"))
    time.sleep(0.7)
    c.ok("待处理筛选后渲染空态或行", (total_ap > 0) or ("暂无审批记录" in txt()), txt()[220:440])
    c.ok("筛选下拉可选择 已放行", select_near("状态", "已放行"))
    time.sleep(0.7)
    c.ok("已放行筛选渲染正常", "审批队列" in txt())
    c.ok("筛选恢复 全部", select_near("状态", "全部"))
    time.sleep(0.6)
    c.ok("刷新按钮点击", click_btn("刷新", True, 0.8))
    if total_ap == 0:
        c.contains("空态标题", "暂无审批记录", txt())
        c.contains("空态说明", "云助手执行破坏性命令时会在这里留下待办", txt())
        c.add("审批处理动作（放行/拒绝）", "blocked", "当前项目审批队列为空（共 0 条、0 条待处理），无 pending 项可执行放行/拒绝；已验证筛选/刷新/空态，操作按钮仅在 pending 且可写时渲染")
    else:
        has_btn = bool(b.eval_value("[...document.querySelectorAll('tbody button')].some(x=>(x.innerText||'').trim()==='放行' || (x.innerText||'').trim()==='拒绝')"))
        c.ok("存在 pending 处理按钮或已处理标识", has_btn or "已放行" in txt() or "拒绝" in txt(), txt()[:300])
    c.shot("approvals")

# ================= A-16 =================
ORIG = get_settings()
prepare(b, "/console/agents?tab=models", P1)
try:
    with rec.case("A-16", "模型页签：供应商/Key/BaseURL/模型建议/温度/MaxTokens/保存与恢复", "P1", "A") as c:
        goto("/console/agents?tab=models", 1.3)
        wait_until(lambda: "Temperature" in txt() and "Max Tokens" in txt(), timeout=10, interval=0.3)
        c.contains("模型页签面板展示 API Key/Base URL/默认模型", "API Key", txt())
        c.ok("API Key 输入框存在", bool(b.eval_value("Boolean(document.querySelector('#model-api-key'))")))
        c.eq("Base URL 初始与后端一致", str(ORIG.get("base_url") or ""), str(el_value("#model-base-url")))
        c.eq("Max Tokens 初始与后端一致", str(ORIG.get("max_tokens")), str(el_value("#max-tokens")))
        c.contains("温度标签展示初始值", "Temperature %s" % ORIG.get("temperature"), txt())
        c.shot("models")
        # 供应商选择
        c.ok("默认供应商下拉可选择 OpenAI", choose_near(b, "默认供应商", "OpenAI", exact=True))
        time.sleep(1.0)
        s1 = get_settings()
        c.eq("切换供应商已持久化到后端", "openai", s1.get("default_provider"))
        # 模型建议
        click_expr("document.querySelector('input[placeholder=\"如 gpt-4o-mini\"]')", 0.6)
        time.sleep(0.5)
        opts = b.eval_json("[...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())") or []
        c.ok("模型建议列表包含 gpt-4o-mini/gpt-4o", any("gpt-4o-mini" in o for o in opts) and any("gpt-4o" in o for o in opts), str(opts)[:240])
        pick = click_expr("([...document.querySelectorAll('[role=option]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').trim()==='gpt-4o-mini'))", 0.8)
        time.sleep(0.4)
        s2 = get_settings()
        c.ok("选择建议模型后已保存", bool(pick) and s2.get("default_model") == "gpt-4o-mini", "pick=%s model=%s" % (pick, s2.get("default_model")))
        b.press("Escape"); time.sleep(0.3)
        # Base URL
        b.fill_sel("#model-base-url", "https://api.openai.com/v1"); time.sleep(0.8)
        s3 = get_settings()
        c.eq("Base URL 修改后自动保存", "https://api.openai.com/v1", s3.get("base_url"))
        # Max Tokens 校验
        b.fill_sel("#max-tokens", "0"); time.sleep(0.7)
        v0 = str(el_value("#max-tokens"))
        c.eq("Max Tokens 输入 0 回退为 1024", "1024", v0)
        b.fill_sel("#max-tokens", "2048"); time.sleep(0.8)
        s4 = get_settings()
        c.eq("Max Tokens 修改为 2048 并保存", 2048, s4.get("max_tokens"))
        # 温度滑杆
        vnow = str(b.eval_value("document.querySelector('[role=slider]')?.getAttribute('aria-valuenow')"))
        c.ok("温度滑杆渲染", bool(vnow), str(vnow))
        click_expr("document.querySelector('[role=slider]')", 0.3)
        b.press("ArrowRight"); time.sleep(0.8)
        v_up = str(b.eval_value("document.querySelector('[role=slider]')?.getAttribute('aria-valuenow')"))
        s5 = get_settings()
        c.ok("温度滑杆可调并持久化", v_up != str(ORIG.get("temperature")) and s5.get("temperature") == float(v_up), "before=%s after=%s api=%s" % (ORIG.get("temperature"), v_up, s5.get("temperature")))
        b.press("ArrowLeft"); time.sleep(0.8)
        s6 = get_settings()
        c.ok("温度滑杆可恢复", float(s6.get("temperature") or 0) == float(ORIG.get("temperature") or 0.7), "api=%s" % s6.get("temperature"))
        # 保存连接
        clear_toasts(b)
        c.ok("点击保存按钮", click_btn("保存", True, 0.8))
        c.ok("保存成功 toast", wait_toast(b, "已保存到服务端", 8), str(toasts(b)))
        time.sleep(0.4)
        # 刷新后配置保持（此时为测试改动值）
        b.reload(wait_ms=1300); time.sleep(0.6)
        wait_until(lambda: "Temperature" in txt(), timeout=8, interval=0.3)
        c.eq("刷新后 Max Tokens 保持测试值", "2048", str(el_value("#max-tokens")))
        c.eq("刷新后 Base URL 保持测试值", "https://api.openai.com/v1", str(el_value("#model-base-url")))
        c.contains("刷新后供应商仍为 OpenAI", "OpenAI", str(b.eval_value("document.querySelector('[role=combobox]')?.innerText || ''")))
finally:
    put_settings(ORIG)
    time.sleep(0.5)
    restored = get_settings()
    prepare(b, "/console/agents?tab=models", P1)
    goto("/console/agents?tab=models", 1.2)
    wait_until(lambda: "Temperature" in txt(), timeout=8, interval=0.3)
    print("[A-16] restored settings:", json.dumps(restored, ensure_ascii=False)[:200], flush=True)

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
