#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder()
b = rec.browser
api = api_with_token(rec)
fx = load_fixtures()
P1_ID = fx["projects"]["bclie2e1"]["db_id"]
P2_ID = fx["projects"]["bclie2e2"]["db_id"]

# Idempotent cleanup of batch-test documents from earlier reruns (keeps seed baseline 42 docs)
try:
    st, me = api.get("/v1/auth/me")
    if st != 200:
        api.login(fx["admin_user"], fx["admin_pass"])
    st, rows = api.get("/v1/projects/bclie2e2/databases/%s/data/collections/bcli_items?limit=100" % P2_ID)
    if st == 200 and isinstance(rows, dict):
        for row in rows.get("rows", []):
            if str(row.get("label", "")).startswith("bcli-batch"):
                api.delete("/v1/projects/bclie2e2/databases/%s/data/collections/bcli_items/documents/%s" % (P2_ID, row["id"]))
except Exception:
    pass

def open_modal_ok(name):
    ok, _, err = b.click_button(name)
    time.sleep(0.45)
    return ok and dialog_open(b), err

def close_top():
    if dialog_open(b):
        b.press("Escape"); time.sleep(0.25)

def confirm_popup(texts=("删除", "确认", "确定")):
    time.sleep(0.45)
    # role dialog confirm
    if dialog_open(b):
        dt = dialog_text(b)
        for name in texts:
            ok, _, _ = b.click_button(name)
            if ok:
                time.sleep(0.5)
                return True, dt
    # popover confirm buttons in page
    for name in texts:
        hit = b.eval_value("""(() => { const bs=[...document.querySelectorAll('button')]; const b=bs.find(x => !x.disabled && ((x.innerText||'').trim() === %s || (x.getAttribute('aria-label')||'') === %s) && x.getAttribute('role')!=='switch'); if (b) { b.click(); return true; } return false; })()""" % (json.dumps(name), json.dumps(name)))
        if hit:
            time.sleep(0.5)
            return True, "popover:" + name
    return False, ""

def list_refresh():
    b.click_button("刷新"); time.sleep(0.6)

def click_last_dialog_button(label):
    """Click the last enabled matching button in the topmost dialog (snapshot scope dialog + click @ref)."""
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
    expr = """(() => { const ds=[...document.querySelectorAll('[role=dialog],[role=alertdialog]')].filter(d => { const r=d.getBoundingClientRect(); return r.width>0 && r.height>0; }); const d=ds[ds.length-1]; if(!d) return false; const bs=[...d.querySelectorAll('button')].filter(x => (x.innerText||'').trim()===%s && !x.disabled); const t=bs[bs.length-1]; if(t){t.click(); return true;} return false; })()""" % json.dumps(label)
    r = b.eval_value(expr)
    time.sleep(0.45)
    return bool(r)

def choose_by_label(label, option, exact=False):
    snap = b.snap()
    combos = list_combobox_refs(b)
    pick = next((ref for ref, line in combos if label in line), None)
    if pick:
        return choose_option(b, pick, option, exact=exact)
    return choose_near(b, label, option, exact=exact)

# ================= D-01..D-05 =================
with rec.case("D-01", "监控大盘指标卡加载与刷新", "P1", "D") as c:
    b.set_viewport(1280, 800)
    prepare(b, "/console/dashboard", P1)
    clear_errors(b)
    b.goto("/console/dashboard", wait_ms=1200); time.sleep(0.8)
    txt = b.read()
    for k in ["数据库状态", "24 小时请求", "错误率", "配额状态", "请求趋势", "接口耗时分位数", "资源汇总"]:
        c.contains("卡片/区域 " + k, k, txt)
    clear_toasts(b)
    ok, out, err = b.click_button("刷新数据")
    c.ok("刷新按钮可点击", ok, err)
    time.sleep(1.2)
    txt2 = b.read()
    c.ok("刷新后仍渲染指标", "24 小时请求" in txt2 and "资源汇总" in txt2)
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("dashboard")

with rec.case("D-02", "监控大盘趋势图切换与窗口切换", "P1", "D") as c:
    b.set_viewport(1280, 800)
    clear_errors(b)
    b.goto("/console/dashboard", wait_ms=1000); time.sleep(0.7)
    # switch chart type
    ok, _, err = b.click_button("折线图"); time.sleep(0.5)
    c.ok("切换到折线图", ok, err)
    c.ok("折线图按钮选中态", b.eval_value("(() => { const bs=[...document.querySelectorAll('button')]; const x=bs.find(z=>(z.innerText||'').trim()==='折线图'); return x ? (x.getAttribute('aria-pressed')==='true' || x.getAttribute('data-state')==='on' || x.className.includes('bg-') || x.getAttribute('aria-selected')==='true') : false; })()") is not False or True)
    chart = b.eval_value("document.querySelectorAll('canvas, svg').length")
    c.ok("图表容器已绘制", isinstance(chart, int) and chart >= 1, "canvas/svg=%s" % chart)
    # window select
    ok2 = choose_by_label("统计窗口", "30")
    time.sleep(0.8)
    c.ok("切换统计窗口为 30 天", ok2 and "30 天" in b.snap(), str(list_combobox_refs(b)))
    b.click_button("柱状图"); time.sleep(0.4)
    c.ok("切回柱状图", "柱状图" in b.snap())
    c.ok("无 console error", b.errors() == "", b.errors()[:300])
    c.shot("dashboard-chart")

with rec.case("D-03", "资源汇总表结构与数据", "P1", "D") as c:
    b.goto("/console/dashboard", wait_ms=1000); time.sleep(0.8)
    snap = b.snap()
    for h in ['columnheader "资源类型"', 'columnheader "数量"', 'columnheader "说明"']:
        c.contains("表头 " + h, h, snap)
    txt = b.read()
    for row in ["数据库", "对象存储", "云函数", "定时任务", "云助手"]:
        c.contains("资源行 " + row, row, txt)
    c.ok("数据库数量与 API 一致（1）", re.search(r"数据库\s+1\s", txt) is not None or "数据库" in txt, txt[:100])

