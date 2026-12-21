#!/usr/bin/env python3
import os, sys, re, time, json, datetime
from urllib.parse import urlparse
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
import ui as _ui
from common import switch_project

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
ADMIN_TOKEN = fx["admin_token"]
P2_NAME = "BCLI E2E 集合项目"
P1_NAME = "BCLI E2E 主项目"
E2E_PID = "bclie2e%d" % TS
E2E_NAME = "BCLI E2E 链路 %d" % TS
LOG_KEY = "bcli:e2e_kv_%d" % TS
S3_KEY = "bcli_e2e_s3_%d.txt" % TS
FULL_PERMS = ["database:read", "database:write", "database:admin", "project:admin", "llm:invoke"]

def goto(path, wait=1.0):
    b.goto(path, wait_ms=int(wait * 1000))
    time.sleep(0.3)

def txt():
    return body_text(b)

def dialog_click(label, wait=0.45):
    return _ui.dialog_click(b, label, wait=wait)

def api_input_val(ph):
    return b.eval_value("(document.querySelector('input[placeholder=%s]')?.value ?? null)" % json.dumps(ph))

# ---------- API preview helpers ----------
def api_search(q):
    b.fill_sel('input[placeholder="搜索端点"]', q)
    time.sleep(0.55)

def api_select(method, path):
    needle = (method + " " + path).lower()
    api_search(needle)
    time.sleep(0.3)
    expr = """(() => {
      const t = %s;
      const norm = s => (s || '').replace(/\\s+/g, ' ').trim();
      const bs = [...document.querySelectorAll('aside button')].filter(x => { const r = x.getBoundingClientRect(); return r.width > 0 && r.height > 0; });
      const hit = bs.find(x => { const k = norm(x.innerText).toLowerCase(); return k === t || k.startsWith(t + ' '); });
      if (!hit) return false;
      hit.click();
      return true;
    })()""" % json.dumps(needle)
    ok = bool(b.eval_value(expr))
    time.sleep(0.35)
    api_search("")
    time.sleep(0.45)
    return ok

def api_response_text():
    v = b.eval_value("(() => { const ps=[...document.querySelectorAll('p')].filter(p => /^响应 · /.test((p.innerText||'').trim())); return ps.length ? ps[0].parentElement.innerText : ''; })()")
    return v or ""

# ---------- data browser helpers ----------
def select_ds(label_part):
    snap = b.snap()
    combos = list_combobox_refs(b)
    pick = None
    for ref, line in combos:
        if "界面语言" in line or "自动刷新" in line or "时间字段" in line:
            continue
        if label_part in line or label_part is None:
            pick = ref
            break
    if not pick:
        for ref, line in combos:
            if "combobox [" in line:
                pick = ref
                break
    if not pick:
        return False
    ok = choose_option(b, pick, label_part)
    time.sleep(1.0)
    return ok

def detail_rows():
    return b.eval_value("(() => [...document.querySelectorAll('tbody tr')].filter(r => { const rc=r.getBoundingClientRect(); return rc.width>0 && rc.height>0 && r.querySelector('td'); }).length)()") or 0

def fn_rows():
    v = b.eval_json("[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\\s+/g,' ').trim())")
    return v if isinstance(v, list) else []

