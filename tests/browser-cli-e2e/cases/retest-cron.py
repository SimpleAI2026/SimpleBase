#!/usr/bin/env python3
import os, sys, re, time, json, datetime
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
from common import switch_project

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
FKEY = fx["projects"][P1]["full_key"]
RKEY = fx["projects"][P1]["readonly_key"]

def rows():
    v = b.eval_json(r""" [...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim()).filter(t=>t && !t.includes('暂无') && !t.includes('没有符合当前筛选条件的结果'))""")
    return v if isinstance(v, list) else []

def row_contains(needle):
    return next((r for r in rows() if needle in r), "")

def dialog_btn_state(label):
    return b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); return x ? x.disabled : null; })()" % json.dumps(label))

def dialog_click(label, wait=0.45):
    pt = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); if(!x||x.disabled) return null; const r=x.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()" % json.dumps(label))
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

def choose_radio(name, value):
    ok = b.eval_value("(() => { const el=document.querySelector('input[name=%s][value=%s]'); if(!el) return false; el.click(); return el.checked; })()" % (json.dumps(name), json.dumps(value)))
    time.sleep(0.4)
    return bool(ok)

def set_dt_js(sel, val):
    return b.eval_value("""(() => { const el=document.querySelector(%s); if(!el) return null; const setter=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set; setter.call(el, %s); el.dispatchEvent(new Event('input',{bubbles:true})); el.dispatchEvent(new Event('change',{bubbles:true})); el.blur(); return el.value; })()""" % (json.dumps(sel), json.dumps(val)))

def cron_list():
    st, body = api.get("/v1/projects/%s/cron-jobs" % P1, token=FKEY)
    return (body.get("jobs") or []) if isinstance(body, dict) else []

def goto_cron():
    prepare(b, "/console/cron-jobs", P1)
    b.goto("/console/cron-jobs", wait_ms=1200)
    wait_until(lambda: "定时任务列表" in body_text(b), timeout=9, interval=0.3)
    wait_until(lambda: any("bcli_cron_daily" in r for r in rows()), timeout=8, interval=0.3)
    time.sleep(0.4)

def pager_btn(label):
    return "([...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0 && (x.innerText||'').trim()===%s && !x.disabled;})[0])" % json.dumps(label)

def page_reset():
    for _ in range(8):
        if not b.eval_value("Boolean(" + pager_btn("上一页") + ")"):
            break
        click_expr(pager_btn("上一页"), 0.4)
    time.sleep(0.35)

def find_paged(needle, max_pages=8):
    for _ in range(max_pages):
        if row_contains(needle):
            return True
        nxt = pager_btn("下一页")
        if not b.eval_value("Boolean(" + nxt + ")"):
            return False
        click_expr(nxt, 0.45)
        time.sleep(0.25)
    return bool(row_contains(needle))

def goto_row(needle):
    page_reset()
    return find_paged(needle)

def open_cron_create():
    b.click_button("新建定时任务"); time.sleep(0.9)
    return bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "新建定时任务", timeout=6, interval=0.25))

def cron_pick_function(export_name="Add", file_label="bcli_math.go"):
    ok1 = choose_option(b, '[role=dialog] [aria-labelledby="cron-file-label"]', file_label, exact=False)
    time.sleep(0.5)
    ok2 = choose_option(b, '[role=dialog] [aria-labelledby="cron-export-label"]', export_name, exact=True)
    time.sleep(0.3)
    return ok1 and ok2