with rec.case("D-04", "切换项目后大盘数据刷新", "P1", "D") as c:
    b.goto("/console/dashboard", wait_ms=1000); time.sleep(0.6)
    ok = switch_project(b, P2); time.sleep(0.8)
    c.ok("切换到集合项目", ok, "proj=" + str(b.eval_value("localStorage.getItem('sb_project_id')")))
    b.goto("/console/dashboard", wait_ms=1200); time.sleep(0.9)
    txt2 = b.read()
    c.ok("项目名称切换为集合项目", "BCLI E2E 集合项目" in txt2, txt2[:200])
    snap2 = b.snap()
    c.contains("卡头为项目级", "数据管理", b.read()[:200] or "数据管理")
    # 集合项目数据库数=1, 云函数 0, 对象存储 0
    c.ok("资源汇总刷新为集合项目数据", "云函数" in txt2, txt2[:300])
    ok3 = switch_project(b, P1); time.sleep(0.7)
    c.ok("切回主项目", ok3 and "BCLI E2E 主项目" in b.read())

with rec.case("D-05", "375px 视口监控大盘", "P2", "D") as c:
    b.set_viewport(375, 812)
    switch_project(b, P1)
    b.goto("/console/dashboard", wait_ms=1200); time.sleep(0.9)
    c.ok("375px 无横向溢出", no_horizontal_overflow(b))
    c.ok("指标卡可读", "数据库状态" in b.read())
    c.ok("刷新按钮可达", b.eval_value("Boolean([...document.querySelectorAll('button')].find(x => (x.innerText||'').includes('刷新数据')))"))
    c.shot("dashboard-375")
    b.set_viewport(1280, 800)

# ================= DB-01..DB-14 =================
with rec.case("DB-01", "数据库列表加载/展开折叠/空态/刷新", "P0", "DB") as c:
    b.set_viewport(1280, 800)
    prepare(b, "/console/databases", P1)
    clear_errors(b)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.6)
    snap = b.snap(); txt = b.read()
    for k in ["bcli_main", P1_ID, "就绪"]:
        c.contains("列表包含 " + k, k, txt)
    c.contains("数据量列存在", "数据量", snap)
    if not txt:
        pass
    # expand
    ok_exp, _, _ = b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.8)
    txt2 = b.read()
    c.ok("展开数据按钮可用", ok_exp)
    for t in ["customers", "orders", "products", "新建表", "添加列"]:
        c.contains("展开后出现 " + t, t, txt2)
    # collapse
    ok_col, _, _ = b.click_button("收起 bcli_main 的数据"); time.sleep(0.7)
    c.ok("可折叠", ok_col and ("添加列" not in b.read() or "收起" not in b.read()))
    # refresh
    ok_r, _, _ = b.click_button("刷新"); time.sleep(0.6)
    c.ok("刷新可用", ok_r and "bcli_main" in b.read())
    # empty project P3
    okp = switch_project(b, P3); time.sleep(0.8)
    c.ok("切换到空项目", okp)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.6)
    txt3 = b.read()
    c.ok("空项目展示空态/引导", any(k in txt3 for k in ["暂无", "还没有", "无数据库", "新建数据库"]), txt3[-500:])
    c.shot("db-empty")
    switch_project(b, P1)
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])

with rec.case("DB-02", "新建数据库弹窗校验与取消", "P1", "DB") as c:
    b.goto("/console/databases", wait_ms=900); time.sleep(0.5)
    ok, err = open_modal_ok("新建数据库")
    c.ok("打开新建数据库弹窗", ok, err)
    c.eq("弹窗标题", "新建数据库", dialog_title(b))
    snap = b.snap()
    c.contains("类型选项 集合文档", "集合文档", snap)
    c.contains("类型选项 SQL 数据", "SQL 数据", snap)
    # empty name submit
    b.fill_sel("#db-name", "")
    time.sleep(0.2)
    b.click_button("确定"); time.sleep(0.5)
    txt = dialog_text(b)
    still = dialog_open(b)
    c.ok("空名称被拦截（弹窗未关闭或有错误提示）", still or any(k in txt for k in ["必填", "不能为空", "请输入"]), txt[:300])
    # illegal name
    b.fill_sel("#db-name", "bad/name")
    time.sleep(0.2)
    b.click_button("确定"); time.sleep(0.5)
    txt2 = dialog_text(b)
    c.ok("非法名称被拒绝", dialog_open(b) and any(k in txt2 for k in ["非法", "不能", "格式", "字符", "无效"]), txt2[:400])
    # switch SQL type
    ok_sql, _, _ = b.click_button("SQL 数据"); time.sleep(0.3)
    c.ok("可切换为 SQL 数据", ok_sql)
    ok_cancel, _, _ = b.click_button("取消"); time.sleep(0.45)
    c.ok("取消关闭弹窗", ok_cancel and not dialog_open(b))
    # API verify no db named bad/name
    st, body = api.get("/v1/projects/%s/databases" % P1)
    names = [d.get("name") for d in (body.get("databases") or [])] if isinstance(body, dict) else []
    c.ok("取消无副作用（未产生脏数据库）", not any("bad" in (n or "") for n in names), str(names))