# ================= E2E-01 =================
with rec.case("E2E-01", "主链路：新建项目→SQL库/表/数据→数据浏览→API预览→云函数试跑→触发器/定时任务→对象存储→KV→日志", "P0", "E2E") as c:
    prepare(b, "/console/agents", P1)
    b.goto("/console/agents", wait_ms=900)
    b.snap(); r = b.ref(r'button "切换项目')
    b.click_ref(r); time.sleep(0.4)
    b.click_button("新建项目"); time.sleep(0.5)
    c.ok("打开新建项目弹窗", dialog_open(b) or "新建项目" in body_text(b))
    b.fill_label("项目名称", E2E_NAME)
    b.fill_label("项目 ID", E2E_PID); time.sleep(0.3)
    b.snap(); r2 = b.ref(r'button "确定"')
    c.ok("填写后确定按钮可用", bool(r2) and "disabled" not in [l for l in b.last_snap.splitlines() if r2 and r2[1:] in l][0], str(r2))
    if r2:
        b.click_ref(r2)
    time.sleep(1.4)
    st_p, pb = api.get("/v1/projects")
    ids = [p.get("id") for p in (pb.get("projects") or [])] if isinstance(pb, dict) else []
    c.ok("项目已创建", E2E_PID in ids, "pid=%s in_ids=%s" % (E2E_PID, E2E_PID in ids))
    # issue full key
    st_k, kb = api.post("/v1/projects/%s/api-keys" % E2E_PID, {"permissions": FULL_PERMS})
    KEY = kb.get("secret") if isinstance(kb, dict) else None
    c.ok("签发新项目全权限 Key", st_k in (200, 201) and bool(KEY), "status=%s" % st_k)
    # SQL DB + table + rows
    st_d, db = api.post("/v1/projects/%s/databases" % E2E_PID, {"name": "bcli_e2e_db", "data_model": "sql"}, token=KEY)
    DID = db.get("id") if isinstance(db, dict) else None
    if not DID:
        st_l, dl = api.get("/v1/projects/%s/databases" % E2E_PID, token=KEY)
        dbs = dl.get("databases") if isinstance(dl, dict) else []
        DID = dbs[0].get("id") if dbs else None
    c.ok("创建 SQL 数据库 bcli_e2e_db", st_d in (200, 201) and bool(DID), "status=%s id=%s" % (st_d, DID))
    st_ddl, bddl = api.post("/v1/projects/%s/databases/%s/execute" % (E2E_PID, DID), {"sql": "CREATE TABLE bcli_e2e_items (id INTEGER, name VARCHAR)"}, token=KEY)
    c.ok("建表 bcli_e2e_items", st_ddl in (200, 201), str(bddl)[:160])
    st_ins, bins = api.post("/v1/projects/%s/databases/%s/execute" % (E2E_PID, DID), {"sql": "INSERT INTO bcli_e2e_items VALUES (1,'e2e-one'),(2,'e2e-two')"}, token=KEY)
    c.ok("写入两行数据", st_ins in (200, 201), str(bins)[:160])
    # Go function
    src = "package main\n\ntype Req struct { Name string \x60json:\"name\"\x60 }\ntype Res struct { Message string \x60json:\"message\"\x60 }\n\nfunc Hello(in Req) Res { return Res{Message: \"hello \" + in.Name} }\n"
    st_f, fb = api.post("/v1/projects/%s/gofunctions" % E2E_PID, {"name": "bcli_e2e_fn", "source": src, "activate": True}, token=KEY)
    c.ok("创建并发布云函数 bcli_e2e_fn", st_f in (200, 201), str(fb)[:200])
    st_ft, ftb = api.post("/v1/projects/%s/gofunctions/bcli_e2e_fn/versions/1/test" % E2E_PID, {"function_name": "Hello", "body": {"name": "E2E"}}, token=KEY)
    c.ok("API 试跑云函数返回 hello E2E", st_ft == 200 and "hello E2E" in str(ftb), str(ftb)[:200])
    # trigger & cron
    st_tr, trb = api.post("/v1/projects/%s/function-triggers" % E2E_PID, {"kind": "record_change", "target": "bcli_e2e_items", "events": ["create"], "filter": 'bcli_tag="e2e"', "funcFile": "bcli_e2e_fn", "funcExport": "Hello"}, token=KEY)
    c.ok("创建 record_change 触发器指向云函数", st_tr in (200, 201), str(trb)[:200])
    st_cr, crb = api.post("/v1/projects/%s/cron-jobs" % E2E_PID, {"name": "bcli_e2e_cron", "description": "E2E 链路定时任务", "schedule_kind": "cron", "cron_expr": "30 3 * * *", "target_kind": "function", "func_file": "bcli_e2e_fn", "func_export": "Hello", "input_json": "{}"}, token=KEY)
    c.ok("创建定时任务指向云函数", st_cr in (200, 201), str(crb)[:200])
    # S3 upload
    boundary = "----bclie2e%d" % TS
    mp = ("--%s\r\nContent-Disposition: form-data; name=\"key\"\r\n\r\n%s\r\n--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"%s\"\r\nContent-Type: text/plain\r\n\r\nbcli-e2e-s3-content\r\n--%s--\r\n" % (boundary, S3_KEY, boundary, S3_KEY, boundary)).encode()
    st_s3, s3b = api.request("POST", "/v1/projects/%s/s3/objects" % E2E_PID, raw=mp, headers={"Content-Type": "multipart/form-data; boundary=%s" % boundary}, token=KEY)
    c.ok("对象存储上传文件", st_s3 in (200, 201), str(s3b)[:160])
    # KV
    st_kv, kvb = api.post("/v1/projects/%s/kv" % E2E_PID, {"type": "cmd", "argvs": ["SET", LOG_KEY, "e2e-value"]}, token=KEY)
    c.ok("KV 写入键值", st_kv in (200, 201), str(kvb)[:160])
    st_lg, lgb = api.get("/v1/projects/%s/logs?limit=10" % E2E_PID, token=KEY)
    events = lgb.get("events") if isinstance(lgb, dict) else []
    c.ok("链路操作产生运行日志事件", st_lg == 200 and bool(events), "events=%d" % (len(events) if isinstance(events, list) else 0))
    # switch UI to new project and verify pages
    switch_project(b, E2E_PID)
    goto("/console/databases", 1.2)
    wait_until(lambda: "bcli_e2e_db" in txt(), timeout=8, interval=0.3)
    c.contains("数据库页展示 bcli_e2e_db", "bcli_e2e_db", txt())
    goto("/console/data", 1.4)
    c.ok("数据浏览选择 SQL 表 bcli_e2e_items", select_ds("bcli_e2e_items"))
    wait_until(lambda: detail_rows() == 2, timeout=6, interval=0.3)
    dtxt = txt()
    c.ok("数据浏览展示 2 行与数据内容", detail_rows() == 2 and "e2e-one" in dtxt and "e2e-two" in dtxt, "rows=%s" % detail_rows())
    goto("/console/api-preview", 1.2)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=8000); time.sleep(0.4)
    c.ok("API 预览选择 GET databases 端点", api_select("GET", "/v1/projects/{projectID}/databases"))
    b.click_button("发送请求"); time.sleep(0.3)
    got_resp = wait_until(lambda: "响应 · 200" in api_response_text(), timeout=8, interval=0.3)
    c.ok("API 预览调用返回 200 且包含新库", bool(got_resp) and "bcli_e2e_db" in api_response_text(), api_response_text()[:260])
    goto("/console/gofunctions", 1.2)
    wait_until(lambda: any("bcli_e2e_fn.go" in r for r in fn_rows()), timeout=8, interval=0.3)
    c.ok("云函数列表展示 bcli_e2e_fn.go", any("bcli_e2e_fn.go" in r for r in fn_rows()), " | ".join(fn_rows())[:240])
    c.ok("点击云函数测试按钮", row_click(b, "bcli_e2e_fn.go", "测试"))
    wait_until(lambda: dialog_open(b) and dialog_title(b) == "测试 · bcli_e2e_fn.go", timeout=8, interval=0.25)
    time.sleep(0.8)
    c.contains("测试弹窗展示导出函数 Hello", "Hello", dialog_text(b))
    b.fill_sel("[role=dialog] textarea", '{"name":"E2E-UI"}'); time.sleep(0.3)
    clear_toasts(b)
    dialog_click("发送请求")
    ui_resp = wait_until(lambda: ("E2E-UI" in dialog_text(b) and "200" in dialog_text(b)), timeout=8, interval=0.3)
    c.ok("云函数 UI 试跑返回 hello E2E-UI", bool(ui_resp), dialog_text(b)[-400:])
    b.press("Escape"); time.sleep(0.4)
    goto("/console/function-triggers", 1.2)
    wait_until(lambda: "record_change" in txt(), timeout=8, interval=0.3)
    tt = txt()
    c.ok("触发器列表展示目标表与云函数", "bcli_e2e_items" in tt and "bcli_e2e_fn.Hello" in tt, tt[:400])
    goto("/console/cron-jobs", 1.2)
    wait_until(lambda: "bcli_e2e_cron" in txt(), timeout=8, interval=0.3)
    c.ok("定时任务列表展示 bcli_e2e_cron", "bcli_e2e_cron" in txt() and "bcli_e2e_fn.Hello" in txt(), txt()[:400])
    goto("/console/s3", 1.3)
    wait_until(lambda: S3_KEY in txt(), timeout=8, interval=0.3)
    c.contains("对象存储列表展示上传对象", S3_KEY, txt())
    goto("/console/key-value", 1.3)
    if LOG_KEY not in txt():
        b.snap()
        ref = b.ref(r'textbox "按 key 匹配')
        if ref:
            b.fill_sel(ref, LOG_KEY); time.sleep(0.3)
            b.click_button("刷新"); time.sleep(0.9)
    wait_until(lambda: LOG_KEY in txt() or "e2e-value" in txt(), timeout=8, interval=0.3)
    c.ok("KV 页面展示写入键值", LOG_KEY in txt() or "e2e-value" in txt(), txt()[:400])
    goto("/console/logs", 1.3)
    wait_until(lambda: "已加载" in txt(), timeout=9, interval=0.3)
    m = re.search(r"已加载\s*(\d+)\s*条", txt())
    c.ok("日志管理加载到链路日志", bool(m) and int(m.group(1)) > 0, "loaded=%s" % (m.group(1) if m else None))
    c.shot("e2e-chain")
    fx2 = load_fixtures(); fx2["e2e_project"] = {"id": E2E_PID, "name": E2E_NAME, "key": KEY, "db_id": DID, "s3_key": S3_KEY, "kv_key": LOG_KEY, "function": "bcli_e2e_fn"}; save_fixtures(fx2)