# ================= CR-03 retest =================
CR_INT = "bcli_rt2_int_%d" % TS
CR_ONCE = "bcli_rt2_once_%d" % TS
with rec.case("CR-03", "新建固定间隔与一次性任务及表单联动（重测）", "P1", "CR") as c:
    goto_cron()
    c.ok("打开新建弹窗（固定间隔）", open_cron_create())
    b.fill_sel("#cron-name", CR_INT); time.sleep(0.25)
    c.ok("切换为固定间隔", choose_radio("schedule-kind", "interval")); time.sleep(0.4)
    c.ok("固定间隔显示数值与单位字段", bool(b.eval_value("Boolean(document.querySelector('#cron-interval-value'))")))
    c.eq("间隔默认值 10", "10", str(b.eval_value("document.querySelector('#cron-interval-value')?.value")))
    b.fill_sel("#cron-interval-value", "2"); time.sleep(0.25)
    c.ok("单位选择为小时", choose_option(b, '[role=dialog] [aria-label="间隔单位"]', "小时", exact=True))
    cron_pick_function("Add")
    b.fill_sel("#cron-input-json", "{}"); time.sleep(0.25)
    clear_toasts(b)
    dialog_click("确定")
    c.ok("创建固定间隔任务成功提示", wait_toast(b, "任务已创建：%s" % CR_INT, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: bool(row_contains(CR_INT)), timeout=4, interval=0.3) or goto_row(CR_INT)
    r = row_contains(CR_INT)
    c.ok("列表显示每 2 小时与固定间隔", "每 2 小时" in r and "固定间隔" in r, r[:400])
    hit = [j for j in cron_list() if j.get("name") == CR_INT]
    c.ok("后端 interval_seconds=7200", bool(hit) and hit[0].get("interval_seconds") == 7200, str(hit)[:300])
    page_reset()
    c.ok("打开新建弹窗（一次性）", open_cron_create())
    b.fill_sel("#cron-name", CR_ONCE); time.sleep(0.25)
    c.ok("切换为一次性执行", choose_radio("schedule-kind", "once")); time.sleep(0.4)
    c.ok("一次性显示执行时刻输入", bool(b.eval_value("Boolean(document.querySelector('#cron-run-at'))")))
    c.ok("选择云函数与导出函数", cron_pick_function("Add"))
    b.fill_sel("#cron-input-json", "{}"); time.sleep(0.25)
    c.eq("未填执行时刻时保存禁用", True, dialog_btn_state("确定"))
    future = (datetime.datetime.now() + datetime.timedelta(days=1, minutes=17)).strftime("%Y-%m-%dT%H:%M")
    b.fill_sel("#cron-run-at", future); time.sleep(0.3)
    v_fill = str(b.eval_value("document.querySelector('#cron-run-at')?.value || ''"))
    d_after_fill = dialog_btn_state("确定")
    if d_after_fill is True:
        set_dt_js("#cron-run-at", future); time.sleep(0.5)
        d_after_fill = dialog_btn_state("确定")
        c.obs("datetime-local fill 后模型状态", "fill_sel 后 input.value=%r 保存按钮 disabled=True，需在 JS 中派发 input/change 事件后模型才更新；原生键入/选择器操作可正常触发" % v_fill)
    c.eq("填写执行时刻后保存可用", False, d_after_fill)
    clear_toasts(b)
    dialog_click("确定")
    c.ok("创建一次性任务成功提示", wait_toast(b, "任务已创建：%s" % CR_ONCE, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: bool(row_contains(CR_ONCE)), timeout=4, interval=0.3) or goto_row(CR_ONCE)
    r2 = row_contains(CR_ONCE)
    c.ok("列表显示一次性任务", CR_ONCE in r2 and "一次性" in r2, r2[:400])
    hit2 = [j for j in cron_list() if j.get("name") == CR_ONCE]
    c.ok("后端创建 once 任务带 run_at", bool(hit2) and hit2[0].get("schedule_kind") == "once" and bool(hit2[0].get("run_at")), str(hit2)[:300])
    c.shot("cr-interval-once")

# ================= CR-07 retest =================
CR07 = "bcli_rt2_cr07_%d" % TS
CR07_DESC = "BCLI 定时 cron 任务 %d" % TS
with rec.case("CR-07", "定时任务启停与编辑预填/修改/恢复（重测）", "P1", "CR") as c:
    st, body = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": CR07, "description": CR07_DESC, "schedule_kind": "cron", "cron_expr": "30 3 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("API 准备测试定时任务", st in (200, 201), str(body)[:250])
    goto_cron()
    b.click_button("刷新"); time.sleep(1.0)
    found = wait_until(lambda: bool(row_contains(CR07)), timeout=3, interval=0.3) or goto_row(CR07)
    c.ok("列表分页定位到测试任务行", found, " | ".join(rows())[:300])
    before = row_switch_state(b, CR07)
    c.ok("读取原开关状态", before in (True, False), str(before))
    clear_toasts(b)
    r1 = row_switch(b, CR07, not before)
    c.ok("切换定时任务开关", r1 in ("toggled", "already"), "before=%s result=%s" % (before, r1))
    c.ok("切换开关有成功提示", wait_toast(b, "已暂停 %s" % CR07, 6) or wait_toast(b, "已启用 %s" % CR07, 6), str(toasts(b)))
    time.sleep(0.7)
    after = row_switch_state(b, CR07)
    c.ok("开关状态变化", after == (not before), "before=%s after=%s" % (before, after))
    b.reload(wait_ms=1300); time.sleep(1.0)
    wait_until(lambda: "定时任务列表" in body_text(b), timeout=8, interval=0.3)
    goto_row(CR07)
    c.eq("刷新后开关状态持久", after, row_switch_state(b, CR07))
    row_switch(b, CR07, before); time.sleep(0.8)
    c.eq("恢复原开关状态", before, row_switch_state(b, CR07))
    c.ok("点击编辑打开弹窗", row_click(b, CR07, "编辑"))
    c.ok("编辑弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "编辑定时任务", timeout=7, interval=0.25)), dialog_title(b))
    time.sleep(0.9)
    c.eq("任务名编辑态禁用（不可改名）", True, b.eval_value("Boolean(document.querySelector('#cron-name')?.disabled)"))
    c.eq("任务名预填正确", CR07, str(b.eval_value("document.querySelector('#cron-name')?.value || ''")))
    c.eq("调度表达式预填正确", "30 3 * * *", str(b.eval_value("document.querySelector('#cron-expression')?.value || ''")))
    c.eq("描述预填正确", CR07_DESC, str(b.eval_value("document.querySelector('#cron-description')?.value || ''")))
    c.eq("入参 JSON 预填正确", "{}", str(b.eval_value("document.querySelector('#cron-input-json')?.value || ''")))
    dtxt = dialog_text(b)
    c.ok("云函数与导出函数预填", "bcli_math.go" in dtxt and "Add" in dtxt, dtxt[:500])
    b.fill_sel("#cron-description", "BCLI 编辑后描述 %d" % TS); time.sleep(0.25)
    b.fill_sel("#cron-expression", "45 4 * * *"); time.sleep(0.35)
    clear_toasts(b)
    dialog_click("确定")
    c.ok("更新成功提示", wait_toast(b, "任务已更新：%s" % CR07, 8), str(toasts(b)))
    c.ok("更新后弹窗关闭", wait_dialog_closed(b, 6))
    goto_row(CR07)
    rnow = row_contains(CR07)
    c.ok("列表刷新显示新描述与表达式", ("BCLI 编辑后描述 %d" % TS) in rnow and "45 4 * * *" in rnow, rnow[:400])
    hit = [j for j in cron_list() if j.get("name") == CR07]
    c.ok("后端描述/表达式已更新", bool(hit) and hit[0].get("cron_expr") == "45 4 * * *" and "编辑后描述" in (hit[0].get("description") or ""), str(hit)[:300])
    row_click(b, CR07, "编辑"); time.sleep(0.9)
    b.fill_sel("#cron-description", CR07_DESC); time.sleep(0.25)
    b.fill_sel("#cron-expression", "30 3 * * *"); time.sleep(0.35)
    clear_toasts(b)
    dialog_click("确定")
    c.ok("恢复更新成功提示", wait_toast(b, "任务已更新：%s" % CR07, 8), str(toasts(b)))
    wait_dialog_closed(b, 6)
    hit2 = [j for j in cron_list() if j.get("name") == CR07]
    c.ok("恢复后端描述与表达式", bool(hit2) and hit2[0].get("cron_expr") == "30 3 * * *" and hit2[0].get("description") == CR07_DESC, str(hit2)[:300])
    c.obs("任务名不可编辑", "编辑弹窗 #cron-name disabled；仅可修改描述、调度、目标与入参")
    c.shot("cr-edit")

# ================= CR-08 retest =================
CR_MISS = "bcli_rt2_miss_%d" % TS
with rec.case("CR-08", "过期 once/目标缺失态/删除确认/只读权限/后端校验（重测）", "P2", "CR") as c:
    miss_fn = "bcli_rt2_missfn_%d" % TS
    src = "package main\n\ntype Req struct { Name string \x60json:\"name\"\x60 }\ntype Res struct { Message string \x60json:\"message\"\x60 }\n\nfunc Hello(req Req) Res { return Res{Message: req.Name} }\n"
    stf, bf = api.post("/v1/projects/%s/gofunctions" % P1, {"name": miss_fn, "source": src, "activate": True}, token=FKEY)
    stc, bc = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": CR_MISS, "schedule_kind": "cron", "cron_expr": "0 6 * * *", "target_kind": "function", "func_file": miss_fn, "func_export": "Hello", "input_json": "{}"}, token=FKEY)
    std, _ = api.delete("/v1/projects/%s/gofunctions/%s" % (P1, miss_fn), token=FKEY)
    c.ok("准备目标缺失的定时任务", stf in (200, 201) and stc in (200, 201) and std in (200, 204), "fn=%s cron=%s del=%s" % (stf, stc, std))
    goto_cron()
    wait_until(lambda: any("bcli_cron_once_past" in r for r in rows()), timeout=8, interval=0.3)
    once_row = row_contains("bcli_cron_once_past")
    c.ok("过期 once 任务保持列表展示", "一次性" in once_row, once_row[:300])
    b.click_button("刷新"); time.sleep(0.9)
    found_miss = wait_until(lambda: bool(row_contains(CR_MISS)), timeout=3, interval=0.3) or goto_row(CR_MISS)
    c.ok("分页定位目标缺失任务行", found_miss, " | ".join(rows())[:400])
    miss_row = row_contains(CR_MISS)
    c.ok("目标缺失任务展示目标函数名", (miss_fn + ".Hello") in miss_row, miss_row[:400])
    hover_info = b.eval_value("""(() => { const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); const r=rows.find(r=>(r.innerText||'').includes(%s)); if(!r) return null; const el=[...r.querySelectorAll('span')].find(x=>(x.innerText||'').includes(%s)); if(!el) return null; el.scrollIntoView({block:'center'}); const q=el.getBoundingClientRect(); return {x:Math.round(q.left+q.width/2), y:Math.round(q.top+q.height/2)}; })()""" % (json.dumps(CR_MISS), json.dumps(miss_fn)))
    hover_ok = False
    hover_src = ""
    if isinstance(hover_info, dict):
        rc, out, err = b.run(["mouse", "move", str(hover_info["x"]), str(hover_info["y"]), "--steps", "6", "--duration", "160"])
        time.sleep(0.3)
        hover_ok = bool(wait_until(lambda: "目标函数缺失，执行将失败" in body_text(b), timeout=4, interval=0.25))
        hover_src = "mouse move rc=%s x=%s y=%s out=%s err=%s" % (rc, hover_info["x"], hover_info["y"], out[:100], err[:100])
    if not hover_ok:
        b.eval_value("""(() => { const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); const r=rows.find(r=>(r.innerText||'').includes(%s)); if(!r) return false; const el=[...r.querySelectorAll('span')].find(x=>(x.innerText||'').includes(%s)); if(!el) return false; el.setAttribute('data-bcli-hover', '1'); return true; })()""" % (json.dumps(CR_MISS), json.dumps(miss_fn)))
        hok = b.hover('[data-bcli-hover="1"]')
        time.sleep(0.4)
        hover_ok = bool(wait_until(lambda: "目标函数缺失，执行将失败" in body_text(b), timeout=4, interval=0.25))
        hover_src += " | hover cmd=%s ok=%s" % (hok, hover_ok)
    c.ok("悬停展示目标缺失提示文案", hover_ok, hover_src + " | body_has=" + str("目标函数缺失" in body_text(b)))
    c.ok("目标缺失单元格使用错误色/警示图标", bool(b.eval_value("(() => { const rows=[...document.querySelectorAll('tbody tr')]; const r=rows.find(r=>(r.innerText||'').includes(%s)); return Boolean(r && r.querySelector('svg.text-destructive')); })()" % json.dumps(CR_MISS))))
    clear_toasts(b)
    c.ok("点击删除", row_click(b, CR_MISS, "删除"))
    time.sleep(0.5)
    c.contains("删除确认弹窗标题", "确认删除 %s？历史运行记录保留但不再排期。" % CR_MISS, dialog_text(b) or dialog_title(b))
    b.click_button("取消"); time.sleep(0.5)
    c.ok("取消删除后任务仍在", bool(row_contains(CR_MISS)))
    clear_toasts(b)
    row_click(b, CR_MISS, "删除"); time.sleep(0.5)
    dialog_click("确定"); time.sleep(0.9)
    c.ok("删除成功提示", wait_toast(b, "已删除 %s" % CR_MISS, 6), str(toasts(b)))
    c.ok("删除后列表移除", bool(wait_until(lambda: not row_contains(CR_MISS), timeout=7, interval=0.3)) or not goto_row(CR_MISS), " | ".join(rows())[:400])
    c.ok("删除后后端移除", not any(j.get("name") == CR_MISS for j in cron_list()))
    st_ro, b_ro = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_rocron2_%d" % TS, "schedule_kind": "cron", "cron_expr": "0 2 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=RKEY)
    c.eq("只读 Key 创建定时任务返回 403", 403, st_ro, str(b_ro)[:200])
    seed_job = [j for j in cron_list() if j.get("name") == "bcli_cron_daily"]
    if seed_job:
        jid = seed_job[0].get("id")
        st_rd, b_rd = api.delete("/v1/projects/%s/cron-jobs/%s" % (P1, jid), token=RKEY)
        c.eq("只读 Key 删除定时任务返回 403", 403, st_rd, str(b_rd)[:200])
        st_ru, b_ru = api.patch("/v1/projects/%s/cron-jobs/%s" % (P1, jid), {"description": "x"}, token=RKEY)
        c.eq("只读 Key 更新定时任务返回 403", 403, st_ru, str(b_ru)[:200])
    st_bi, b_bi = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_badint2_%d" % TS, "schedule_kind": "interval", "interval_seconds": 30, "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("后端拒绝非法间隔 30 秒", st_bi == 400 and "interval" in str(b_bi).lower(), "status=%s body=%s" % (st_bi, str(b_bi)[:250]))
    st_bc, b_bc = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_badcron2_%d" % TS, "schedule_kind": "cron", "cron_expr": "99 99 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("后端拒绝非法 cron 表达式", st_bc == 400 and "cron" in str(b_bc).lower(), "status=%s body=%s" % (st_bc, str(b_bc)[:250]))
    st_bn, b_bn = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "1bad", "schedule_kind": "cron", "cron_expr": "0 2 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("后端拒绝非法任务名", st_bn == 400 and "name" in str(b_bn).lower(), "status=%s body=%s" % (st_bn, str(b_bn)[:250]))
    c.shot("cr-validation")

fx2 = load_fixtures()
rt = fx2.setdefault("retest2", {})
rt.update({"cr_int": CR_INT, "cr_once": CR_ONCE, "cr07": CR07, "cr07_desc": CR07_DESC, "ts": TS})
save_fixtures(fx2)
print("DONE retest-cron")