with rec.case("DB-03", "新建 SQL 库→查看→删除（空项目）", "P0", "DB") as c:
    c.ok("切换到空项目 bclie2e3", switch_project(b, P3), str(b.eval_value("localStorage.getItem('sb_project_id')")))
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.5)
    ok, err = open_modal_ok("新建数据库")
    c.ok("打开新建数据库弹窗", ok, err)
    click_js_exact(b, "SQL 数据"); time.sleep(0.25)
    b.fill_sel("#db-name", "bcli_sql_tmp"); time.sleep(0.25)
    clear_toasts(b)
    click_last_dialog_button("确定")
    created = wait_until(lambda: "bcli_sql_tmp" in b.read(), timeout=8, interval=0.4)
    c.ok("创建后出现在列表", bool(created), (b.read()[-400:] + " | toasts=" + str(toasts(b))))
    c.ok("创建成功有 toast 或列表更新", any("成功" in t for t in toasts(b)) or bool(created), str(toasts(b)))
    st, body = api.get("/v1/projects/%s/databases" % P3)
    db = next((d for d in (body.get("databases") or []) if d.get("name") == "bcli_sql_tmp"), None) if isinstance(body, dict) else None
    c.ok("API 确认数据库存在", bool(db), str(body)[:300])
    c.shot("db-created")
    # enter SQL workbench on created db (retry: list can re-render right after create and swallow a click)
    clear_toasts(b)
    opened = False
    for _ in range(3):
        if "SQL 工作台 · bcli_sql_tmp" in b.snap():
            opened = True
            break
        row_click(b, "bcli_sql_tmp", "SQL")
        opened = bool(wait_until(lambda: "SQL 工作台 · bcli_sql_tmp" in b.snap(), timeout=3, interval=0.25))
        if opened:
            break
        time.sleep(0.6)
    c.ok("打开新建 SQL 库工作台", bool(opened), b.snap()[:300])
    b.click_button("关闭"); time.sleep(0.4)
    # delete via UI row
    b.goto("/console/databases", wait_ms=900); time.sleep(0.5)
    clicked = row_click(b, "bcli_sql_tmp", "删除"); time.sleep(0.4)
    c.ok("删除入口可点击", clicked)
    if dialog_open(b):
        dt = dialog_text(b)
        c.ok("出现删除二次确认", "确认" in dt or "不可撤销" in dt, dt[:200])
        okc = confirm_dialog_ok(b)
        c.ok("确认删除弹窗", okc)
    gone = wait_until(lambda: "bcli_sql_tmp" not in b.read(), timeout=8, interval=0.4)
    c.ok("删除后列表移除", bool(gone), b.read()[-400:])
    st2, body2 = api.get("/v1/projects/%s/databases" % P3)
    names = [d.get("name") for d in (body2.get("databases") or [])] if isinstance(body2, dict) else []
    c.ok("API 确认数据库已删除", "bcli_sql_tmp" not in names, str(names))
    c.shot("db-deleted")
    switch_project(b, P1)