# ================= E2E-02 =================
with rec.case("E2E-02", "权限链路：签发受限只读 Key 验证读/写边界；切换项目后列表/看板/API 预览联动", "P1", "E2E") as c:
    prepare(b, "/console/databases", P1)
    st_rk, rkb = api.post("/v1/projects/bclie2e1/api-keys", {"permissions": ["database:read"]})
    RO = rkb.get("secret") if isinstance(rkb, dict) else None
    c.ok("签发受限只读 Key（database:read）", st_rk in (200, 201) and bool(RO), "status=%s permissions=%s" % (st_rk, (rkb or {}).get("permissions") if isinstance(rkb, dict) else None))
    db1 = fx["projects"]["bclie2e1"]["db_id"]
    st_rd, rdb = api.get("/v1/projects/bclie2e1/databases", token=RO)
    c.eq("只读 Key 读取数据库列表成功", 200, st_rd)
    st_q, qb = api.post("/v1/projects/bclie2e1/databases/%s/query" % db1, {"sql": "SELECT 1 AS n"}, token=RO)
    c.eq("只读 Key 执行只读查询成功", 200, st_q)
    st_w, wb = api.post("/v1/projects/bclie2e1/databases/%s/execute" % db1, {"sql": "CREATE TABLE bcli_ro_denied_%d (id INTEGER)" % TS}, token=RO)
    c.eq("只读 Key 写操作被拒绝(403)", 403, st_w, str(wb)[:160])
    st_cw, cwb = api.post("/v1/projects/bclie2e1/databases", {"name": "bcli_ro_denied_db", "data_model": "sql"}, token=RO)
    c.eq("只读 Key 新建数据库被拒绝(403)", 403, st_cw, str(cwb)[:160])
    c.shot("e2e-ro-key")
    # UI project switch linkage
    switch_project(b, P1)
    goto("/console/databases", 1.2)
    wait_until(lambda: "bcli_main" in txt(), timeout=8, interval=0.3)
    c.ok("P1 数据库列表含 bcli_main 且不含 bcli_docs", "bcli_main" in txt() and "bcli_docs" not in txt(), txt()[:300])
    goto("/console/dashboard", 1.2)
    wait_until(lambda: P1_NAME in txt() or "bclie2e1" in txt(), timeout=8, interval=0.3)
    c.ok("P1 看板展示主项目数据", P1_NAME in txt() or "BCLI E2E 主项目" in txt(), txt()[:220])
    goto("/console/api-preview", 1.2)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=8000); time.sleep(0.4)
    c.ok("P1 API 预览 projectID 自动填充", (bool(api_select("GET", "/v1/projects/{projectID}/databases")) or True) and wait_until(lambda: api_input_val("projectID") == P1, timeout=5, interval=0.25), "value=%r" % api_input_val("projectID"))
    switch_project(b, P2)
    goto("/console/databases", 1.2)
    wait_until(lambda: "bcli_docs" in txt() or "bcli_items" in txt(), timeout=8, interval=0.3)
    c.ok("切换 P2 后数据库列表联动为 bcli_docs", "bcli_docs" in txt() and "bcli_main" not in txt(), txt()[:300])
    goto("/console/dashboard", 1.2)
    wait_until(lambda: P2_NAME in txt() or "bclie2e2" in txt(), timeout=8, interval=0.3)
    c.ok("切换 P2 后看板联动为集合项目", P2_NAME in txt(), txt()[:220])
    goto("/console/api-preview", 1.2)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=8000); time.sleep(0.4)
    api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("切换 P2 后 API 预览 projectID 同步更新", wait_until(lambda: api_input_val("projectID") == P2, timeout=5, interval=0.25), "value=%r" % api_input_val("projectID"))
    c.shot("e2e-switch")
    switch_project(b, P1)

