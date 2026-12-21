#!/usr/bin/env python3
import os, sys, re, time, json, datetime
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
from common import switch_project

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
P1_NAME = "BCLI E2E 主项目"
# 后端项目 ID 校验 ^[A-Za-z0-9-]{8}$，UI 输入框 maxlength=8，必须使用 8 位 ID
E2E_PID = "e2e%05d" % TS
E2E_NAME = "BCLI E2E 链路 %d" % TS
LOG_KEY = "bcli:e2e_kv_%d" % TS
S3_KEY = "bcli_e2e_s3_%d.txt" % TS
FULL_PERMS = ["database:read", "database:write", "database:admin", "project:admin", "llm:invoke"]

def goto(path, wait=1.0):
    b.goto(path, wait_ms=int(wait * 1000))
    time.sleep(0.3)

def txt():
    return body_text(b)

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

def dialog_click(label, wait=0.45):
    return click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); })()" % json.dumps(label), wait)

def api_input_val(ph):
    return b.eval_value("(document.querySelector('input[placeholder=%s]')?.value ?? null)" % json.dumps(ph))

def api_search(q):
    b.fill_sel('input[placeholder="搜索端点"]', q)
    time.sleep(0.5)

def api_select(method, path):
    needle = (method + " " + path).lower()
    api_search(needle)
    time.sleep(0.25)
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
    time.sleep(0.3)
    api_search("")
    time.sleep(0.4)
    return ok

def api_response_text():
    v = b.eval_value("(() => { const ps=[...document.querySelectorAll('p')].filter(p => /^响应 · /.test((p.innerText||'').trim())); return ps.length ? ps[0].parentElement.innerText : ''; })()")
    return v or ""

def select_ds(label_part):
    b.snap()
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

with rec.case("E2E-01", "主链路：新建项目→SQL库/表/数据→数据浏览→API预览→云函数试跑→触发器/定时任务→对象存储→KV→日志（修正 8 位项目 ID）", "P0", "E2E") as c:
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
    time.sleep(1.5)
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
    c.ok("创建 SQL 数据库 bcli_e2e_db", st_d in (200, 201) and bool(DID), "status=%s id=%s body=%s" % (st_d, DID, str(db)[:140]))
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
    st_tr, trb = api.post("/v1/projects/%s/function-triggers" % E2E_PID, {"kind": "record_change", "target": "bcli_e2e_items", "events": ["create"], "filter": 'bcli_tag="e2e"', "func_file": "bcli_e2e_fn", "func_export": "Hello"}, token=KEY)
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
    goto("/console/databases", 1.0)
    wait_until(lambda: "bcli_e2e_db" in txt(), timeout=6, interval=0.3)
    c.contains("数据库页展示 bcli_e2e_db", "bcli_e2e_db", txt())
    goto("/console/data", 1.1)
    c.ok("数据浏览选择 SQL 表 bcli_e2e_items", select_ds("bcli_e2e_items"))
    wait_until(lambda: detail_rows() == 2, timeout=5, interval=0.3)
    dtxt = txt()
    c.ok("数据浏览展示 2 行与数据内容", detail_rows() == 2 and "e2e-one" in dtxt and "e2e-two" in dtxt, "rows=%s" % detail_rows())
    goto("/console/api-preview", 1.0)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=6000); time.sleep(0.3)
    c.ok("API 预览选择 GET databases 端点", api_select("GET", "/v1/projects/{projectID}/databases"))
    b.click_button("发送请求"); time.sleep(0.3)
    got_resp = wait_until(lambda: "响应 · 200" in api_response_text(), timeout=6, interval=0.3)
    c.ok("API 预览调用返回 200 且包含新库", bool(got_resp) and "bcli_e2e_db" in api_response_text(), api_response_text()[:260])
    goto("/console/gofunctions", 1.0)
    wait_until(lambda: any("bcli_e2e_fn.go" in r for r in fn_rows()), timeout=6, interval=0.3)
    c.ok("云函数列表展示 bcli_e2e_fn.go", any("bcli_e2e_fn.go" in r for r in fn_rows()), " | ".join(fn_rows())[:240])
    row_btn = "(() => { const row=[...document.querySelectorAll('tbody tr')].find(r=>(r.innerText||'').includes('bcli_e2e_fn.go')); if(!row) return null; return [...row.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='测试'); })()"
    c.ok("点击云函数测试按钮", click_expr(row_btn, 0.6))
    wait_until(lambda: dialog_open(b) and dialog_title(b) == "测试 · bcli_e2e_fn.go", timeout=6, interval=0.25)
    time.sleep(0.6)
    c.contains("测试弹窗展示导出函数 Hello", "Hello", dialog_text(b))
    b.fill_sel("[role=dialog] textarea", '{"name":"E2E-UI"}'); time.sleep(0.25)
    clear_toasts(b)
    dialog_click("发送请求", 0.4)
    ui_resp = wait_until(lambda: ("E2E-UI" in dialog_text(b) and "200" in dialog_text(b)), timeout=6, interval=0.3)
    c.ok("云函数 UI 试跑返回 hello E2E-UI", bool(ui_resp), dialog_text(b)[-350:])
    b.press("Escape"); time.sleep(0.35)
    goto("/console/function-triggers", 0.9)
    wait_until(lambda: "record_change" in txt(), timeout=6, interval=0.3)
    tt = txt()
    c.ok("触发器列表展示目标表与云函数", "bcli_e2e_items" in tt and "bcli_e2e_fn" in tt and "Hello" in tt, tt[:400])
    goto("/console/cron-jobs", 0.9)
    wait_until(lambda: "bcli_e2e_cron" in txt(), timeout=6, interval=0.3)
    c.ok("定时任务列表展示 bcli_e2e_cron", "bcli_e2e_cron" in txt() and "bcli_e2e_fn" in txt(), txt()[:400])
    goto("/console/s3", 1.0)
    wait_until(lambda: S3_KEY in txt(), timeout=6, interval=0.3)
    c.contains("对象存储列表展示上传对象", S3_KEY, txt())
    goto("/console/key-value", 1.0)
    if LOG_KEY not in txt():
        b.snap()
        ref = b.ref(r'textbox "按 key 匹配')
        if ref:
            b.fill_sel(ref, LOG_KEY); time.sleep(0.3)
            b.click_button("刷新"); time.sleep(0.8)
    wait_until(lambda: LOG_KEY in txt() or "e2e-value" in txt(), timeout=6, interval=0.3)
    c.ok("KV 页面展示写入键值", LOG_KEY in txt() or "e2e-value" in txt(), txt()[:400])
    goto("/console/logs", 1.0)
    wait_until(lambda: "已加载" in txt(), timeout=7, interval=0.3)
    m = re.search(r"已加载\s*(\d+)\s*条", txt())
    c.ok("日志管理加载到链路日志", bool(m) and int(m.group(1)) > 0, "loaded=%s" % (m.group(1) if m else None))
    c.shot("e2e-chain")
    fx2 = load_fixtures(); fx2["e2e_project"] = {"id": E2E_PID, "name": E2E_NAME, "key": KEY, "db_id": DID, "s3_key": S3_KEY, "kv_key": LOG_KEY, "function": "bcli_e2e_fn"}; save_fixtures(fx2)
    # restore current project to P1 (matching E2E-06 restore observation)
    switch_project(b, P1)

print("DONE retest-e2e01 TS=%d PID=%s" % (TS, E2E_PID))