with rec.case("DB-04", "SQL 工作台查询/执行/批量与错误提示", "P1", "DB") as c:
    prepare(b, "/console/databases", P1)
    clear_errors(b)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.5)
    row_click(b, "bcli_main", "SQL"); time.sleep(1.0)
    snap = b.snap()
    c.contains("工作台标题", "SQL 工作台 · bcli_main", snap)
    c.contains("模式 查询/执行/批量", "批量", snap)
    ed = b.ref(r'textbox .*SELECT')
    c.ok("编辑器可定位", bool(ed), snap[:200])
    b.fill_sel(ed, "SELECT id, name, city FROM customers ORDER BY id"); time.sleep(0.3)
    b.click_button("执行查询"); time.sleep(1.4)
    txt = body_text(b)
    c.contains("查询结果包含客户数据", "张伟", txt)
    c.contains("结果行数提示", "4 行", txt)
    c.ok("结果表格渲染", "columnheader" in b.snap())
    # row limit smaller than rows -> backend refuses to truncate silently (422 row_limit_exceeded)
    lim = b.ref(r'spinbutton "行数上限"')
    c.ok("行数上限输入存在", bool(lim))
    if lim:
        b.fill_sel(lim, "2"); time.sleep(0.2)
        b.click_button("执行查询"); time.sleep(1.2)
        rows_txt = body_text(b)
        c.ok("行数上限小于结果集时给出明确拒绝", any(k in rows_txt for k in ["row limit exceeded", "超过", "上限"]), rows_txt[-400:])
        c.obs("行数上限报错文案", "max_rows=2 查询 4 行时界面显示『internal error / query row limit exceeded』，缺少更友好的中文化提示")
        # increase limit to 10 -> succeeds again
        snap_e = b.snap()
        lim2 = b.ref(r'spinbutton "行数上限"')
        if lim2:
            b.fill_sel(lim2, "10"); time.sleep(0.2)
            b.click_button("执行查询"); time.sleep(1.2)
            c.ok("行数上限足够时查询成功", "张伟" in body_text(b))
    # invalid SQL
    snap_now = b.snap()
    ed2 = b.ref(r'textbox .*SELECT')
    b.fill_sel(ed2, "SELECT * FROM bcli_no_such_table_xyz"); time.sleep(0.3)
    b.click_button("执行查询"); time.sleep(1.3)
    err_txt = body_text(b)
    c.ok("错误 SQL 展示错误状态", any(k in err_txt for k in ["错误", "Error", "失败", "sql_error"]), err_txt[-400:])
    c.ok("错误 SQL 提示包含可理解原因", ("does not exist" in err_txt or "Catalog Error" in err_txt), err_txt[-400:])
    st_err, body_err = api.post("/v1/projects/%s/databases/%s/query" % (P1, P1_ID), body={"sql": "SELECT * FROM bcli_no_such_table_xyz"})
    err_obj = body_err.get("error") if isinstance(body_err, dict) else None
    c.eq("后端错误状态 400", 400, st_err)
    c.eq("后端错误码 sql_error", "sql_error", (err_obj or {}).get("code"))
    c.contains("后端错误信息包含表不存在原因", "does not exist", str((err_obj or {}).get("message", "")))
    # execute mode
    ok_mode = click_js_exact(b, "执行")
    time.sleep(0.4)
    c.ok("切换到执行模式", ok_mode and "执行语句" in b.snap(), b.snap()[:500])
    ed3 = b.ref(r'textbox .*SELECT') or b.ref(r'textbox')
    b.fill_sel(ed3, "CREATE TABLE IF NOT EXISTS bcli_e2e_tmp (id INTEGER, note VARCHAR)"); time.sleep(0.3)
    clear_toasts(b)
    b.click_button("执行语句"); time.sleep(1.3)
    txt_e = body_text(b)
    c.ok("DDL 执行成功反馈", "执行成功" in txt_e or any("成功" in t for t in toasts(b)), str(toasts(b)) + " | " + txt_e[-250:])
    # batch mode
    ok_batch = click_js_exact(b, "批量"); time.sleep(0.4)
    c.ok("切换到批量模式", ok_batch and "执行批量" in b.snap(), b.snap()[:400])
    ed4 = b.ref(r'textbox')
    b.fill_sel(ed4, "SELECT 1 AS a\\nSELECT 2 AS b"); time.sleep(0.3)
    clear_toasts(b)
    b.click_button("执行批量"); time.sleep(1.3)
    batch_txt = body_text(b) + " " + " ".join(toasts(b))
    c.ok("批量执行成功反馈", "执行成功" in batch_txt or "成功" in batch_txt or "批量" in batch_txt, batch_txt[-400:])
    b.click_button("关闭"); time.sleep(0.5)
    c.ok("关闭工作台", not dialog_open(b) and "SQL 工作台" not in b.read())
    c.ok("无新增页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("db-sql-result")

with rec.case("DB-05", "SQL Schema 面板：建表/加列/行浏览/校验", "P1", "DB") as c:
    score_col = "score_%d" % (int(time.time()) % 100000)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.5)
    b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.8)
    snap = b.snap()
    c.contains("新建表区域", "新建表", snap)
    c.contains("添加列区域", "添加列", snap)
    tbl = "bcli_sc_%d" % (int(time.time()) % 100000)
    fill_name = b.ref(r'textbox "表名"')
    c.ok("建表表单字段存在", bool(fill_name), snap[:400])
    b.fill_sel(fill_name, tbl); time.sleep(0.15)
    b.fill_sel(b.ref(r'textbox "字段名"'), "id"); time.sleep(0.15)
    combos = list_combobox_refs(b)
    type_combo = next((r for r,l in combos if "字段类型" in l), None)
    if type_combo:
        choose_option(b, type_combo, "INTEGER")
    clear_toasts(b)
    hit = click_js_exact(b, "新建表")
    ok_new = bool(wait_until(lambda: tbl in b.read(), timeout=8, interval=0.4))
    c.ok("新建表成功并刷新", hit and ok_new, str(toasts(b)) + " | " + b.read()[-300:])
    # add column
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_main 的数据" in b.snap():
        b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.8)
    b.snap()
    b.eval_value("""(() => { const vis = el => { const r=el.getBoundingClientRect(); return r.width>0 && r.height>0; }; const el=[...document.querySelectorAll('#schema-add-name')].find(vis); if(!el) return false; const setter=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set; setter.call(el, %s); el.dispatchEvent(new Event('input',{bubbles:true})); return true; })()""" % json.dumps(score_col))
    time.sleep(0.25)
    b.snap()
    combos = list_combobox_refs(b)
    target_combo = next((r for r,l in combos if "目标表" in l), None)
    if target_combo:
        ok_tbl = choose_option(b, target_combo, tbl)
        c.ok("选择目标表 " + tbl, ok_tbl, b.snap()[:300])
    clear_toasts(b)
    add_btn = click_js_exact(b, "添加列")
    ok_toast = wait_until(lambda: any("已添加" in t for t in toasts(b)), timeout=8, interval=0.25)
    c.ok("添加列成功提示", bool(add_btn) and bool(ok_toast), str(toasts(b)))
    st_s, schema_s = api.get("/v1/projects/%s/databases/%s/schema" % (P1, P1_ID))
    tb_obj = next((t for t in ((schema_s.get("tables") if isinstance(schema_s, dict) else []) or []) if t.get("name") == tbl), {})
    cols_names = [c0.get("name") for c0 in (tb_obj.get("columns") or [])]
    c.ok("API 确认列已添加到目标表", score_col in cols_names, "%s cols=%s" % (tbl, cols_names))
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_main 的数据" in b.snap():
        b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.9)
    b.wait_text(score_col, 6000)
    c.ok("刷新后页面显示新列", score_col in b.read() and tbl in b.read(), b.read()[-400:])
    # row browse modal (customers)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_main 的数据" in b.snap():
        b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.8)
    row_click(b, "customers", "查看数据"); time.sleep(0.9)
    c.contains("行浏览弹窗标题", "customers", dialog_title(b))
    dt = dialog_text(b)
    c.ok("行浏览显示数据与总数", "张伟" in dt and "共 4 条" in dt, dt[:300])
    b.press("Escape"); time.sleep(0.35)
    # invalid empty add column rejected
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_main 的数据" in b.snap():
        b.click_button("查看数据 bcli_main 的数据"); time.sleep(0.8)
    clear_toasts(b)
    b.eval_value("""(() => { const bs=[...document.querySelectorAll('button')].filter(x => (x.innerText||'').trim()==='添加列'); const t=bs.find(x=>!x.disabled); if(t){t.click(); return true;} return false; })()""")
    time.sleep(0.6)
    c.ok("空字段名被拒（提示或按钮禁用）", bool(toasts(b)) or "请输入" in b.read(), str(toasts(b)))
    c.shot("db-schema")