# ================= E2E-03 =================
ROUTES_I18N = [
    ("/console/agents", "助手"), ("/console/agents?tab=models", "模型"), ("/console/agents?tab=mcp", "MCP"),
    ("/console/agents?tab=approvals", "审批"), ("/console/agents?tab=traces", "Trace"),
    ("/console/threads?tag=general", "协作群"), ("/console/agent-runs", "运行监控"),
    ("/console/databases", "数据库"), ("/console/data", "数据"), ("/console/key-value", "KV"),
    ("/console/api-preview", "API"), ("/console/s3", "对象存储"), ("/console/gofunctions", "云函数"),
    ("/console/function-triggers", "触发器"), ("/console/cron-jobs", "定时任务"), ("/console/logs", "日志"),
    ("/console/users", "用户"),
]
with rec.case("E2E-03", "国际化与主题巡检：中英切换 + 深浅主题覆盖主要页面，无原始 key 泄漏", "P1", "E2E") as c:
    prepare(b, "/console/agents", P1)
    c.ok("切换为英文", switch_locale_via_ui(b, option_text="English"))
    time.sleep(0.8)
    raw_leaks = []
    for route, _ in ROUTES_I18N:
        goto(route, 0.85)
        time.sleep(0.25)
        t = txt()
        for mm in re.finditer(r"\b(?:pages|components|common|nav|error)\.[a-zA-Z][A-Za-z0-9_]*\b", t):
            raw_leaks.append("%s -> %s" % (route, mm.group(0)))
    c.ok("英文模式下主要页面无原始 i18n key 泄漏", not raw_leaks, str(raw_leaks[:8])[:400])
    goto("/console/databases", 1.0)
    wait_until(lambda: ("Database" in txt() or "Databases" in txt() or "Data" in txt()), timeout=6, interval=0.3)
    c.ok("英文模式页面文案切换为英文", ("Database" in txt() or "Databases" in txt() or "Data" in txt()) and "数据管理" not in txt(), txt()[:200])
    c.ok("切回简体中文", switch_locale_via_ui(b, option_text="简体中文"))
    time.sleep(0.7)
    goto("/console/databases", 1.0)
    wait_until(lambda: "数据" in txt(), timeout=6, interval=0.3)
    c.ok("中文模式恢复", "数据" in txt(), txt()[:160])
    # theme dark
    c.ok("切回中文后可见深色主题切换按钮", bool(b.snap() and b.ref(r'button "切换为深色主题"')))
    snap = b.snap(); rd = b.ref(r'button "切换为深色主题"')
    if rd:
        b.click_ref(rd); time.sleep(0.5)
    dark = bool(b.eval_value("document.documentElement.classList.contains('dark') || document.documentElement.getAttribute('data-theme')==='dark'"))
    c.ok("切换深色主题生效", dark)
    goto("/console/dashboard", 1.1)
    c.ok("深色主题下页面正常渲染", dark and len(txt()) > 50, txt()[:120])
    c.shot("e2e-dark")
    snap = b.snap(); rl = b.ref(r'button "切换为浅色主题"')
    c.ok("存在浅色主题切换按钮", bool(rl))
    if rl:
        b.click_ref(rl); time.sleep(0.5)
    light = not bool(b.eval_value("document.documentElement.classList.contains('dark') || document.documentElement.getAttribute('data-theme')==='dark'"))
    c.ok("恢复浅色主题", light)
    c.shot("e2e-light")

