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
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim()).filter(t=>t && !t.includes('暂无') && !t.includes('没有符合当前筛选条件的结果'))""")
    return v if isinstance(v, list) else []

def dialog_btn_state(label):
    return b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); return x ? x.disabled : null; })()" % json.dumps(label))

def dialog_click(label):
    pt = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); if(!x||x.disabled) return null; const r=x.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()" % json.dumps(label))
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(0.45)
    return rc == 0

def monaco_set(code):
    pt = b.eval_value("(() => { const ed=document.querySelector('[role=dialog] .monaco-editor'); if(!ed) return null; const r=ed.getBoundingClientRect(); return {x: Math.round(r.left + Math.min(80, r.width/3)), y: Math.round(r.top + 50)}; })()")
    if not isinstance(pt, dict):
        return False
    b.run(["click", "--at", str(pt["x"]), str(pt["y"])]); time.sleep(0.25)
    b.press("Meta+a"); time.sleep(0.15)
    b.run(["keyboard", "inserttext", code]); time.sleep(0.45)
    return True

def choose_radio(name, value):
    ok = b.eval_value("(() => { const el=document.querySelector('input[name=%s][value=%s]'); if(!el) return false; el.click(); return el.checked; })()" % (json.dumps(name), json.dumps(value)))
    time.sleep(0.4)
    return bool(ok)

def set_dt_js(sel, val):
    return b.eval_value("""(() => { const el=document.querySelector(%s); if(!el) return null; const setter=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set; setter.call(el, %s); el.dispatchEvent(new Event('input',{bubbles:true})); el.dispatchEvent(new Event('change',{bubbles:true})); el.blur(); return el.value; })()""" % (json.dumps(sel), json.dumps(val)))

def fn_ready():
    prepare(b, "/console/gofunctions", P1)
    b.goto("/console/gofunctions", wait_ms=1200)
    wait_until(lambda: "云函数列表" in body_text(b), timeout=9, interval=0.3)
    wait_until(lambda: any("bcli_math.go" in r for r in rows()), timeout=8, interval=0.3)

def fn_api_detail(name):
    return api.get("/v1/projects/%s/gofunctions/%s" % (P1, name), token=FKEY)

def trig_list():
    st, body = api.get("/v1/projects/%s/function-triggers" % P1, token=FKEY)
    return (body.get("items") or []) if isinstance(body, dict) else []

def cron_list():
    st, body = api.get("/v1/projects/%s/cron-jobs" % P1, token=FKEY)
    return (body.get("jobs") or []) if isinstance(body, dict) else []

def row_contains(needle):
    return next((r for r in rows() if needle in r), "")

# ================= FN-05 retest =================
with rec.case("FN-05", "版本弹窗：版本列表/复制源码/设为生效/关闭（重测）", "P1", "FN") as c:
    fn_ready()
    c.ok("点击版本按钮打开弹窗", row_click(b, "bcli_math.go", "版本"))
    c.ok("版本弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "版本 · bcli_math.go", timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(0.7)
    dtxt = dialog_text(b)
    c.ok("版本列表展示 v1/v2 与生效标记", "v1" in dtxt and "v2" in dtxt and "生效" in dtxt, dtxt[:400])
    c.contains("展示导出函数摘要", "导出：", dtxt)
    clear_toasts(b)
    okc, _, errc = b.click_button("复制源码"); time.sleep(0.4)
    c.ok("复制源码有成功提示", wait_toast(b, "源码已复制", 5), "click=%s/%s toast=%s" % (okc, errc, toasts(b)))
    clear_toasts(b)
    okact = b.eval_value("""(() => { const d=%s; const cards=[...d.querySelectorAll('div.rounded-lg')]; const card=cards.find(c=>[...c.querySelectorAll('span')].some(s=>(s.innerText||'').trim()==='v1')); if(!card) return false; const btn=[...card.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='设为生效'); if(!btn) return false; btn.click(); return true; })()""" % DIALOG_JS)
    c.ok("点击 v1 设为生效", bool(okact))
    c.ok("设为生效有成功提示", wait_toast(b, "已设为生效 v1", 6), str(toasts(b)))
    time.sleep(0.9)
    okclose = dialog_click("关闭")
    closed = wait_dialog_closed(b, 5)
    if not closed:
        b.press("Escape"); time.sleep(0.4)
        closed = not dialog_open(b)
    c.ok("版本弹窗已关闭", closed, "click=%s dialog=%s" % (okclose, dialog_title(b)))
    time.sleep(0.6)
    rows_txt = " | ".join(rows())
    c.ok("列表原生效版切换为 v1 并提示有未发布", "bcli_math.go" in rows_txt and "v1" in rows_txt and "有未发布" in rows_txt, rows_txt[:500])
    st, det = fn_api_detail("bcli_math")
    c.eq("后端 active_version 切换为 1", 1, det.get("active_version") if isinstance(det, dict) else None)
    row_click(b, "bcli_math.go", "版本"); time.sleep(0.8)
    b.eval_value("""(() => { const d=%s; const cards=[...d.querySelectorAll('div.rounded-lg')]; const card=cards.find(c=>[...c.querySelectorAll('span')].some(s=>(s.innerText||'').trim()==='v2')); if(!card) return false; const btn=[...card.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='设为生效'); if(!btn) return false; btn.click(); return true; })()""" % DIALOG_JS)
    wait_toast(b, "已设为生效 v2", 6)
    time.sleep(0.8)
    dialog_click("关闭"); wait_dialog_closed(b, 4)
    st2, det2 = fn_api_detail("bcli_math")
    c.eq("恢复 v2 生效", 2, det2.get("active_version") if isinstance(det2, dict) else None)
    c.shot("fn-versions")

# ================= FN-07 retest =================
with rec.case("FN-07", "非法 Go 代码前后端校验不生成脏版本（重测）", "P1", "FN") as c:
    badname = "bcli_badgo2_%d" % TS
    badfile = badname + ".go"
    src = "package main\n\ntype Req struct { Name string \x60json:\"name\"\x60 }\nfunc Hello(req Req) Req { return req }\n"
    st, b0 = api.post("/v1/projects/%s/gofunctions" % P1, {"name": badname, "source": src, "activate": True}, token=FKEY)
    c.ok("准备测试函数", st in (200, 201), str(b0)[:200])
    fn_ready()
    b.reload(wait_ms=1300)
    wait_until(lambda: any(badfile in r for r in rows()), timeout=8, interval=0.3)
    c.ok("刷新后列表出现测试函数", any(badfile in r for r in rows()), " | ".join(rows())[:400])
    c.ok("点击编辑", row_click(b, badfile, "编辑"))
    c.ok("编辑弹窗打开", bool(wait_until(lambda: dialog_open(b) and badfile in dialog_title(b), timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(0.9)
    c.ok("输入语法错误 Go 代码", monaco_set("package main\n\nfunc Broken( {"))
    time.sleep(0.4)
    clear_toasts(b)
    b.click_button("保存为新版本"); time.sleep(1.4)
    ts = toasts(b)
    c.ok("保存非法 Go 代码被后端拒绝并显示错误", any(any(k in t.lower() for k in ["保存失败", "syntax", "expected", "compile", "error", "invalid"]) for t in ts), str(ts))
    c.ok("保存失败后弹窗保持打开", dialog_open(b))
    st, det = fn_api_detail(badname)
    c.ok("非法保存未生成新版本", st == 200 and det.get("latest_version") == 1 and len(det.get("versions") or []) == 1, str(det)[:300])
    st2, b2 = api.post("/v1/projects/%s/gofunctions" % P1, {"name": "bcli_uinvalid2_%d" % TS, "source": "package main\nfunc Broken( {", "activate": True}, token=FKEY)
    c.ok("后端创建非法源码函数被拒绝", st2 == 400 and ("compile" in str(b2).lower() or "error" in str(b2).lower()), "status=%s body=%s" % (st2, str(b2)[:250]))
    b.click_button("取消"); time.sleep(0.5)
    st3, _ = api.delete("/v1/projects/%s/gofunctions/%s" % (P1, badname), token=FKEY)
    c.ok("清理临时非法测试函数", st3 in (200, 204), str(st3))
    c.shot("fn-invalid-go")

# ================= FN-09 retest =================
with rec.case("FN-09", "Monaco 键盘输入/粘贴/无 console error（重测）", "P2", "FN") as c:
    fn_ready()
    b.clear_console()
    clear_toasts(b)
    b.click_button("新建云函数"); time.sleep(0.9)
    c.ok("新建弹窗 Monaco 渲染", bool(b.eval_value("Boolean(document.querySelector('[role=dialog] .monaco-editor .view-lines'))")))
    pt = b.eval_value("(() => { const ed=document.querySelector('[role=dialog] .monaco-editor'); const r=ed.getBoundingClientRect(); return {x:Math.round(r.left+80), y:Math.round(r.top+50)}; })()")
    b.run(["click", "--at", str(pt["x"]), str(pt["y"])]); time.sleep(0.25)
    b.press("Meta+a"); time.sleep(0.15)
    code = "package main\n\n// bcli monaco input test\nfunc Hello(req struct{ Name string \x60json:\"name\"\x60 }) struct{ Message string \x60json:\"message\"\x60 } { return struct{ Message string \x60json:\"message\"\x60 }{Message: req.Name} }\n"
    b.run(["keyboard", "inserttext", code]); time.sleep(0.6)
    view = (b.eval_value("(document.querySelector('[role=dialog] .monaco-editor .view-lines')?.innerText||'')") or "").replace("\u00a0", " ")
    c.ok("Monaco inserttext 写入生效（NBSP 归一后包含注释文本）", "bcli monaco input test" in view and "func Hello" in view, view[:300])
    b.press("Meta+End"); time.sleep(0.2)
    b.run(["keyboard", "type", "// typed"]); time.sleep(0.5)
    view2 = (b.eval_value("(document.querySelector('[role=dialog] .monaco-editor .view-lines')?.innerText||'')") or "").replace("\u00a0", " ")
    c.ok("Monaco 键盘输入生效", "// typed" in view2, view2[-250:])
    con = b.console()
    c.ok("Monaco 交互无 console error", "[error]" not in con.lower() and "TypeError" not in con, con[-300:])
    b.click_button("取消"); time.sleep(0.5)
    c.obs("Monaco 错误标记/自动补全", "GoMonacoEditor 仅注册 Go Monarch 语法高亮，无语言服务诊断/自动补全；输入/粘贴/保存正常；读取 .view-lines 需归一 NBSP")
    c.shot("fn-monaco")

# ================= TR helpers =================
def goto_tr():
    prepare(b, "/console/function-triggers", P1)
    b.goto("/console/function-triggers", wait_ms=1200)
    wait_until(lambda: "触发器列表" in body_text(b), timeout=9, interval=0.3)
    wait_until(lambda: any("record_change" in r for r in rows()), timeout=8, interval=0.3)
    time.sleep(0.4)

RC_FILTER = 'bcli_tag="rc_%d"' % TS
OBJ_FILTER = 'bcli_tag="obj_%d"' % TS

# ================= TR-02 retest =================
with rec.case("TR-02", "新建三种事件类型触发器、前端校验与错误展示（重测）", "P1", "TR") as c:
    goto_tr()
    n0 = len(trig_list())
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("新建触发器弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "新建触发器", timeout=6, interval=0.25)), dialog_title(b))
    time.sleep(0.7)
    dtxt = dialog_text(b)
    c.ok("默认事件类型 record_change 且目标输入存在", bool(b.eval_value("Boolean(document.querySelector('#trigger-target'))")) and "record_change" in dtxt, dtxt[:300])
    c.ok("默认云函数已自动选择 bcli_math.go", "bcli_math.go" in dtxt, dtxt[:500])
    b.fill_sel("#trigger-target", ""); time.sleep(0.35)
    c.eq("record_change 空目标时保存禁用", True, dialog_btn_state("保存"))
    b.fill_sel("#trigger-target", "bcli_items"); time.sleep(0.25)
    b.fill_sel("#trigger-events", ""); time.sleep(0.35)
    c.eq("空事件名时保存禁用", True, dialog_btn_state("保存"))
    b.fill_sel("#trigger-events", "create,update"); time.sleep(0.25)
    b.fill_sel("#trigger-filter", "bcli_bad_filter"); time.sleep(0.3)
    c.eq("填写完整后保存可用", False, dialog_btn_state("保存"))
    clear_toasts(b)
    dialog_click("保存"); time.sleep(1.1)
    etxt = dialog_text(b)
    c.ok("非法过滤条件展示后端错误", dialog_open(b) and any(k in etxt.lower() for k in ["invalid trigger", "保存失败", "invalid"]), etxt[:500])
    c.eq("非法过滤条件未创建触发器", n0, len(trig_list()))
    b.fill_sel("#trigger-filter", RC_FILTER); time.sleep(0.3)
    clear_toasts(b)
    okok = dialog_click("保存")
    c.ok("点击保存提交", okok)
    c.ok("创建 record_change 成功提示", wait_toast(b, "触发器已创建", 7), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: bool(row_contains(RC_FILTER)), timeout=8, interval=0.3)
    r = row_contains(RC_FILTER)
    c.ok("列表出现 record_change 触发器行", "record_change" in r and "create,update" in r and "bcli_items" in r and "bcli_math.Add" in r, r[:400])
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("新建弹窗打开（object_event）", bool(wait_until(lambda: dialog_open(b), timeout=6, interval=0.25)))
    c.ok("切换事件类型为 object_event", choose_option(b, "#trigger-kind", "object_event", exact=True))
    b.fill_sel("#trigger-target", "images/*"); time.sleep(0.2)
    b.fill_sel("#trigger-events", "create,delete"); time.sleep(0.2)
    b.fill_sel("#trigger-filter", OBJ_FILTER); time.sleep(0.25)
    clear_toasts(b)
    dialog_click("保存")
    c.ok("创建 object_event 成功提示", wait_toast(b, "触发器已创建", 7), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: bool(row_contains(OBJ_FILTER)), timeout=8, interval=0.3)
    r2 = row_contains(OBJ_FILTER)
    c.ok("列表出现 object_event 触发器行", "object_event" in r2 and "images/*" in r2 and "create,delete" in r2, r2[:400])
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("新建弹窗打开（http）", bool(wait_until(lambda: dialog_open(b), timeout=6, interval=0.25)))
    c.ok("切换事件类型为 http", choose_option(b, "#trigger-kind", "http", exact=True))
    time.sleep(0.35)
    c.ok("http 类型隐藏目标输入框", not b.eval_value("Boolean(document.querySelector('#trigger-target'))"))
    c.ok("选择导出函数 Sub", choose_option(b, "#trigger-export", "Sub", exact=True))
    clear_toasts(b)
    dialog_click("保存")
    c.ok("创建 http 触发器成功提示", wait_toast(b, "触发器已创建", 7), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: any("http" in r.split(" ")[0] and "bcli_math.Sub" in r for r in rows()), timeout=8, interval=0.35)
    c.ok("列表出现 http 触发器行且显示调用按钮", bool(b.eval_value("""(() => { const rs=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}); return rs.some(r=>(r.innerText||'').includes('bcli_math.Sub') && [...r.querySelectorAll('button')].some(x=>(x.innerText||'').trim()==='调用')); })()""")), " | ".join(rows())[:700])
    clear_toasts(b)
    c.ok("点击 http 触发器调用按钮", row_click(b, "bcli_math.Sub", "调用"))
    time.sleep(0.5)
    c.contains("HTTP 调用确认弹窗", "确认调用此 HTTP 触发器？", dialog_text(b) or dialog_title(b))
    dialog_click("确定"); time.sleep(0.9)
    c.ok("调用触发器进入队列提示", wait_toast(b, "触发器已进入队列", 6), str(toasts(b)))
    items = trig_list()
    kinds = [it.get("kind") for it in items]
    filters = [it.get("filter") or "" for it in items]
    c.ok("后端已创建三种类型触发器且过滤条件落库", all(k in kinds for k in ["record_change", "object_event", "http"]) and any(RC_FILTER in f for f in filters) and any(OBJ_FILTER in f for f in filters), str(items)[:600])
    fx2 = load_fixtures()
    fx2["retest"] = {"rc_filter": RC_FILTER, "obj_filter": OBJ_FILTER, "ts": TS}
    save_fixtures(fx2)
    c.shot("tr-created")

# ================= TR-03 retest =================
with rec.case("TR-03", "触发器启停开关切换与刷新持久（重测）", "P1", "TR") as c:
    goto_tr()
    wait_until(lambda: bool(row_contains(RC_FILTER)), timeout=8, interval=0.3)
    before = row_switch_state(b, RC_FILTER)
    c.ok("读取原开关状态", before in (True, False), str(before))
    clear_toasts(b)
    r1 = row_switch(b, RC_FILTER, not before)
    c.ok("切换触发器开关", r1 in ("toggled", "already"), "before=%s result=%s" % (before, r1))
    c.ok("切换有成功 toast", wait_toast(b, "触发器已暂停", 6) or wait_toast(b, "触发器已启用", 6), str(toasts(b)))
    time.sleep(0.7)
    after = row_switch_state(b, RC_FILTER)
    c.ok("开关状态已变化", after == (not before), "before=%s after=%s" % (before, after))
    items = trig_list()
    hit = [it for it in items if (it.get("filter") or "") == RC_FILTER]
    c.eq("后端 enabled 与 UI 一致", after, hit[0].get("enabled") if hit else None)
    b.reload(wait_ms=1300); time.sleep(1.1)
    wait_until(lambda: bool(row_contains(RC_FILTER)), timeout=8, interval=0.3)
    c.eq("刷新后开关状态持久", after, row_switch_state(b, RC_FILTER))
    row_switch(b, RC_FILTER, before); time.sleep(0.8)
    c.eq("恢复原开关状态", before, row_switch_state(b, RC_FILTER))
    c.shot("tr-toggle")

# ================= TR-04 retest =================
with rec.case("TR-04", "编辑触发器：预填/修改过滤条件与目标并保存（重测）", "P1", "TR") as c:
    goto_tr()
    wait_until(lambda: bool(row_contains(RC_FILTER)), timeout=8, interval=0.3)
    btns = b.eval_json("""(() => { const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); const r=rows.find(r=>(r.innerText||'').includes(%s)); return r ? [...r.querySelectorAll('button')].filter(x=>{const q=x.getBoundingClientRect(); return q.width>0&&q.height>0;}).map(x=>(x.innerText||x.getAttribute('aria-label')||'').trim()) : []; })()""" % json.dumps(RC_FILTER))
    c.ok("列表提供编辑触发器入口", any("编辑" in x for x in (btns or [])), "row_buttons=%s" % btns)
    ok_find, out_find, err_find = b.find_row(RC_FILTER, button="编辑")
    c.ok("点击编辑打开编辑触发器弹窗", ok_find and bool(wait_until(lambda: dialog_open(b) and "编辑触发器" in dialog_title(b), timeout=6, interval=0.25)), (dialog_title(b) + " | " + dialog_text(b)[:160]) if dialog_open(b) else (err_find or out_find)[:300])
    c.ok("等函数列表加载后保存可用", bool(wait_until(lambda: dialog_btn_state("保存") is False, timeout=6, interval=0.3)), "save_disabled=%s" % dialog_btn_state("保存"))
    c.eq("编辑弹窗预填目标", "bcli_items", str(b.eval_value("document.querySelector('#trigger-target')?.value || ''")))
    c.eq("编辑弹窗预填过滤条件", RC_FILTER, str(b.eval_value("document.querySelector('#trigger-filter')?.value || ''")))
    c.eq("编辑弹窗预填事件", "create,update", str(b.eval_value("document.querySelector('#trigger-events')?.value || ''")))
    c.contains("编辑弹窗预填函数", "bcli_math", dialog_text(b))
    snap_edit = b.snap()
    kind_line = next((l for l in snap_edit.splitlines() if 'combobox' in l and ('事件类型' in l or 'record_change' in l)), "")
    c.ok("编辑时事件类型不可修改", "disabled" in kind_line, kind_line or snap_edit[:300])
    c.shot("tr-edit-prefill")
    EDIT_FILTER = 'status="open"'
    EDIT_TARGET = "bcli_items_edited"
    b.fill_sel("#trigger-target", EDIT_TARGET); time.sleep(0.2)
    b.fill_sel("#trigger-filter", EDIT_FILTER); time.sleep(0.3)
    clear_toasts(b)
    ok_save = dialog_click("保存")
    c.ok("点击保存提交编辑", ok_save)
    c.ok("保存编辑成功提示", wait_toast(b, "触发器已更新", 7), str(toasts(b)))
    c.ok("保存后编辑弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("列表显示新目标与新过滤条件", bool(wait_until(lambda: bool(row_contains(EDIT_FILTER)) and EDIT_TARGET in row_contains(EDIT_FILTER), timeout=8, interval=0.3)), " | ".join(rows())[:600])
    items = trig_list()
    hit = next((it for it in items if (it.get("filter") or "") == EDIT_FILTER), None)
    c.ok("后端已保存修改", bool(hit), str(items)[:500])
    if hit:
        c.eq("后端目标已更新", EDIT_TARGET, hit.get("target"))
        c.eq("编辑未改变事件类型", "record_change", hit.get("kind"))
        c.eq("编辑未改变函数绑定", "bcli_math", hit.get("func_file"))
    b.reload(wait_ms=1300); time.sleep(1.0)
    wait_until(lambda: bool(row_contains(EDIT_FILTER)), timeout=8, interval=0.3)
    c.ok("刷新后编辑结果保持", bool(row_contains(EDIT_FILTER)) and EDIT_TARGET in row_contains(EDIT_FILTER), " | ".join(rows())[:500])
    ok_find2, _, _ = b.find_row(EDIT_FILTER, button="编辑")
    if not ok_find2:
        row_click(b, EDIT_FILTER, "编辑")
    time.sleep(0.5)
    wait_until(lambda: dialog_open(b) and dialog_btn_state("保存") is False, timeout=6, interval=0.3)
    b.fill_sel("#trigger-target", "bcli_items"); time.sleep(0.2)
    b.fill_sel("#trigger-filter", RC_FILTER); time.sleep(0.3)
    clear_toasts(b)
    ok_save2 = dialog_click("保存")
    c.ok("复原保存成功", ok_save2 and wait_toast(b, "触发器已更新", 7), str(toasts(b)))
    c.ok("复原后弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("后端已复原过滤条件与目标", any((it.get("filter") or "") == RC_FILTER and it.get("target") == "bcli_items" for it in trig_list()), str(trig_list())[:400])
    c.shot("tr-edited")


# ================= TR-05 retest =================
with rec.case("TR-05", "删除触发器：确认/取消/移除（重测）", "P1", "TR") as c:
    goto_tr()
    wait_until(lambda: bool(row_contains(OBJ_FILTER)), timeout=8, interval=0.3)
    clear_toasts(b)
    c.ok("点击删除按钮", row_click(b, OBJ_FILTER, "删除"))
    time.sleep(0.5)
    c.contains("删除确认弹窗标题", "删除此触发器？", dialog_text(b) or dialog_title(b))
    b.click_button("取消"); time.sleep(0.5)
    c.ok("取消后触发器仍在列表", bool(row_contains(OBJ_FILTER)), " | ".join(rows())[:400])
    c.ok("取消后触发器仍在后端", any((it.get("filter") or "") == OBJ_FILTER for it in trig_list()))
    clear_toasts(b)
    c.ok("再次点击删除", row_click(b, OBJ_FILTER, "删除"))
    time.sleep(0.4)
    dialog_click("确定"); time.sleep(0.9)
    c.ok("删除成功提示", wait_toast(b, "触发器已删除", 6), str(toasts(b)))
    c.ok("删除后列表移除", bool(wait_until(lambda: not row_contains(OBJ_FILTER), timeout=7, interval=0.3)), " | ".join(rows())[:400])
    c.ok("删除后后端移除", not any((it.get("filter") or "") == OBJ_FILTER for it in trig_list()))
    c.shot("tr-deleted")

# ================= CR helpers =================
def goto_cron():
    prepare(b, "/console/cron-jobs", P1)
    b.goto("/console/cron-jobs", wait_ms=1200)
    wait_until(lambda: "定时任务列表" in body_text(b), timeout=9, interval=0.3)
    wait_until(lambda: any("bcli_cron_daily" in r for r in rows()), timeout=8, interval=0.3)
    time.sleep(0.4)

def goto_cron_page_with(needle, timeout=8):
    if wait_until(lambda: bool(row_contains(needle)), timeout=1.2, interval=0.25):
        return True
    for _ in range(6):
        if not click_js_exact(b, "下一页"):
            break
        time.sleep(0.55)
        if row_contains(needle):
            return True
    return bool(wait_until(lambda: bool(row_contains(needle)), timeout=timeout, interval=0.3))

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
CR_INT = "bcli_rt_int_%d" % TS
CR_ONCE = "bcli_rt_once_%d" % TS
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
    wait_until(lambda: any(CR_INT in r for r in rows()), timeout=8, interval=0.3)
    goto_cron_page_with(CR_INT)
    wait_until(lambda: bool(row_contains(CR_INT)), timeout=8, interval=0.3)
    r = row_contains(CR_INT)
    c.ok("列表显示每 2 小时与固定间隔", "每 2 小时" in r and "固定间隔" in r, r[:400])
    hit = [j for j in cron_list() if j.get("name") == CR_INT]
    c.ok("后端 interval_seconds=7200", bool(hit) and hit[0].get("interval_seconds") == 7200, str(hit)[:300])
    c.ok("打开新建弹窗（一次性）", open_cron_create())
    b.fill_sel("#cron-name", CR_ONCE); time.sleep(0.25)
    c.ok("切换为一次性执行", choose_radio("schedule-kind", "once")); time.sleep(0.4)
    c.ok("一次性显示执行时刻输入", bool(b.eval_value("Boolean(document.querySelector('#cron-run-at'))")))
    cron_pick_function("Add")
    time.sleep(0.4)
    c.eq("未填执行时刻时保存禁用", True, dialog_btn_state("确定"))
    future = (datetime.datetime.now() + datetime.timedelta(days=1, minutes=17)).strftime("%Y-%m-%dT%H:%M")
    b.fill_sel("#cron-run-at", future); time.sleep(0.25)
    v_fill = str(b.eval_value("document.querySelector('#cron-run-at')?.value || ''"))
    d_after_fill = dialog_btn_state("确定")
    c.obs("datetime-local fill 后模型状态", "fill_sel 后 input.value=%r，保存按钮 disabled=%r（目标函数选定后不需要额外 blur/change 事件）" % (v_fill, d_after_fill))
    set_dt_js("#cron-run-at", future)
    time.sleep(0.5)
    c.eq("填写执行时刻后保存可用", False, dialog_btn_state("确定"))
    b.fill_sel("#cron-input-json", "{}"); time.sleep(0.25)
    clear_toasts(b)
    dialog_click("确定")
    c.ok("创建一次性任务成功提示", wait_toast(b, "任务已创建：%s" % CR_ONCE, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: any(CR_ONCE in r for r in rows()), timeout=8, interval=0.3)
    goto_cron_page_with(CR_ONCE)
    wait_until(lambda: bool(row_contains(CR_ONCE)), timeout=8, interval=0.3)
    r2 = row_contains(CR_ONCE)
    c.ok("列表显示一次性任务", CR_ONCE in r2 and "一次性" in r2, r2[:400])
    hit2 = [j for j in cron_list() if j.get("name") == CR_ONCE]
    c.ok("后端创建 once 任务带 run_at", bool(hit2) and hit2[0].get("schedule_kind") == "once" and bool(hit2[0].get("run_at")), str(hit2)[:300])
    c.shot("cr-interval-once")

# ================= CR-06 retest =================
with rec.case("CR-06", "立即执行触发并查看运行记录/弹窗内再执行（重测）", "P1", "CR") as c:
    goto_cron()
    wait_until(lambda: any("bcli_cron_daily" in r for r in rows()), timeout=8, interval=0.3)
    clear_toasts(b)
    c.ok("点击行内立即执行", row_click(b, "bcli_cron_daily", "立即执行"))
    c.ok("自动打开运行记录弹窗", bool(wait_until(lambda: dialog_open(b) and "运行记录 · bcli_cron_daily" in dialog_title(b), timeout=7, interval=0.25)), dialog_title(b))
    c.ok("触发执行成功提示", wait_toast(b, "已触发", 7), str(toasts(b)))
    ok_done = wait_until(lambda: ("手动" in dialog_text(b)) and ("成功" in dialog_text(b) or "失败" in dialog_text(b)) and ("返回值" in dialog_text(b) or "错误" in dialog_text(b)), timeout=15, interval=0.45)
    dtxt = dialog_text(b)
    c.ok("运行记录收敛为成功并展示返回值", bool(ok_done) and "成功" in dtxt, dtxt[-700:])
    c.ok("记录展示耗时与完成时间", "耗时" in dtxt and "完成于" in dtxt, dtxt[-500:])
    c.ok("返回值包含函数响应 JSON", "sum" in dtxt or "dif" in dtxt, dtxt[-500:])
    c.ok("运行记录状态筛选可选择成功", choose_option(b, '[role=dialog] [role=combobox]', "成功", exact=True))
    time.sleep(0.7)
    c.ok("筛选成功仍有记录", "成功" in dialog_text(b), dialog_text(b)[-300:])
    c.ok("筛选可切回全部", choose_option(b, '[role=dialog] [role=combobox]', "全部", exact=True))
    time.sleep(0.6)
    def card_count():
        v = b.eval_value("(() => { const d=" + DIALOG_JS + "; return d ? [...d.querySelectorAll('div.rounded-lg.border')].length : 0; })()")
        return v or 0
    n_before = card_count()
    clear_toasts(b)
    ok_click = dialog_click("立即执行")
    c.ok("弹窗内再次立即执行按钮可点击", ok_click)
    c.ok("弹窗内再次立即执行有触发提示", wait_toast(b, "已触发", 7), str(toasts(b)))
    grew = wait_until(lambda: card_count() > n_before, timeout=10, interval=0.5)
    c.ok("运行记录数量增加", bool(grew), "before=%s after=%s" % (n_before, card_count()))
    c.obs("运行记录弹窗副标题次数", "弹窗副标题 bcli_math.Add · 已执行 N 次 为打开时 job 快照，执行成功后不刷新（列表页刷新后更新）")
    b.press("Escape"); time.sleep(0.6)
    c.ok("关闭运行记录弹窗", not dialog_open(b))
    c.shot("cr-runs")

# ================= CR-07 retest =================
CR07 = "bcli_rt_cr07_%d" % TS
CR07_DESC = "BCLI 定时 cron 任务 %d" % TS
with rec.case("CR-07", "定时任务启停与编辑预填/修改/恢复（重测）", "P1", "CR") as c:
    st, body = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": CR07, "description": CR07_DESC, "schedule_kind": "cron", "cron_expr": "30 3 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("API 准备测试定时任务", st in (200, 201), str(body)[:250])
    goto_cron()
    b.click_button("刷新"); time.sleep(1.0)
    wait_until(lambda: bool(row_contains(CR07)), timeout=8, interval=0.3)
    before = row_switch_state(b, CR07)
    clear_toasts(b)
    r1 = row_switch(b, CR07, not before)
    c.ok("切换定时任务开关", r1 in ("toggled", "already"), "before=%s result=%s" % (before, r1))
    c.ok("切换开关有成功提示", wait_toast(b, "已暂停 %s" % CR07, 6) or wait_toast(b, "已启用 %s" % CR07, 6), str(toasts(b)))
    time.sleep(0.7)
    after = row_switch_state(b, CR07)
    c.ok("开关状态变化", after == (not before), "before=%s after=%s" % (before, after))
    b.reload(wait_ms=1300); time.sleep(1.0)
    wait_until(lambda: bool(row_contains(CR07)), timeout=8, interval=0.3)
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
    wait_until(lambda: any("BCLI 编辑后描述 %d" % TS in r for r in rows()), timeout=8, interval=0.3)
    rows_txt = " | ".join(rows())
    c.ok("列表刷新显示新描述与表达式", ("BCLI 编辑后描述 %d" % TS) in rows_txt and "45 4 * * *" in rows_txt, rows_txt[:800])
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
CR_MISS = "bcli_rt_miss_%d" % TS
with rec.case("CR-08", "过期 once/目标缺失态/删除确认/只读权限/后端校验（重测）", "P2", "CR") as c:
    miss_fn = "bcli_rt_missfn_%d" % TS
    src = "package main\n\ntype Req struct { Name string \x60json:\"name\"\x60 }\ntype Res struct { Message string \x60json:\"message\"\x60 }\n\nfunc Hello(req Req) Res { return Res{Message: req.Name} }\n"
    stf, bf = api.post("/v1/projects/%s/gofunctions" % P1, {"name": miss_fn, "source": src, "activate": True}, token=FKEY)
    stc, bc = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": CR_MISS, "schedule_kind": "cron", "cron_expr": "0 6 * * *", "target_kind": "function", "func_file": miss_fn, "func_export": "Hello", "input_json": "{}"}, token=FKEY)
    std, _ = api.delete("/v1/projects/%s/gofunctions/%s" % (P1, miss_fn), token=FKEY)
    c.ok("准备目标缺失的定时任务", stf in (200, 201) and stc in (200, 201) and std in (200, 204), "fn=%s cron=%s del=%s" % (stf, stc, std))
    goto_cron()
    wait_until(lambda: any("bcli_cron_once_past" in r for r in rows()), timeout=8, interval=0.3)
    once_row = row_contains("bcli_cron_once_past")
    c.ok("过期 once 任务保持列表展示", "一次性" in once_row, once_row[:300])
    wait_until(lambda: bool(row_contains(CR_MISS)), timeout=8, interval=0.3)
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
    c.ok("删除后列表移除", bool(wait_until(lambda: not row_contains(CR_MISS), timeout=7, interval=0.3)), " | ".join(rows())[:400])
    c.ok("删除后后端移除", not any(j.get("name") == CR_MISS for j in cron_list()))
    st_ro, b_ro = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_rocron_%d" % TS, "schedule_kind": "cron", "cron_expr": "0 2 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=RKEY)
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
rt = fx2.setdefault("retest", {})
rt.update({"cr_int": CR_INT, "cr_once": CR_ONCE, "cr07": CR07, "cr07_desc": CR07_DESC, "ts": TS})
save_fixtures(fx2)
print("DONE retest-fn-tr-cr")