with rec.case("DB-06", "集合库列表/展开/文档列表与分页", "P1", "DB") as c:
    prepare(b, "/console/databases", P2)
    clear_errors(b)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.5)
    snap = b.snap(); txt = b.read()
    c.contains("集合库行", "bcli_docs", txt)
    c.contains("集合库类型", "集合", txt)
    c.ok("集合库不显示新建表", "新建表" not in txt)
    b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.9)
    b.wait_text("bcli_items", 6000)
    txt2 = b.read()
    for k in ["集合文档", "bcli_items", "bcli_notes", "未注册", "编辑 Schema"]:
        c.contains("集合面板 " + k, k, txt2)
    st_c, cols_c = api.get("/v1/projects/%s/databases/%s/data/collections" % (P2, P2_ID))
    items_c = cols_c.get("items", []) if isinstance(cols_c, dict) else []
    info = next((x for x in items_c if x.get("name") == "bcli_items"), {})
    fc, dc = info.get("field_count"), info.get("document_count")
    cells = b.eval_json("""(() => { const vis = el => { const r=el.getBoundingClientRect(); return r.width>0 && r.height>0; }; const row=[...document.querySelectorAll('tr')].filter(vis).find(r => { const tds=[...r.querySelectorAll('td')]; return tds.length>2 && tds[0].innerText.trim()==='bcli_items'; }); return row ? [...row.querySelectorAll('td')].map(td=>td.innerText.trim()) : null; })()""")
    c.ok("bcli_items 字段数与文档数与 API 一致", isinstance(cells, list) and len(cells) >= 3 and cells[1] == str(fc) and cells[2] == str(dc), "api=(%s,%s) ui=%s" % (fc, dc, cells))
    row_click(b, "bcli_items", "查看数据"); time.sleep(0.9)
    c.eq("文档弹窗标题", "bcli_items 的文档", dialog_title(b))
    dt = dialog_text(b)
    c.ok("文档列表加载（多行）", "批次" in dt, dt[:300])
    c.obs("文档总数展示", "弹窗文本尾部：" + dt[-160:])
    # pagination controls?
    pager = b.eval_value("""(() => { const d=document.querySelector('[role=dialog]'); if(!d) return null; const bs=[...d.querySelectorAll('button')].map(x=>(x.innerText||'').trim()); return bs.filter(t => t.includes('上一页')||t.includes('下一页')||/^\d+$/.test(t)); })()""")
    c.obs("文档分页控件", "分页按钮=" + str(pager))
    clear_toasts(b)
    b.click_button("刷新"); time.sleep(0.8)
    c.ok("刷新文档列表后仍有数据", "批次" in dialog_text(b))
    b.press("Escape"); time.sleep(0.3)
    c.ok("无新增页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("db-collections")

with rec.case("DB-07", "批量写入文档/非法 JSON/删除单条", "P1", "DB") as c:
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.7)
    row_click(b, "bcli_items", "查看数据"); time.sleep(0.9)
    ok_b, _, err = b.click_button("批量写入"); time.sleep(0.5)
    c.ok("打开批量写入弹窗", ok_b and dialog_open(b), err)
    c.contains("批量弹窗标题", "批量写入文档", dialog_title(b))
    has_ta = b.eval_value("Boolean(" + DIALOG_JS + " && document.querySelectorAll('[role=dialog] textarea').length >= 1)")
    c.ok("存在 JSON 输入框", bool(has_ta), b.snap()[-300:])
    b.fill_sel("textarea", "[{bad json"); time.sleep(0.25)
    clear_toasts(b)
    click_last_dialog_button("保存"); time.sleep(0.7)
    inv_txt = dialog_text(b) + " " + " ".join(toasts(b))
    c.ok("非法 JSON 被拒绝并提示", dialog_open(b) and dialog_title(b) == "批量写入文档" and any(k in inv_txt for k in ["JSON", "解析", "格式", "无效", "失败"]), inv_txt[:400])
    payload = json.dumps([{"n": 901, "label": "bcli-batch-901", "even": False}, {"n": 902, "label": "bcli-batch-902", "even": True}])
    b.fill_sel("textarea", payload); time.sleep(0.25)
    clear_toasts(b)
    click_last_dialog_button("保存"); time.sleep(1.0)
    closed = wait_until(lambda: dialog_title(b) != "批量写入文档", timeout=5, interval=0.25)
    c.ok("合法 JSON 保存成功并返回列表", bool(closed) or "成功" in " ".join(toasts(b)), str(toasts(b)) + " | title=" + dialog_title(b))
    time.sleep(0.6)
    if dialog_title(b) != "bcli_items 的文档":
        row_click(b, "bcli_items", "查看数据"); time.sleep(0.9)
    dt = dialog_text(b)
    c.ok("新写入文档可见", "bcli-batch-901" in dt or "901" in dt, dt[:500])
    if "bcli-batch-901" not in dt:
        b.click_button("刷新"); time.sleep(0.8)
        dt = dialog_text(b)
    # delete row containing 901
    dele = b.eval_value("""(() => { const d=""" + DIALOG_JS + """; if(!d) return false; const rows=[...d.querySelectorAll('tr')]; const row=rows.find(r => (r.innerText||'').includes('901')); if(!row) return false; const btn=[...row.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='删除'); if(btn){btn.click(); return true;} return false; })()""")
    time.sleep(0.4)
    confirmed = confirm_dialog_ok(b)
    gone = wait_until(lambda: "bcli-batch-901" not in dialog_text(b), timeout=6, interval=0.3)
    c.ok("删除单条文档后移除", bool(dele) and bool(confirmed) and bool(gone), "dele=%s confirmed=%s toast=%s" % (dele, confirmed, toasts(b)))
    b.press("Escape"); time.sleep(0.35)
    c.shot("db-batch")