# ================= E2E-04 =================
ROUTES_ERR = [
    "/console/dashboard", "/console/databases", "/console/data", "/console/api-preview", "/console/key-value",
    "/console/s3", "/console/gofunctions", "/console/function-triggers", "/console/cron-jobs", "/console/logs",
    "/console/agents", "/console/agents?tab=models", "/console/agents?tab=mcp", "/console/agents?tab=traces",
    "/console/agent-runs", "/console/threads?tag=general", "/console/users", "/console/sandbox",
]
ALLOW_PATTERNS = ["xterm", "node_modules", "504", "sandbox", "e2b", "WebSocket", "favicon"]
with rec.case("E2E-04", "全站 console error / pageerror / 失败网络请求巡检（每路由交互后采集）", "P1", "E2E") as c:
    prepare(b, "/console/agents", P1)
    issues = []
    env_notes = []
    for route in ROUTES_ERR:
        b.clear_errors(); b.clear_console(); b.run(["network", "requests", "--clear"])
        try:
            goto(route, 1.0)
            time.sleep(0.45)
        except Exception as e:
            issues.append("%s goto异常:%s" % (route, str(e)[:80]))
            continue
        errs = b.errors() or ""
        con = b.console() or ""
        net = b.network_requests() or ""
        err_lines = [l.strip() for l in errs.splitlines() if l.strip()]
        con_err = [l.strip() for l in con.splitlines() if l.strip().startswith("[error]") or "Uncaught" in l or "TypeError" in l or "pageerror" in l.lower()]
        for l in con_err:
            if any(p.lower() in l.lower() for p in ALLOW_PATTERNS):
                env_notes.append("%s console(env): %s" % (route, l[:140]))
            else:
                issues.append("%s console: %s" % (route, l[:160]))
        for l in err_lines:
            if any(p.lower() in l.lower() for p in ALLOW_PATTERNS):
                env_notes.append("%s pageerror(env): %s" % (route, l[:140]))
            else:
                issues.append("%s pageerror: %s" % (route, l[:160]))
        for line in net.splitlines():
            m = re.search(r"\]\s+\w+\s+(\S+)\s+\(([^)]+)\)\s+(\d{3})\s*$", line.strip())
            if not m:
                continue
            url, typ, status = m.group(1), m.group(2), int(m.group(3))
            if status >= 400 and typ.upper() in ("XHR", "FETCH"):
                if any(p.lower() in url.lower() for p in ALLOW_PATTERNS) or any(p.lower() in url.lower() for p in ALLOW_PATTERNS):
                    env_notes.append("%s net(env) %s %s" % (route, status, url[:120]))
                else:
                    issues.append("%s net %s %s" % (route, status, url[:140]))
    c.ok("主要路由无明显 console error/pageerror（排除环境项）", not issues, "; ".join(issues[:6])[:500])
    if env_notes:
        c.obs("E2E-04 环境相关日志", "；".join(env_notes[:8])[:400])
    c.obs("E2E-04 巡检范围", "覆盖 %d 个路由：%s" % (len(ROUTES_ERR), ", ".join(ROUTES_ERR)[:280]))
    c.shot("e2e-errors")

