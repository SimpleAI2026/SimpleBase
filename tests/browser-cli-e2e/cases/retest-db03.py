#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec)
DB_NAME = "bcli_sql_tmp"

def open_modal_ok(name):
    ok, _, err = b.click_button(name)
    time.sleep(0.45)
    return ok and dialog_open(b), err

def click_last_dialog_button(label):
    snap = dialog_snapshot(b)
    lines = [l for l in snap.splitlines() if ('button "' + label + '"') in l]
    for line in reversed(lines):
        if "disabled" in line:
            continue
        m = re.search(r"ref=(e\d+)", line)
        if m:
            ok, _, _ = b.click_ref("@" + m.group(1))
            if ok:
                time.sleep(0.45)
                return True
    return dialog_click(b, label, wait=0.45, timeout=3)

with rec.case("DB-03", "新建 SQL 库→查看→删除（空项目）（重测）", "P0", "DB") as c:
    # clean any stale same-name test db left by a failed earlier run
    st, body = api.get("/v1/projects/%s/databases" % P3)
    stale = next((d for d in (body.get("databases") or []) if d.get("name") == DB_NAME), None) if isinstance(body, dict) else None
    if stale:
        api.delete("/v1/projects/%s/databases/%s" % (P3, stale["id"]))
    prepare(b, "/console/agents", P1)
    c.ok("切换到空项目 bclie2e3", switch_project(b, P3), str(b.eval_value("localStorage.getItem('sb_project_id')")))
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.5)
    ok, err = open_modal_ok("新建数据库")
    c.ok("打开新建数据库弹窗", ok, err)
    click_js_exact(b, "SQL 数据"); time.sleep(0.25)
    b.fill_sel("#db-name", DB_NAME); time.sleep(0.25)
    clear_toasts(b)
    click_last_dialog_button("确定")
    created = wait_until(lambda: DB_NAME in b.read(), timeout=8, interval=0.4)
    c.ok("创建后出现在列表", bool(created), (b.read()[-400:] + " | toasts=" + str(toasts(b))))
    c.ok("创建成功有 toast 或列表更新", any("成功" in t for t in toasts(b)) or bool(created), str(toasts(b)))
    st, body = api.get("/v1/projects/%s/databases" % P3)
    db = next((d for d in (body.get("databases") or []) if d.get("name") == DB_NAME), None) if isinstance(body, dict) else None
    c.ok("API 确认数据库存在", bool(db), str(body)[:300])
    c.shot("db-created")
    clear_toasts(b)
    opened = False
    for _ in range(3):
        if "SQL 工作台 · " + DB_NAME in b.snap():
            opened = True
            break
        row_click(b, DB_NAME, "SQL")
        opened = bool(wait_until(lambda: "SQL 工作台 · " + DB_NAME in b.snap(), timeout=3, interval=0.25))
        if opened:
            break
        time.sleep(0.6)
    c.ok("打开新建 SQL 库工作台", bool(opened), b.snap()[:300])
    b.click_button("关闭"); time.sleep(0.4)
    b.goto("/console/databases", wait_ms=900); time.sleep(0.5)
    clicked = row_click(b, DB_NAME, "删除"); time.sleep(0.4)
    c.ok("删除入口可点击", clicked)
    if dialog_open(b):
        dt = dialog_text(b)
        c.ok("出现删除二次确认", "确认" in dt or "不可撤销" in dt, dt[:200])
        okc = confirm_dialog_ok(b)
        c.ok("确认删除弹窗", okc)
    gone = wait_until(lambda: DB_NAME not in b.read(), timeout=8, interval=0.4)
    c.ok("删除后列表移除", bool(gone), b.read()[-400:])
    st2, body2 = api.get("/v1/projects/%s/databases" % P3)
    names = [d.get("name") for d in (body2.get("databases") or [])] if isinstance(body2, dict) else []
    c.ok("API 确认数据库已删除", DB_NAME not in names, str(names))
    c.shot("db-deleted")
    switch_project(b, P1)