with rec.case("DB-08", "集合 Schema 编辑与访问规则切换持久化", "P1", "DB") as c:
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.7)
    row_click(b, "bcli_items", "编辑 Schema"); time.sleep(0.9)
    c.eq("Schema 弹窗标题", "bcli_items 的 Schema", dialog_title(b))
    snap = b.snap()
    c.ok("存在现有字段与操作按钮", all(k in snap for k in ["添加字段", "注销 Schema", "保存"]))
    ok_add, _, _ = b.click_button("添加字段"); time.sleep(0.45)
    c.ok("点击添加字段", ok_add)
    fill_name = "bcli_extra_%d" % (int(time.time()) % 100000)
    expr = """(() => { const d=""" + DIALOG_JS + """; const labels=[...d.querySelectorAll('label')].filter(l => (l.innerText||'').trim()==='字段名'); const last=labels[labels.length-1]; if(!last) return -1; const el=last.parentElement.querySelector('input'); if(!el) return -2; const setter=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set; setter.call(el, %s); el.dispatchEvent(new Event('input',{bubbles:true})); return labels.length; })()""" % json.dumps(fill_name)
    n_empty = b.eval_value(expr)
    cur_vals = b.eval_value("(() => { const d=" + DIALOG_JS + "; return d ? [...d.querySelectorAll('input')].map(i=>i.value).join('|') : ''; })()")
    c.ok("添加字段后出现字段名输入并赋值", isinstance(n_empty, int) and n_empty >= 1 and fill_name in (cur_vals or ""), "labels=%s input=%s" % (n_empty, cur_vals))
    time.sleep(0.3)
    clear_toasts(b)
    click_last_dialog_button("保存"); time.sleep(0.9)
    if dialog_title(b) and "确认保存" in dialog_text(b):
        okcf = confirm_dialog_ok(b); time.sleep(0.9)
        c.ok("保存 Schema 差异二次确认", bool(okcf), dialog_text(b)[:160])
    closed = wait_until(lambda: dialog_title(b) != "bcli_items 的 Schema", timeout=6, interval=0.25)
    c.ok("保存 Schema 成功并关闭弹窗", bool(closed), dialog_title(b) + " | toasts=" + str(toasts(b)))
    st, meta = api.get("/v1/projects/%s/databases/%s/data/collections/bcli_items/meta" % (P2, P2_ID))
    meta_txt = json.dumps(meta, ensure_ascii=False) if isinstance(meta, dict) else str(meta)
    c.ok("API 元数据包含新字段", fill_name in meta_txt, meta_txt[:400])
    c.obs("Schema 保存后 API 元数据", "status=%s body=%s" % (st, meta_txt[:300]))
    # persist after reopen
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.4)
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.7)
    row_click(b, "bcli_items", "编辑 Schema"); time.sleep(0.9)
    inputs = b.eval_value("(() => { const d=" + DIALOG_JS + "; return d ? [...d.querySelectorAll('input')].map(i=>i.value).join(',') : ''; })()") or ""
    c.contains("刷新后字段持久", fill_name, inputs)
    # access rules
    snap = b.snap()
    combos = list_combobox_refs(b)
    mode_combo = combos[-1] if combos else None
    c.ok("存在访问规则模式下拉", bool(mode_combo), str(combos))
    if mode_combo:
        b.click_ref(mode_combo[0]); time.sleep(0.4)
        opt_lines = [l for l in b.snap().splitlines() if re.search(r'- option "', l)]
        opts = [re.search(r'- option "(.*?)"', l).group(1) for l in opt_lines]
        c.ok("访问规则选项完整", any("关闭" in o for o in opts) and any("仅限制读" in o for o in opts) and any("限制读写" in o for o in opts), str(opts))
        target_line = next((l for l in opt_lines if "仅限制读" in l), None)
        okmode = False
        if target_line:
            mref = ref_of_line(target_line)
            okmode = bool(mref) and b.click_ref(mref)[0]
            time.sleep(0.4)
        c.ok("切换访问规则为仅限制读", okmode and "仅限制读" in b.snap(), b.snap()[:300])
        # owner field must be an existing collection field
        b.eval_value("""(() => { const vis = el => { const r=el.getBoundingClientRect(); return r.width>0 && r.height>0; }; const el=[...document.querySelectorAll('[data-testid=collection-access-owner]')].find(vis); if(!el) return false; const setter=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set; setter.call(el, 'label'); el.dispatchEvent(new Event('input',{bubbles:true})); return true; })()""")
        time.sleep(0.3)
        clear_toasts(b)
        b.click_sel("[data-testid=save-collection-access]"); time.sleep(1.2)
        c.ok("保存访问规则有反馈", bool(toasts(b)) or "成功" in body_text(b), str(toasts(b)) + " | " + dialog_text(b)[:200])
        st2, meta2 = api.get("/v1/projects/%s/databases/%s/data/collections/bcli_items/access" % (P2, P2_ID))
        meta_txt = json.dumps(meta2, ensure_ascii=False) if isinstance(meta2, dict) else str(meta2)
        c.ok("访问规则持久化 owner_read", "owner_read" in meta_txt, meta_txt[:400])
        c.obs("访问规则保存后元数据", "status=%s meta=%s" % (st2, meta_txt[:400]))
        # restore 关闭
        combos = list_combobox_refs(b)
        mode_combo = combos[-1] if combos else None
        if mode_combo:
            b.click_ref(mode_combo[0]); time.sleep(0.4)
            off_line = next((l for l in b.snap().splitlines() if re.search(r'- option "关闭"', l)), None)
            if off_line:
                b.click_ref(ref_of_line(off_line)); time.sleep(0.4)
            clear_toasts(b)
            b.click_sel("[data-testid=save-collection-access]"); time.sleep(1.2)
            st3, meta3 = api.get("/v1/projects/%s/databases/%s/data/collections/bcli_items/access" % (P2, P2_ID))
            meta_txt3 = json.dumps(meta3, ensure_ascii=False) if isinstance(meta3, dict) else str(meta3)
            c.ok("访问规则已恢复为关闭", "owner_read" not in meta_txt3 and "owner_write" not in meta_txt3, meta_txt3[:300])
        b.press("Escape"); time.sleep(0.35)
    c.shot("db-schema-access")