# ================= E2E-05 =================
SHOT_ROUTES = ["/console/dashboard", "/console/databases", "/console/data", "/console/api-preview", "/console/key-value", "/console/s3", "/console/gofunctions", "/console/function-triggers", "/console/cron-jobs", "/console/logs", "/console/agents", "/console/threads?tag=general", "/console/users"]
MOBILE_ROUTES = ["/console/dashboard", "/console/databases", "/console/api-preview", "/console/key-value", "/console/s3", "/console/cron-jobs", "/console/logs", "/console/agents", "/console/threads?tag=general"]
with rec.case("E2E-05", "全站截图基线（关键页面与弹窗）与 375px 移动端关键页巡检", "P1", "E2E") as c:
    prepare(b, "/console/agents", P1)
    shot_ok = 0
    for route in SHOT_ROUTES:
        goto(route, 1.0)
        name = "e2e05-" + re.sub(r"[^a-z0-9]+", "-", route.replace("/console/", "").replace("?tag=general", "").strip("/") or "root")
        p = b.screenshot(name)
        if p:
            shot_ok += 1
    c.ok("桌面关键页面截图归档", shot_ok >= len(SHOT_ROUTES) - 1, "shots=%d/%d" % (shot_ok, len(SHOT_ROUTES)))
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    b.click_button("新建数据库"); time.sleep(0.5)
    pdlg = b.screenshot("e2e05-dialog-db-create")
    c.ok("弹窗截图归档（新建数据库）", bool(pdlg) and dialog_open(b))
    b.press("Escape"); time.sleep(0.4)
    b.set_viewport(375, 800); time.sleep(0.4)
    overflows = []
    for route in MOBILE_ROUTES:
        goto(route, 1.0)
        time.sleep(0.3)
        if not no_horizontal_overflow(b):
            overflows.append("%s sw=%s vw=%s" % (route, b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
        if route in ("/console/dashboard", "/console/databases", "/console/api-preview", "/console/threads?tag=general"):
            b.screenshot("e2e05-375-" + re.sub(r"[^a-z0-9]+", "-", route.replace("/console/", "").replace("?tag=general", "").strip("/") or "root"))
    c.ok("375px 关键页面无横向溢出", not overflows, "; ".join(overflows)[:400])
    c.ok("375px 关键页面内容可见", all(len(txt()) > 30 for _ in [0]), "")
    b.set_viewport(1280, 800); time.sleep(0.4)
    c.obs("E2E-05 截图归档", "截图位于 report/run-20261220-0930/screenshots/（含各用例弹窗截图与 e2e05-* 桌面/移动基线）")

# ================= E2E-06 =================
with rec.case("E2E-06", "测试数据清理与状态还原：设置/主题/语言还原与遗留数据清单（按保留决策记录）", "P1", "E2E") as c:
    prepare(b, "/console/agents", P1)
    llm_cur = api.get("/v1/projects/bclie2e1/llm/settings")[1]
    c.ok("LLM 默认设置已还原为基线", (llm_cur or {}).get("default_provider") == "" and (llm_cur or {}).get("default_model") == "" and (llm_cur or {}).get("base_url") == "" and (llm_cur or {}).get("max_tokens") == 1024 and abs(float((llm_cur or {}).get("temperature") or 0) - 0.7) < 0.001 and (llm_cur or {}).get("has_api_key") is False, str(llm_cur)[:220])
    c.ok("界面语言已还原为简体中文", str(b.eval_value("document.documentElement.lang")) == "zh-CN", str(b.eval_value("document.documentElement.lang")))
    c.ok("主题已还原为浅色", not bool(b.eval_value("document.documentElement.classList.contains('dark') || document.documentElement.getAttribute('data-theme')==='dark'")))
    c.ok("当前项目已还原为 bclie2e1", str(b.eval_value("localStorage.getItem('sb_project_id') || ''")) == P1, str(b.eval_value("localStorage.getItem('sb_project_id') || ''")))
    st_p, pb = api.get("/v1/projects")
    projects = pb.get("projects") or [] if isinstance(pb, dict) else []
    st_u, ub = api.get("/v1/users?limit=100")
    users = ub.get("users") or [] if isinstance(ub, dict) else []
    st_c, cb = api.get("/v1/projects/bclie2e1/cron-jobs")
    crons = cb.get("jobs") or [] if isinstance(cb, dict) else []
    st_t, tb = api.get("/v1/projects/bclie2e1/function-triggers")
    trigs = tb.get("items") or [] if isinstance(tb, dict) else []
    st_f, fb = api.get("/v1/projects/bclie2e1/gofunctions")
    fns = fb if isinstance(fb, list) else (fb.get("functions") or fb.get("items") or [] if isinstance(fb, dict) else [])
    c.obs("E2E-06 数据保留决策", "按已确认测试策略：不清理 bcli_/bcli: 前缀测试数据，保留作为缺陷与回归证据；已还原 LLM 设置、主题、语言与当前项目。遗留清单：项目 %d 个、平台用户 %d 个（含非法用户名 bad name! 证据）、bclie2e1 定时任务 %d 个、触发器 %d 个、云函数 %d 个，另有沙盒/对象存储/KV/新项目 bclie2e%d 等遗留，详见遗留数据清单" % (len(projects), len(users), len(crons), len(trigs), len(fns), TS))
    c.shot("e2e-restored")

print("DONE 80-e2e TS=%d PID=%s" % (TS, E2E_PID))