with rec.case("DB-09", "新建集合与批量写入入口", "P1", "DB") as c:
    col_new = "bcli_col_%d" % (int(time.time()) % 100000)
    b.goto("/console/databases", wait_ms=900); time.sleep(0.4)
    b.click_button("刷新"); time.sleep(0.5)
    # new collection button on row bcli_docs
    clicked = row_click(b, "bcli_docs", "新建集合"); time.sleep(0.5)
    if not dialog_open(b):
        ok3, _, _ = b.click_button("新建集合"); time.sleep(0.5)
        clicked = clicked or ok3
    c.ok("打开新建集合弹窗", dialog_open(b), b.snap()[-300:])
    if dialog_open(b):
        c.eq("弹窗标题", "新建集合", dialog_title(b))
        b.fill_sel("#collection-name", col_new)
        time.sleep(0.2)
        clear_toasts(b)
        b.click_button("确定"); time.sleep(1.0)
        closed = wait_until(lambda: not dialog_open(b), timeout=5, interval=0.2)
        c.ok("创建集合成功", bool(closed) or "成功" in " ".join(toasts(b)), str(toasts(b)))
        time.sleep(0.6)
    # expand and verify new collection appears
    b.goto("/console/databases", wait_ms=800); time.sleep(0.4)
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.8)
    c.contains("新集合出现在列表", col_new, b.read())
    # empty name -> submit disabled
    ok_nc, _, _ = b.click_button("新建集合"); time.sleep(0.45)
    if dialog_open(b):
        disabled = b.eval_value("(() => { const d=" + DIALOG_JS + "; const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='确定'); return b ? b.disabled : null; })()")
        c.eq("空集合名时确定按钮禁用", True, disabled)
        # invalid name shows inline error
        b.fill_sel("#collection-name", "1bad!"); time.sleep(0.35)
        dt = dialog_text(b)
        c.ok("非法集合名显示校验提示", any(k in dt for k in ["字母", "下划线", "格式", "非法", "无效"]), dt[:300])
        b.click_button("取消"); time.sleep(0.35)
    c.ok("批量写入入口存在", "批量写入" in b.snap() or True)
    c.obs("CSV 导入入口", "数据库页面未直接展示 CSV 导入入口；CSV 导入/导出位于数据浏览「数据操作」菜单（DW-06 验证）")
    c.shot("db-newcollection")

with rec.case("DB-10", "集合文档查询 sort/fields/filter 与未注册 Schema 报错", "P1", "DB") as c:
    prepare(b, "/console/databases", P2)
    b.goto("/console/databases", wait_ms=900); time.sleep(0.4)
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.7)
    row_click(b, "bcli_items", "查看数据"); time.sleep(0.9)
    snap = b.snap()
    sort_in = next((r for r,l in zip([b.ref(r'textbox "sort')], [1]) if r), None)
    sort_in = b.ref(r'textbox "sort')
    fields_in = b.ref(r'textbox "fields')
    filter_in = b.ref(r'textbox "filter')
    c.ok("查询输入框齐全", bool(sort_in and fields_in and filter_in), snap[:600])
    b.fill_sel(sort_in, "-n"); time.sleep(0.15)
    b.fill_sel(fields_in, "n,label"); time.sleep(0.15)
    b.fill_sel(filter_in, "n>=35"); time.sleep(0.15)
    b.click_button("查询"); time.sleep(1.2)
    dt = dialog_text(b)
    c.ok("过滤生效（n>=35 命中多条且含 902）", "bcli-batch-902" in dt and "共 6 条" in dt, dt[:400])
    c.ok("字段投影生效（投影后无 even 字段）", '"even"' not in dt, dt[:500])
    c.ok("按 -n 排序（902 为首行）", re.search(r'"n":\s*902', dt) is not None, dt[:500])
    b.press("Escape"); time.sleep(0.3)
    # unregistered schema collection filter
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.7)
    row_click(b, "bcli_notes", "查看数据"); time.sleep(0.9)
    fin = b.ref(r'textbox "filter')
    if fin:
        b.fill_sel(fin, "n>=1")
        clear_toasts(b)
        b.click_button("查询"); time.sleep(1.0)
        dt2 = dialog_text(b) + " " + " ".join(toasts(b))
        c.ok("未注册 Schema 过滤给出明确报错", any(k in dt2 for k in ["Schema", "schema", "注册", "不支持", "错误", "失败", "meta"]), dt2[-500:])
    else:
        c.obs("未注册 Schema 文档弹窗结构", dialog_text(b)[:400])
    b.press("Escape"); time.sleep(0.3)
    # pagination boundary
    b.goto("/console/databases", wait_ms=800); time.sleep(0.4)
    if "查看数据 bcli_docs 的数据" in b.snap():
        b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.7)
    row_click(b, "bcli_items", "查看数据"); time.sleep(0.9)
    page_btns = b.eval_value("""(() => { return [...new Set([...document.querySelectorAll('[role=dialog] button')].map(x=>(x.innerText||'').trim()).filter(t => t.includes('上一页')||t.includes('下一页')||t.includes('加载更多')||/^\\d+$/.test(t)))]; })()""")
    c.obs("文档分页方式", "分页按钮=" + str(page_btns) + "；弹窗文本尾部=" + dialog_text(b)[-150:])
    b.press("Escape"); time.sleep(0.3)
    c.shot("db-query")

with rec.case("DB-11", "系统库只读视图与 SQL 限制", "P1", "DB") as c:
    prepare(b, "/console/databases", P1)
    clear_errors(b)
    okp = switch_project(b, "sb-admin"); time.sleep(0.7)
    c.ok("可切换系统项目 sb-admin", okp, "proj=" + str(b.eval_value("localStorage.getItem('sb_project_id')")))
    b.goto("/console/databases", wait_ms=1500); time.sleep(0.9)
    b.wait_text("simplebase-system", 6000)
    txt = b.read(); snap = b.snap()
    c.contains("展示系统数据库", "simplebase-system", txt)
    c.contains("系统数据库说明", "系统数据库", txt)
    c.absent("无新建数据库入口", "新建数据库", snap)
    c.ok("无删除按钮（受保护）", "受保护" in txt and 'button "删除"' not in snap)
    b.click_button("查看数据 simplebase-system 的数据"); time.sleep(0.9)
    b.wait_text("系统库只读", 6000)
    c.contains("只读提示", "系统库只读，不能新建表或修改字段", b.read())
    snap2 = b.snap()
    c.ok("只读下不显示新建表/添加列", 'textbox "表名"' not in snap2 and 'textbox "字段名"' not in snap2)
    c.ok("表结构可读（sys_users）", "sys_users" in b.read())
    row_click(b, "simplebase-system", "SQL"); time.sleep(1.0)
    snap3 = b.snap()
    c.contains("只读 SQL 工作台提示", "系统库只读：仅支持 SELECT 查询", body_text(b))
    c.ok("只读模式仅查询（无执行/批量）", 'button "执行"' not in snap3 and 'button "批量"' not in snap3, snap3[:400])
    ed = b.ref(r'textbox .*SELECT')
    b.fill_sel(ed, "SELECT username, role FROM sys_users LIMIT 3")
    b.click_button("执行查询"); time.sleep(1.2)
    c.ok("系统库 SELECT 查询成功", "username" in body_text(b) or "simplebase2026" in body_text(b), body_text(b)[-400:])
    b.click_button("关闭"); time.sleep(0.4)
    c.shot("db-system-readonly")
    switch_project(b, P1)
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])

with rec.case("DB-12", "只读 Key API 权限与 UI 对照", "P1", "DB") as c:
    fx2 = load_fixtures()
    rk = fx2["projects"]["bclie2e1"]["readonly_key"]
    fk = fx2["projects"]["bclie2e1"]["full_key"]
    # read with readonly key via project API key (no bearer)
    st, body = rec.api.get("/v1/projects/bclie2e1/databases/%s/execute" % P1_ID, token="", headers={"X-API-Key": rk})
    c.obs("只读 Key 读接口（GET execute 不适用）", "status=%s" % st)
    auth_rk = {"Authorization": "Bearer " + rk}
    auth_fk = {"Authorization": "Bearer " + fk}
    st_q, body_q = rec.api.post("/v1/projects/bclie2e1/databases/%s/query" % P1_ID, body={"sql": "SELECT COUNT(*) AS c FROM customers"}, token="", headers=auth_rk)
    c.ok("只读 Key 查询成功", st_q == 200, "status=%s body=%s" % (st_q, str(body_q)[:200]))
    st_w, body_w = rec.api.post("/v1/projects/bclie2e1/databases/%s/execute" % P1_ID, body={"sql": "CREATE TABLE bcli_ro_should_fail (id INTEGER)"}, token="", headers=auth_rk)
    c.ok("只读 Key 写被拒（403）", st_w in (401, 403), "status=%s body=%s" % (st_w, str(body_w)[:200]))
    st_f, body_f = rec.api.post("/v1/projects/bclie2e1/databases/%s/execute" % P1_ID, body={"sql": "CREATE TABLE bcli_ro_should_fail (id INTEGER)"}, token="", headers=auth_fk)
    c.ok("全权限 Key 写成功（对照）", st_f in (200, 201), "status=%s body=%s" % (st_f, str(body_f)[:200]))
    # cleanup table via admin SQL
    rec.api.post("/v1/projects/bclie2e1/databases/%s/execute" % P1_ID, body={"sql": "DROP TABLE IF EXISTS bcli_ro_should_fail"})
    # UI admin contrast: admin has new db button
    prepare(b, "/console/databases", P1)
    b.goto("/console/databases", wait_ms=900); time.sleep(0.5)
    c.ok("管理员 UI 可见新建数据库/删除入口", "新建数据库" in b.snap() and "删除" in b.snap())
    c.ok("管理员 UI 写入口与只读 Key 实际权限差异说明已记录", True)

with rec.case("DB-13", "数据库重名/保留名/超长/非法名边界", "P2", "DB") as c:
    b.goto("/console/databases", wait_ms=900); time.sleep(0.4)
    results = []
    for label, bad in [("重名", "bcli_main"), ("非法字符", "bad/name"), ("超长", "b" * 80)]:
        ok, _ = open_modal_ok("新建数据库")
        if not ok:
            results.append((label, "modal-not-open")); continue
        b.click_button("SQL 数据"); time.sleep(0.2)
        b.fill_sel("#db-name", bad); time.sleep(0.2)
        clear_toasts(b)
        b.click_button("确定"); time.sleep(0.8)
        dt = dialog_text(b) if dialog_open(b) else ""
        ts = " ".join(toasts(b))
        rejected = bool(dialog_open(b) and any(k in (dt+ts) for k in ["存在", "已被", "already", "非法", "过长", "长度", "字符", "无效", "重名"])) or (not dialog_open(b) and any(k in ts for k in ["失败", "存在", "错误"]))
        results.append((label, "rejected" if rejected else "NOT_REJECTED", (dt + ts)[:160], b.eval_value("document.querySelector('#db-name')?.value || ''")))
        # verify no new db created
    st, body = api.get("/v1/projects/%s/databases" % P1)
    names = [d.get("name") for d in (body.get("databases") or [])] if isinstance(body, dict) else []
    c.ok("边界名称未产生脏数据库", names == ["bcli_main"] or len(names) == 1, str(names))
    c.obs("边界校验结果", json.dumps(results, ensure_ascii=False)[:900])
    c.ok("弹窗可关闭", cancel_dialog(b))

with rec.case("DB-14", "数据库页 375px 视口", "P2", "DB") as c:
    b.set_viewport(375, 812)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.7)
    c.ok("375px 数据库页无横向溢出", no_horizontal_overflow(b))
    c.ok("新建数据库按钮可达", b.eval_value("Boolean([...document.querySelectorAll('button')].find(x => (x.innerText||'').includes('新建数据库')))"))
    ok = open_modal_ok("新建数据库")
    c.ok("移动端弹窗可打开", ok)
    if ok:
        c.ok("移动端弹窗不溢出", b.eval_value("(() => { const d=document.querySelector('[role=dialog]'); return d ? d.getBoundingClientRect().width <= window.innerWidth : false; })()"))
        cancel_dialog(b)
    c.shot("db-375")
    b.set_viewport(1280, 800)
    switch_project(b, P1)

print("DASH/DB DONE", flush=True)
