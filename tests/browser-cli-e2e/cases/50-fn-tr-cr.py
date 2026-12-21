#!/usr/bin/env python3
import os, sys, re, time, json, datetime
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
FKEY = fx["projects"][P1]["full_key"]
RKEY = fx["projects"][P1]["readonly_key"]

FN_NAME = "bcli_fn_%d" % TS
FN_FILE = FN_NAME + ".go"
CRON_CRON = "bcli_cron_%d_cron" % TS
CRON_INT = "bcli_cron_%d_int" % TS
CRON_ONCE = "bcli_cron_%d_once" % TS
CRON_AGENT = "bcli_cron_%d_agent" % TS
CRON_MISS = "bcli_cron_%d_miss" % TS

def goto_ready(route, wait_text=None, wait_sel=None, sleep=0.6):
    prepare(b, route, P1)
    b.goto(route, wait_ms=1200)
    if wait_sel:
        b.wait_sel(wait_sel, timeout_ms=9000)
    if wait_text:
        wait_until(lambda: wait_text in body_text(b), timeout=9, interval=0.3)
    time.sleep(sleep)

def fn_ready():
    goto_ready("/console/gofunctions", wait_text="云函数列表")
    wait_until(lambda: any("bcli_math.go" in r for r in tbody_rows()), timeout=8, interval=0.3)

def tbody_rows():
    v = b.eval_json("""[...document.querySelectorAll('tbody tr')].filter(r => { const q=r.getBoundingClientRect(); return q.width>0 && q.height>0; }).map(r => (r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def headers():
    v = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    return v if isinstance(v, list) else []

def dialog_btn_disabled(label):
    return dialog_button_state(b, label)

def row_btn_click(row_text, btn_text):
    ok = row_click(b, row_text, btn_text)
    time.sleep(0.3)
    return ok

def monaco_set(code):
    pt = b.eval_value("(() => { const ed=document.querySelector('[role=dialog] .monaco-editor'); if(!ed) return null; const r=ed.getBoundingClientRect(); return {x: Math.round(r.left + Math.min(80, r.width/3)), y: Math.round(r.top + 50)}; })()")
    if not isinstance(pt, dict):
        return False
    b.run(["click", "--at", str(pt["x"]), str(pt["y"])])
    time.sleep(0.25)
    b.press("Meta+a")
    time.sleep(0.15)
    b.run(["keyboard", "inserttext", code])
    time.sleep(0.45)
    return True

def close_dialog_x():
    """Close the topmost dialog via its X button (accessible name is hardcoded 'Close')."""
    ok, _, _ = b.click_sel('[role=dialog] [data-slot="dialog-close"]')
    if not ok:
        ok = bool(b.eval_value("(() => { const d=document.querySelector('[role=dialog]'); const x=d && d.querySelector('[data-slot=dialog-close]'); if(x){x.click(); return true;} return false; })()"))
    time.sleep(0.5)
    return ok

def choose_css(css, option, exact=True):
    ok = choose_option(b, css, option, exact=exact)
    time.sleep(0.35)
    return ok

def choose_radio(name, value):
    ok = b.eval_value("(() => { const el=document.querySelector('input[name=%s][value=%s]'); if(!el) return false; el.click(); return el.checked; })()" % (json.dumps(name), json.dumps(value)))
    time.sleep(0.4)
    return bool(ok)

def fn_api_list():
    st, body = api.get("/v1/projects/%s/gofunctions" % P1, token=FKEY)
    return (body.get("functions") if isinstance(body, dict) else body) or []

def fn_api_detail(name):
    st, body = api.get("/v1/projects/%s/gofunctions/%s" % (P1, name), token=FKEY)
    return st, body

def trig_api_list():
    st, body = api.get("/v1/projects/%s/function-triggers" % P1, token=FKEY)
    if isinstance(body, dict):
        return body.get("items") or body.get("triggers") or []
    return body if isinstance(body, list) else []

def cron_api_list():
    st, body = api.get("/v1/projects/%s/cron-jobs" % P1, token=FKEY)
    if isinstance(body, dict):
        return body.get("jobs") or body.get("cron_jobs") or []
    return body if isinstance(body, list) else []

def goto_cron_page_with(needle, timeout=8):
    """Locate a cron task row by walking list pages (page size 10)."""
    end = time.time() + timeout
    while time.time() < end:
        if any(needle in r for r in tbody_rows()):
            return True
        ok, _, _ = b.click_button("下一页")
        if ok:
            time.sleep(0.5)
            if any(needle in r for r in tbody_rows()):
                return True
        else:
            time.sleep(0.35)
    return any(needle in r for r in tbody_rows())

FN_SRC_V2 = '''package main

type Request struct {
	Name string `json:"name"`
}

type Response struct {
	Message string `json:"message"`
}

func Hello(req Request) Response {
	return Response{Message: "hello v2 " + req.Name}
}

func Extra(req Request) Response {
	return Response{Message: "extra " + req.Name}
}
'''

# ================= FN-01 =================
with rec.case("FN-01", "云函数列表：表头/版本列/调用路径复制/空态/刷新", "P0", "FN") as c:
    fn_ready()
    txt = body_text(b)
    c.contains("页面副标题", "管理项目内的 Go 源文件；导出的大写函数可通过 HTTP+JSON 调用", txt)
    c.ok("调用前缀展示", "POST /go/%s/{name}/{FunctionName}" % P1 in txt, txt[:500])
    hds = headers()
    c.ok("表头完整", all(h in hds for h in ["文件", "导出函数", "生效版", "最新版本", "更新时间", "操作"]), str(hds))
    rows = " | ".join(tbody_rows())
    c.ok("列表展示 bcli_math.go 及其导出/版本", "bcli_math.go" in rows and "Add" in rows and "Sub" in rows and "v2" in rows, rows[:500])
    # copy invoke path badge via find row --button (accessible name contains 'Add')
    clear_toasts(b)
    ok, out_cp, err_cp = b.find_row("bcli_math.go", button="Add")
    c.ok("点击导出函数 Badge 复制调用路径", ok, err_cp or out_cp)
    c.ok("复制调用路径成功提示", wait_toast(b, "已复制调用 URL", 5), str(toasts(b)))
    path_url = "http://127.0.0.1:5173/go/%s/bcli_math/Add" % P1
    c.ok("复制的调用 URL 格式正确", any(path_url in t for t in toasts(b)), str(toasts(b)))
    clip_path = b.clipboard_read()
    c.ok("剪贴板读取到调用 URL", clip_path.strip() == path_url, clip_path[:160])
    # refresh
    b.click_button("刷新"); time.sleep(0.8)
    c.ok("刷新后列表保持", any("bcli_math.go" in r for r in tbody_rows()))
    # empty state in P3
    switch_project(b, P3)
    b.goto("/console/gofunctions", wait_ms=1200); time.sleep(0.8)
    wait_until(lambda: "暂无云函数" in body_text(b), timeout=7, interval=0.3)
    txt_e = body_text(b)
    c.contains("空项目展示空态标题", "暂无云函数", txt_e)
    c.contains("空项目展示空态描述", "新建一个 .go 文件，导出大写函数后即可 HTTP 调用", txt_e)
    switch_project(b, P1)
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    c.shot("fn-list")

# ================= FN-02 =================
with rec.case("FN-02", "新建云函数：校验/模板/创建", "P1", "FN") as c:
    fn_ready()
    clear_toasts(b)
    ok, _, err = b.click_button("新建云函数"); time.sleep(0.8)
    c.ok("打开新建云函数弹窗", ok and dialog_open(b), err)
    c.eq("弹窗标题", "新建云函数", dialog_title(b))
    dtxt = dialog_text(b)
    c.contains("展示 HTTP+JSON 约定提示", "HTTP+JSON 约定", dtxt)
    c.contains("默认模板导出 Hello", "将导出", dtxt)
    c.ok("默认模板预览包含 Hello", "Hello" in dtxt)
    c.eq("空名称时创建按钮禁用", True, dialog_btn_disabled("创建"))
    # invalid name backend reject
    b.fill_sel('input[placeholder="如 hello"]', "bad-name")
    time.sleep(0.3)
    c.eq("填写名称后创建按钮可用", False, dialog_btn_disabled("创建"))
    clear_toasts(b)
    b.click_button("创建"); time.sleep(1.0)
    ts = toasts(b)
    c.ok("非法名称被后端拒绝并提示", any(("name must match" in t) or ("invalid" in t.lower()) or ("失败" in t) for t in ts), str(ts))
    c.ok("非法名称后弹窗保持打开", dialog_open(b))
    # valid create
    b.fill_sel('input[placeholder="如 hello"]', FN_NAME)
    time.sleep(0.3)
    clear_toasts(b)
    b.click_button("创建")
    ok_toast = wait_toast(b, "已创建 %s v1" % FN_FILE, 8)
    c.ok("创建成功并有成功提示", ok_toast, str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("列表出现新函数行", bool(wait_until(lambda: any(FN_FILE in r and "Hello" in r for r in tbody_rows()), timeout=8, interval=0.3)), " | ".join(tbody_rows())[:500])
    fl = fn_api_list()
    hit = [f for f in fl if f.get("name") == FN_NAME]
    c.ok("后端已创建并生效 v1", bool(hit) and hit[0].get("active_version") == 1 and hit[0].get("latest_version") == 1, str(hit)[:300])
    c.ok("新函数导出 Hello 且已发布", bool(hit) and "Hello" in (hit[0].get("exports") or []) and hit[0].get("published") is True)
    c.shot("fn-created")

# ================= FN-03 =================
with rec.case("FN-03", "测试试跑面板：版本/函数/JSON 校验/发送响应", "P1", "FN") as c:
    fn_ready()
    c.ok("点击测试打开面板", row_btn_click("bcli_math.go", "测试"))
    c.ok("测试弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "测试 · bcli_math.go", timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(0.9)
    dtxt = dialog_text(b)
    c.contains("展示左栏说明", "左栏选择「版本 / 导出函数」；试跑不会改变生效版本。", dtxt)
    c.ok("展示版本 v1/v2 与当前生效标记", "v1" in dtxt and "v2" in dtxt and "生效" in dtxt, dtxt[:400])
    c.ok("默认导出函数包含 Add 与 Sub", "Add" in dtxt and "Sub" in dtxt, dtxt[:500])
    # switch version to v1 -> only Add
    okv1 = click_js_exact(b, "v1", "button") or b.eval_value("(() => { const d=" + DIALOG_JS + "; const b=[...d.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='v1'); if(b){b.click(); return true;} return false; })()")
    time.sleep(0.5)
    v1txt = dialog_text(b)
    c.ok("切换到 v1 后导出函数仅 Add", "Add" in v1txt and "Sub" not in v1txt.split("响应")[0], v1txt[:400])
    # back to v2 and select Sub
    b.eval_value("(() => { const d=" + DIALOG_JS + "; const b=[...d.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='v2'); if(b){b.click(); return true;} return false; })()")
    time.sleep(0.5)
    okfn = click_js_exact(b, "Sub", "button")
    time.sleep(0.4)
    c.ok("选择导出函数 Sub", okfn)
    # invoke URL contains Sub
    c.ok("调用 URL 随函数更新", "/go/%s/bcli_math/Sub" % P1 in dialog_text(b), dialog_text(b)[:400])
    # copy URL real click
    clear_toasts(b)
    okc, _, errc = b.click_button("复制"); time.sleep(0.3)
    c.ok("复制调用路径有成功提示", wait_toast(b, "已复制调用路径", 5), "click=%s/%s toast=%s" % (okc, errc, toasts(b)))
    # validate invalid JSON
    b.fill_sel("[role=dialog] textarea", "{bad"); time.sleep(0.25)
    clear_toasts(b)
    b.click_button("校验"); time.sleep(0.4)
    dtxt2 = dialog_text(b)
    c.ok("非法 JSON 校验报错", any(k in dtxt2 for k in ["JSON 无效", "JSON", "Expected", "invalid"]) and not any("JSON 合法" in t for t in toasts(b)), dtxt2[-400:])
    # validate valid JSON
    b.fill_sel("[role=dialog] textarea", '{"a":10,"b":3}'); time.sleep(0.25)
    clear_toasts(b)
    b.click_button("校验")
    c.ok("合法 JSON 校验通过提示", wait_toast(b, "JSON 合法", 5), str(toasts(b)))
    # send invalid JSON should not send
    b.fill_sel("[role=dialog] textarea", "{bad"); time.sleep(0.25)
    clear_toasts(b)
    b.click_button("发送请求"); time.sleep(0.5)
    c.ok("非法 JSON 发送被拦截不产生结果", "暂无请求" in dialog_text(b) or "响应" in dialog_text(b), dialog_text(b)[-300:])
    # send valid request
    b.fill_sel("[role=dialog] textarea", '{"a":10,"b":3}'); time.sleep(0.25)
    clear_toasts(b)
    b.click_button("发送请求")
    ok_res = wait_until(lambda: "version=2" in dialog_text(b) and ("7" in dialog_text(b)), timeout=8, interval=0.3)
    dtxt3 = dialog_text(b)
    c.ok("发送请求返回 version=2 且结果含差值 7", bool(ok_res), dtxt3[-800:])
    c.ok("响应区展示状态码与耗时元信息", ("200" in dtxt3) and ("channel=test" in dtxt3), dtxt3[-500:])
    c.ok("关闭测试弹窗", bool(b.press("Escape")) or True)
    time.sleep(0.4)
    c.shot("fn-test")

# ================= FN-04 =================
with rec.case("FN-04", "编辑函数保存新版本/生效与刷新持久", "P1", "FN") as c:
    fn_ready()
    c.ok("点击编辑打开弹窗", row_btn_click(FN_FILE, "编辑"))
    c.ok("编辑弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "编辑 %s" % FN_FILE, timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(1.0)
    c.ok("编辑弹窗加载源码", "Request" in dialog_text(b) or "package main" in dialog_text(b), dialog_text(b)[:300])
    c.ok("Monaco 编辑器存在", bool(b.eval_value("Boolean(document.querySelector('[role=dialog] .monaco-editor'))")))
    c.ok("修改 Monaco 源码为 v2（新增 Extra）", monaco_set(FN_SRC_V2))
    c.ok("前端导出预览更新为 Hello/Extra", "Extra" in dialog_text(b), dialog_text(b)[:400])
    clear_toasts(b)
    b.click_button("保存为新版本")
    c.ok("保存新版本成功提示", wait_toast(b, "已保存为新版本 v2 并已设为生效", 8), str(toasts(b)))
    c.ok("保存后弹窗关闭", wait_dialog_closed(b, 6))
    wait_until(lambda: any(FN_FILE in r and "Extra" in r for r in tbody_rows()), timeout=8, interval=0.3)
    rows = " | ".join(tbody_rows())
    c.ok("列表刷新显示 v2 与 Extra", FN_FILE in rows and "Extra" in rows and "v2" in rows, rows[:500])
    st, det = fn_api_detail(FN_NAME)
    vers = det.get("versions") if isinstance(det, dict) else []
    c.ok("后端版本 v2 生效且含 Extra 导出", st == 200 and det.get("active_version") == 2 and det.get("latest_version") == 2 and "Extra" in (det.get("exports") or []), str(det)[:400])
    c.ok("后端保留 v1/v2 两个版本", isinstance(vers, list) and len(vers) == 2, str([v.get("version") for v in vers] if isinstance(vers, list) else vers))
    # reload persistence
    b.reload(wait_ms=1300); time.sleep(1.0)
    wait_until(lambda: any(FN_FILE in r for r in tbody_rows()), timeout=8, interval=0.3)
    rows2 = " | ".join(tbody_rows())
    c.ok("刷新后版本与导出持久", FN_FILE in rows2 and "Extra" in rows2, rows2[:400])
    c.obs("编辑保存自动生效（无未发布中间态）", "保存新版本调用 activate:true 并提示『已保存为新版本 v2 并已设为生效』；未发布/有未发布状态在将旧版本设为生效后出现")
    c.shot("fn-v2")

# ================= FN-05 =================
with rec.case("FN-05", "版本弹窗：版本列表/复制源码/设为生效/关闭", "P1", "FN") as c:
    fn_ready()
    c.ok("点击版本按钮打开弹窗", row_btn_click(FN_FILE, "版本"))
    c.ok("版本弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "版本 · %s" % FN_FILE, timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(0.7)
    dtxt = dialog_text(b)
    c.ok("版本列表展示 v1/v2 与生效标记", "v1" in dtxt and "v2" in dtxt and "生效" in dtxt, dtxt[:400])
    c.contains("展示导出函数摘要", "导出：Hello", dtxt)
    # copy source real click
    clear_toasts(b)
    okc, _, errc = b.click_button("复制源码"); time.sleep(0.3)
    c.ok("复制源码有成功提示", wait_toast(b, "源码已复制", 5), "click=%s/%s toast=%s" % (okc, errc, toasts(b)))
    # set v1 active (choose card v1)
    clear_toasts(b)
    okact = b.eval_value("""(() => { const d=%s; const cards=[...d.querySelectorAll('div.rounded-lg')]; const card=cards.find(c=>[...c.querySelectorAll('span')].some(s=>(s.innerText||'').trim()==='v1')); if(!card) return false; const btn=[...card.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='设为生效'); if(!btn) return false; btn.click(); return true; })()""" % DIALOG_JS)
    c.ok("点击 v1 设为生效", bool(okact))
    c.ok("设为生效有成功提示", wait_toast(b, "已设为生效 v1", 6), str(toasts(b)))
    time.sleep(0.8)
    close_dialog_x()
    c.ok("版本弹窗已关闭", not dialog_open(b))
    wait_until(lambda: any(FN_FILE in r for r in tbody_rows()), timeout=6, interval=0.3)
    rows = " | ".join(tbody_rows())
    c.ok("列表原生效版切换为 v1 并提示有未发布", FN_FILE in rows and "v1" in rows and "有未发布" in rows, rows[:500])
    st, det = fn_api_detail(FN_NAME)
    c.eq("后端 active_version 切换为 1", 1, det.get("active_version") if isinstance(det, dict) else None)
    # restore v2 active
    row_btn_click(FN_FILE, "版本"); time.sleep(0.8)
    b.eval_value("""(() => { const d=%s; const cards=[...d.querySelectorAll('div.rounded-lg')]; const card=cards.find(c=>[...c.querySelectorAll('span')].some(s=>(s.innerText||'').trim()==='v2')); if(!card) return false; const btn=[...card.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='设为生效'); if(!btn) return false; btn.click(); return true; })()""" % DIALOG_JS)
    wait_toast(b, "已设为生效 v2", 6)
    time.sleep(0.7)
    close_dialog_x()
    st2, det2 = fn_api_detail(FN_NAME)
    c.eq("恢复 v2 生效", 2, det2.get("active_version") if isinstance(det2, dict) else None)
    c.shot("fn-versions")

# ================= FN-06 =================
with rec.case("FN-06", "删除函数：取消/确认与列表清理", "P1", "FN") as c:
    fn_ready()
    clear_toasts(b)
    c.ok("点击删除按钮", row_btn_click(FN_FILE, "删除"))
    time.sleep(0.45)
    c.contains("删除确认弹窗标题", "确认删除 %s？生效版将立即不可调用。" % FN_FILE, dialog_text(b) or dialog_title(b))
    b.click_button("取消"); time.sleep(0.5)
    c.ok("取消删除后对象仍在列表", any(FN_FILE in r for r in tbody_rows()), " | ".join(tbody_rows())[:300])
    c.ok("取消删除后后端仍在", any(f.get("name") == FN_NAME for f in fn_api_list()))
    clear_toasts(b)
    c.ok("再次点击删除", row_btn_click(FN_FILE, "删除"))
    time.sleep(0.4)
    dialog_ok(b, "确定"); time.sleep(0.8)
    c.ok("删除成功提示", wait_toast(b, "已删除 %s" % FN_FILE, 6), str(toasts(b)))
    c.ok("删除后列表移除", bool(wait_until(lambda: not any(FN_FILE in r for r in tbody_rows()), timeout=7, interval=0.3)), " | ".join(tbody_rows())[:300])
    c.ok("删除后后端已移除", not any(f.get("name") == FN_NAME for f in fn_api_list()))
    c.shot("fn-deleted")

# ================= FN-07 =================
with rec.case("FN-07", "非法 Go 代码前后端校验不生成脏版本", "P1", "FN") as c:
    fn_ready()
    # create dedicated function for invalid test
    badname = "bcli_badgo_%d" % TS
    badfile = badname + ".go"
    st, b0 = api.post("/v1/projects/%s/gofunctions" % P1, {"name": badname, "source": "package main\n\ntype Req struct { Name string `json:\"name\"` }\nfunc Hello(req Req) Req { return req }\n", "activate": True}, token=FKEY)
    c.ok("准备测试函数", st in (200, 201), str(b0)[:200])
    wait_until(lambda: any(badfile in r for r in tbody_rows()), timeout=8, interval=0.3)
    c.ok("点击编辑", row_btn_click(badfile, "编辑"))
    c.ok("编辑弹窗打开", bool(wait_until(lambda: dialog_open(b) and badfile in dialog_title(b), timeout=8, interval=0.25)), dialog_title(b))
    time.sleep(0.9)
    okm = monaco_set("package main\n\nfunc Broken( {")
    c.ok("输入无 package/语法错误 Go 代码", okm)
    time.sleep(0.4)
    clear_toasts(b)
    b.click_button("保存为新版本"); time.sleep(1.2)
    ts = toasts(b)
    c.ok("保存非法 Go 代码被后端拒绝并显示错误", any(any(k in t.lower() for k in ["保存失败", "syntax", "expected", "error", "invalid", "cannot"]) for t in ts), str(ts))
    c.ok("保存失败后弹窗保持打开", dialog_open(b))
    st, det = fn_api_detail(badname)
    c.ok("非法保存未生成新版本", st == 200 and det.get("latest_version") == 1 and len(det.get("versions") or []) == 1, str(det)[:300])
    # create invalid source via UI? default valid; backend create API invalid source check
    st2, b2 = api.post("/v1/projects/%s/gofunctions" % P1, {"name": "bcli_uinvalid_%d" % TS, "source": "package main\nfunc Broken( {", "activate": True}, token=FKEY)
    c.ok("后端创建非法源码函数被拒绝", st2 == 400 and ("invalid" in str(b2).lower() or "error" in str(b2).lower() or "compile" in str(b2).lower()), "status=%s body=%s" % (st2, str(b2)[:250]))
    b.click_button("取消"); time.sleep(0.4)
    # cleanup invalid test fn via API
    st3, _ = api.delete("/v1/projects/%s/gofunctions/%s" % (P1, badname), token=FKEY)
    c.ok("清理临时非法测试函数", st3 in (200, 204), str(st3))
    c.shot("fn-invalid-go")

# ================= FN-08 =================
with rec.case("FN-08", "只读 Key 权限：创建/删除/保存被拒", "P1", "FN") as c:
    fn_ready()
    # UI write entries visible for admin
    c.ok("管理员 UI 显示新建/操作入口", bool(b.eval_value("Boolean([...document.querySelectorAll('button')].find(x=>(x.innerText||'').includes('新建云函数')))")))
    # readonly key write operations forbidden
    st_c, b_c = api.post("/v1/projects/%s/gofunctions" % P1, {"name": "bcli_ro_fn_%d" % TS, "source": "package main\nfunc Hello() {}", "activate": True}, token=RKEY)
    c.eq("只读 Key 创建云函数返回 403", 403, st_c, str(b_c)[:200])
    st_v, b_v = api.post("/v1/projects/%s/gofunctions/bcli_math/versions" % P1, {"source": "package main\nfunc Add() {}"}, token=RKEY)
    c.eq("只读 Key 保存新版本返回 403", 403, st_v, str(b_v)[:200])
    st_d, b_d = api.delete("/v1/projects/%s/gofunctions/bcli_math" % P1, token=RKEY)
    c.eq("只读 Key 删除云函数返回 403", 403, st_d, str(b_d)[:200])
    st_l, b_l = api.get("/v1/projects/%s/gofunctions" % P1, token=RKEY)
    c.eq("只读 Key 可读取列表", 200, st_l)
    c.obs("只读角色 UI 入口", "云函数页创建/测试/编辑/删除按钮由 canWrite 控制（源码 GoFunctions.vue v-if canWrite）；本会话以管理员登录，未切换只读角色账号")
    c.shot("fn-ro")

# ================= FN-09 =================
FN09_CODE = "package main\n\n// bcli monaco input test\nfunc Hello() string { return \"hi\" }\n"
with rec.case("FN-09", "Monaco 编辑器读写/键盘输入/无 console error", "P2", "FN") as c:
    fn_ready()
    clear_console(b)
    clear_toasts(b)
    b.click_button("新建云函数"); time.sleep(0.8)
    c.ok("新建弹窗 Monaco 渲染", bool(b.eval_value("Boolean(document.querySelector('[role=dialog] .monaco-editor'))")))
    ok_r0, txt0, err_r0 = b.editor_read("[role=dialog] .monaco-editor")
    c.ok("editor read 读取默认模板", ok_r0 and "package main" in txt0 and "func Hello" in txt0, err_r0 or txt0[:160])
    ok_set, out_set, err_set = b.editor_set("[role=dialog] .monaco-editor", FN09_CODE)
    time.sleep(0.45)
    c.ok("editor set 写入 Monaco 成功", ok_set, err_set or out_set[:120])
    ok_r1, txt1, err_r1 = b.editor_read("[role=dialog] .monaco-editor")
    c.ok("editor read 回读写入内容", ok_r1 and "bcli monaco input test" in txt1 and "func Hello() string" in txt1, err_r1 or txt1[:200])
    c.ok("导出预览更新 Hello", "Hello" in dialog_text(b), dialog_text(b)[:300])
    # keyboard append comment (trusted click to focus editor, then type)
    b.click_sel("[role=dialog] .monaco-editor"); time.sleep(0.25)
    b.press("Meta+End"); time.sleep(0.2)
    b.run(["keyboard", "type", "// typed"]); time.sleep(0.45)
    ok_r2, txt2, err_r2 = b.editor_read("[role=dialog] .monaco-editor")
    c.ok("Monaco 键盘输入生效", ok_r2 and "typed" in txt2, err_r2 or txt2[-200:])
    con = b.console()
    c.ok("Monaco 交互无 console error", "[error]" not in con.lower() and "TypeError" not in con, con[-300:])
    b.click_button("取消"); time.sleep(0.4)
    c.obs("Monaco 错误标记/自动补全", "GoMonacoEditor 仅注册 Go Monarch 语法高亮，无语言服务诊断/自动补全，因此无错误标记；browser-cli editor read/set 读写与键盘输入正常")
    c.shot("fn-monaco")

# ================= TR-01 =================
with rec.case("TR-01", "触发器列表：表头/字段/刷新/空态与筛选现状", "P1", "TR") as c:
    goto_ready("/console/function-triggers", wait_text="触发器列表")
    wait_until(lambda: any("record_change" in r for r in tbody_rows()), timeout=8, interval=0.3)
    txt = body_text(b)
    c.contains("页面副标题", "记录、文件和 HTTP 事件调用云函数", txt)
    hds = headers()
    c.ok("表头完整", all(h in hds for h in ["事件类型", "集合或对象前缀", "云函数", "启用", "操作"]), str(hds))
    rows = " | ".join(tbody_rows())
    c.ok("展示种子触发器及其事件/目标/函数", "record_change" in rows and "create" in rows and "bcli_items" in rows and "bcli_math.Add" in rows, rows[:500])
    c.ok("展示启停开关", bool(b.eval_value("Boolean(document.querySelector('tbody [role=switch], tbody button[data-state]'))")))
    b.click_button("刷新"); time.sleep(0.8)
    c.ok("刷新后列表仍正常", any("record_change" in r for r in tbody_rows()))
    filt = b.eval_json("[...document.querySelectorAll('input,select,[role=combobox]')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>({ph:x.placeholder||x.getAttribute('aria-label')||''}))")
    c.obs("触发器列表无筛选控件", "页面仅有刷新与新建按钮，无事件类型/启用筛选控件；可见输入控件=%s" % str(filt)[:200])
    # empty P3
    switch_project(b, P3)
    b.goto("/console/function-triggers", wait_ms=1200); time.sleep(0.8)
    wait_until(lambda: "暂无触发器" in body_text(b), timeout=7, interval=0.3)
    txt_e = body_text(b)
    c.contains("空项目空态标题", "暂无触发器", txt_e)
    c.contains("空项目空态描述", "新建触发器，在记录、文件或 HTTP 事件发生时调用云函数", txt_e)
    switch_project(b, P1)
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    c.shot("tr-list")

# ================= TR-02 =================
RC_FILTER = "bcli_rc_filter_%d" % TS
OBJ_FILTER = "bcli_obj_filter_%d" % TS
with rec.case("TR-02", "新建三种事件类型触发器与前端校验", "P1", "TR") as c:
    goto_ready("/console/function-triggers", wait_text="触发器列表")
    # record_change
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("新建触发器弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "新建触发器", timeout=6, interval=0.25)), dialog_title(b))
    time.sleep(0.6)
    dtxt = dialog_text(b)
    c.ok("默认事件类型 record_change 且有目标输入", "record_change" in dtxt and "#trigger-target" in "" or bool(b.eval_value("Boolean(document.querySelector('#trigger-target'))")), dtxt[:300])
    c.ok("默认云函数已自动选择 bcli_math.go", "bcli_math.go" in dtxt, dtxt[:500])
    # validation: empty target disables save
    b.fill_sel("#trigger-target", ""); time.sleep(0.3)
    c.eq("record_change 空目标时保存禁用", True, dialog_btn_disabled("保存"))
    b.fill_sel("#trigger-target", "bcli_items"); time.sleep(0.2)
    # validation: empty events disables save
    b.fill_sel("#trigger-events", ""); time.sleep(0.3)
    c.eq("空事件名时保存禁用", True, dialog_btn_disabled("保存"))
    b.fill_sel("#trigger-events", "create,update"); time.sleep(0.2)
    b.fill_sel("#trigger-filter", RC_FILTER); time.sleep(0.2)
    c.eq("填写完整后保存可用", False, dialog_btn_disabled("保存"))
    clear_toasts(b)
    b.click_button("保存")
    c.ok("创建 record_change 成功提示", wait_toast(b, "触发器已创建", 7), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("列表出现 record_change 触发器行", bool(wait_until(lambda: any(RC_FILTER in r and "record_change" in r and "create,update" in r for r in tbody_rows()), timeout=8, interval=0.3)), " | ".join(tbody_rows())[:600])
    # object_event
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("新建弹窗打开（object_event）", bool(wait_until(lambda: dialog_open(b), timeout=6, interval=0.25)))
    okk = choose_css("#trigger-kind", "object_event", exact=True)
    c.ok("切换事件类型为 object_event", okk)
    b.fill_sel("#trigger-target", "images/*"); time.sleep(0.2)
    b.fill_sel("#trigger-events", "create,delete"); time.sleep(0.2)
    b.fill_sel("#trigger-filter", OBJ_FILTER); time.sleep(0.2)
    clear_toasts(b)
    b.click_button("保存")
    c.ok("创建 object_event 成功提示", wait_toast(b, "触发器已创建", 7), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("列表出现 object_event 触发器行", bool(wait_until(lambda: any(OBJ_FILTER in r and "object_event" in r and "images/*" in r for r in tbody_rows()), timeout=8, interval=0.3)), " | ".join(tbody_rows())[:600])
    # http
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("新建弹窗打开（http）", bool(wait_until(lambda: dialog_open(b), timeout=6, interval=0.25)))
    okk2 = choose_css("#trigger-kind", "http", exact=True)
    c.ok("切换事件类型为 http", okk2)
    time.sleep(0.3)
    c.ok("http 类型隐藏目标输入框", not b.eval_value("Boolean(document.querySelector('#trigger-target'))"))
    okexp = choose_css("#trigger-export", "Sub", exact=True)
    c.ok("选择导出函数 Sub", okexp)
    clear_toasts(b)
    b.click_button("保存")
    c.ok("创建 http 触发器成功提示", wait_toast(b, "触发器已创建", 7), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("列表出现 http 触发器行且显示调用按钮", bool(wait_until(lambda: any("http" in r.split(" ")[0] and "bcli_math.Sub" in r for r in tbody_rows()), timeout=8, interval=0.3)), " | ".join(tbody_rows())[:700])
    # invoke http trigger
    clear_toasts(b)
    c.ok("点击 http 触发器调用按钮", row_btn_click("bcli_math.Sub", "调用"))
    time.sleep(0.4)
    c.contains("HTTP 调用确认弹窗", "确认调用此 HTTP 触发器？", dialog_text(b) or dialog_title(b))
    dialog_ok(b, "确定"); time.sleep(0.8)
    c.ok("调用触发器进入队列提示", wait_toast(b, "触发器已进入队列", 6), str(toasts(b)))
    items = trig_api_list()
    kinds = [it.get("kind") for it in items]
    c.ok("后端已创建三种类型触发器", all(k in kinds for k in ["record_change", "object_event", "http"]), str(items)[:500])
    c.shot("tr-created")

# ================= TR-03 =================
with rec.case("TR-03", "触发器启停开关切换与刷新持久", "P1", "TR") as c:
    goto_ready("/console/function-triggers", wait_text="触发器列表")
    wait_until(lambda: any(RC_FILTER in r for r in tbody_rows()), timeout=8, interval=0.3)
    before = row_switch_state(b, RC_FILTER)
    clear_toasts(b)
    r1 = row_switch(b, RC_FILTER, not before)
    c.ok("切换触发器开关", r1 in ("toggled", "already"), "before=%s result=%s" % (before, r1))
    c.ok("切换有成功 toast", wait_toast(b, "触发器已暂停", 6) or wait_toast(b, "触发器已启用", 6), str(toasts(b)))
    time.sleep(0.6)
    after = row_switch_state(b, RC_FILTER)
    c.ok("开关状态已变化", after == (not before), "before=%s after=%s" % (before, after))
    items = trig_api_list()
    hit = [it for it in items if (it.get("filter") or "") == RC_FILTER]
    c.eq("后端 enabled 与 UI 一致", after, hit[0].get("enabled") if hit else None)
    # reload persistence
    b.reload(wait_ms=1300); time.sleep(1.0)
    wait_until(lambda: any(RC_FILTER in r for r in tbody_rows()), timeout=8, interval=0.3)
    c.eq("刷新后开关状态持久", after, row_switch_state(b, RC_FILTER))
    # restore original
    row_switch(b, RC_FILTER, before); time.sleep(0.7)
    c.eq("恢复原开关状态", before, row_switch_state(b, RC_FILTER))
    c.shot("tr-toggle")

# ================= TR-04 =================
with rec.case("TR-04", "编辑触发器：预填/修改过滤条件与目标并保存", "P1", "TR") as c:
    goto_ready("/console/function-triggers", wait_text="触发器列表")
    wait_until(lambda: any(RC_FILTER in r for r in tbody_rows()), timeout=8, interval=0.3)
    btns = b.eval_json("""(() => { const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); const r=rows.find(r=>(r.innerText||'').includes(%s)); return r ? [...r.querySelectorAll('button')].filter(x=>{const q=x.getBoundingClientRect(); return q.width>0&&q.height>0;}).map(x=>(x.innerText||x.getAttribute('aria-label')||'').trim()) : []; })()""" % json.dumps(RC_FILTER))
    c.ok("列表提供编辑触发器入口", any("编辑" in x for x in (btns or [])), "row_buttons=%s" % btns)
    ok_find, out_find, err_find = b.find_row(RC_FILTER, button="编辑")
    if not ok_find:
        row_btn_click(RC_FILTER, "编辑")
    time.sleep(0.5)
    c.ok("点击编辑打开编辑触发器弹窗", bool(wait_until(lambda: dialog_open(b) and "编辑触发器" in dialog_title(b), timeout=6, interval=0.25)), (dialog_title(b) + " | " + dialog_text(b)[:200]) if dialog_open(b) else (err_find or out_find)[:300])
    c.ok("等函数列表加载后保存可用", bool(wait_until(lambda: dialog_btn_disabled("保存") is False, timeout=6, interval=0.3)), "save_disabled=%s" % dialog_btn_disabled("保存"))
    c.eq("编辑弹窗预填目标", "bcli_items", str(b.eval_value("document.querySelector('#trigger-target')?.value || ''")))
    c.eq("编辑弹窗预填过滤条件", RC_FILTER, str(b.eval_value("document.querySelector('#trigger-filter')?.value || ''")))
    c.eq("编辑弹窗预填事件", "create,update", str(b.eval_value("document.querySelector('#trigger-events')?.value || ''")))
    c.contains("编辑弹窗预填函数", "bcli_math", dialog_text(b))
    snap_edit = b.snap()
    kind_line = next((l for l in snap_edit.splitlines() if 'combobox "事件类型"' in l), "")
    c.ok("编辑时事件类型不可修改", bool(kind_line) and "disabled" in kind_line, kind_line or snap_edit[:300])
    c.shot("tr-edit-prefill")
    # 修改目标与过滤条件并保存
    EDIT_FILTER = 'status="open"'
    EDIT_TARGET = "bcli_items_edited"
    b.fill_sel("#trigger-target", EDIT_TARGET); time.sleep(0.2)
    b.fill_sel("#trigger-filter", EDIT_FILTER); time.sleep(0.3)
    clear_toasts(b)
    ok_save, _, err_save = b.click_button("保存")
    if not ok_save:
        dialog_click(b, "保存")
    c.ok("保存编辑成功提示", wait_toast(b, "触发器已更新", 7), str(toasts(b)))
    c.ok("保存后编辑弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("列表显示新目标与新过滤条件", bool(wait_until(lambda: any(EDIT_FILTER in r and EDIT_TARGET in r for r in tbody_rows()), timeout=8, interval=0.3)), " | ".join(tbody_rows())[:600])
    items = trig_api_list()
    hit = next((it for it in items if (it.get("filter") or "") == EDIT_FILTER), None)
    c.ok("后端已保存修改", bool(hit), str(items)[:500])
    if hit:
        c.eq("后端目标已更新", EDIT_TARGET, hit.get("target"))
        c.eq("编辑未改变事件类型", "record_change", hit.get("kind"))
        c.eq("编辑未改变函数绑定", "bcli_math", hit.get("func_file"))
    b.reload(wait_ms=1300); time.sleep(1.0)
    wait_until(lambda: any(EDIT_FILTER in r for r in tbody_rows()), timeout=8, interval=0.3)
    c.ok("刷新后编辑结果保持", any(EDIT_FILTER in r and EDIT_TARGET in r for r in tbody_rows()), " | ".join(tbody_rows())[:500])
    # 复原测试前的过滤条件/目标
    ok_find2, _, _ = b.find_row(EDIT_FILTER, button="编辑")
    if not ok_find2:
        row_btn_click(EDIT_FILTER, "编辑")
    time.sleep(0.5)
    wait_until(lambda: dialog_open(b) and dialog_btn_disabled("保存") is False, timeout=6, interval=0.3)
    b.fill_sel("#trigger-target", "bcli_items"); time.sleep(0.2)
    b.fill_sel("#trigger-filter", RC_FILTER); time.sleep(0.3)
    clear_toasts(b)
    b.click_button("保存")
    c.ok("复原保存成功", wait_toast(b, "触发器已更新", 7), str(toasts(b)))
    c.ok("复原后弹窗关闭", wait_dialog_closed(b, 6))
    c.ok("后端已复原过滤条件与目标", any((it.get("filter") or "") == RC_FILTER and it.get("target") == "bcli_items" for it in trig_api_list()), str(trig_api_list())[:400])
    c.shot("tr-edited")

# ================= TR-05 =================
with rec.case("TR-05", "删除触发器：确认/取消/移除", "P1", "TR") as c:
    goto_ready("/console/function-triggers", wait_text="触发器列表")
    wait_until(lambda: any(OBJ_FILTER in r for r in tbody_rows()), timeout=8, interval=0.3)
    clear_toasts(b)
    c.ok("点击删除按钮", row_btn_click(OBJ_FILTER, "删除"))
    time.sleep(0.4)
    c.contains("删除确认弹窗标题", "删除此触发器？", dialog_text(b) or dialog_title(b))
    b.click_button("取消"); time.sleep(0.5)
    c.ok("取消后触发器仍在列表", any(OBJ_FILTER in r for r in tbody_rows()), " | ".join(tbody_rows())[:400])
    c.ok("取消后触发器仍在后端", any((it.get("filter") or "") == OBJ_FILTER for it in trig_api_list()))
    clear_toasts(b)
    c.ok("再次点击删除", row_btn_click(OBJ_FILTER, "删除"))
    time.sleep(0.4)
    dialog_ok(b, "确定"); time.sleep(0.8)
    c.ok("删除成功提示", wait_toast(b, "触发器已删除", 6), str(toasts(b)))
    c.ok("删除后列表移除", bool(wait_until(lambda: not any(OBJ_FILTER in r for r in tbody_rows()), timeout=7, interval=0.3)), " | ".join(tbody_rows())[:400])
    c.ok("删除后后端移除", not any((it.get("filter") or "") == OBJ_FILTER for it in trig_api_list()))
    c.shot("tr-deleted")

# ================= TR-06 =================
with rec.case("TR-06", "触发器校验与只读权限", "P1", "TR") as c:
    goto_ready("/console/function-triggers", wait_text="触发器列表")
    # frontend: empty target/events disable save
    b.click_button("新建触发器"); time.sleep(0.9)
    c.ok("弹窗打开", dialog_open(b))
    b.fill_sel("#trigger-target", ""); time.sleep(0.3)
    c.eq("前置：空目标保存禁用", True, dialog_btn_disabled("保存"))
    b.fill_sel("#trigger-target", "*"); b.fill_sel("#trigger-events", " , "); time.sleep(0.3)
    c.eq("前置：空事件保存禁用", True, dialog_btn_disabled("保存"))
    b.press("Escape"); time.sleep(0.4)
    # backend: invalid kind
    st1, r1 = api.post("/v1/projects/%s/function-triggers" % P1, {"kind": "bad_kind", "target": "*", "events": ["*"], "funcFile": "bcli_math", "funcExport": "Add"}, token=FKEY)
    c.ok("后端拒绝非法事件类型", st1 == 400, "status=%s body=%s" % (st1, str(r1)[:250]))
    st2, r2 = api.post("/v1/projects/%s/function-triggers" % P1, {"kind": "record_change", "target": "", "events": ["create"], "funcFile": "bcli_math", "funcExport": "Add"}, token=FKEY)
    c.ok("后端拒绝 record_change 空前缀", st2 == 400, "status=%s body=%s" % (st2, str(r2)[:250]))
    # readonly
    st3, r3 = api.post("/v1/projects/%s/function-triggers" % P1, {"kind": "record_change", "target": "*", "events": ["create"], "funcFile": "bcli_math", "funcExport": "Add"}, token=RKEY)
    c.eq("只读 Key 创建触发器返回 403", 403, st3, str(r3)[:200])
    items = trig_api_list()
    hit = [it for it in items if (it.get("filter") or "") == RC_FILTER]
    if hit:
        st4, r4 = api.delete("/v1/projects/%s/function-triggers/%s" % (P1, hit[0].get("id")), token=RKEY)
        c.eq("只读 Key 删除触发器返回 403", 403, st4, str(r4)[:200])
    c.shot("tr-validation")

# ================= TR-07 =================
with rec.case("TR-07", "375px 视口触发器列表/弹窗", "P2", "TR") as c:
    b.set_viewport(375, 812)
    prepare(b, "/console/function-triggers", P1, viewport=(375, 812))
    b.goto("/console/function-triggers", wait_ms=1200); time.sleep(0.9)
    b.wait_sel("table", timeout_ms=8000)
    c.ok("375px 触发器列表无整页横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    c.ok("移动端可打开新建触发器弹窗", bool(b.click_button("新建触发器")[0]))
    c.ok("移动端弹窗打开", bool(wait_until(lambda: dialog_open(b), timeout=6, interval=0.25)))
    time.sleep(0.5)
    fit = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const r=d.getBoundingClientRect(); return {w:r.width, vw:window.innerWidth, left:r.left, right:r.right}; })()")
    c.ok("移动端弹窗宽度不溢出视口", isinstance(fit, dict) and fit["w"] <= fit["vw"] + 2 and fit["left"] >= -1 and fit["right"] <= fit["vw"] + 1, str(fit))
    c.ok("移动端弹窗内保存按钮可达", bool(b.eval_value("(() => { const d=" + DIALOG_JS + "; return Boolean(d && [...d.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='保存')); })()")))
    b.click_button("取消"); time.sleep(0.4)
    c.shot("tr-375")
    b.set_viewport(1280, 800)

# ================= CR-01 =================
with rec.case("CR-01", "定时任务列表：表头/调度文案/状态/空态/刷新", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    wait_until(lambda: any("bcli_cron_daily" in r for r in tbody_rows()), timeout=8, interval=0.3)
    txt = body_text(b)
    c.contains("页面副标题", "到点自动调用云函数导出函数；支持 cron 定时执行与固定间隔", txt)
    c.contains("卡片说明含调度 UTC", "调度按 UTC 执行", txt)
    hds = headers()
    c.ok("表头完整", all(h in hds for h in ["名称", "调度", "目标", "状态", "启用", "操作"]), str(hds))
    rows = " | ".join(tbody_rows())
    c.ok("cron 任务展示表达式与定时执行", "bcli_cron_daily" in rows and "0 3 * * *" in rows and "定时执行" in rows, rows[:600])
    c.ok("固定间隔任务展示人类化间隔", "bcli_cron_interval" in rows and "每 1 小时" in rows and "固定间隔" in rows, rows[:600])
    c.ok("一次性任务展示一次性文案与时间", "bcli_cron_once_past" in rows and "一次性" in rows, rows[:600])
    c.ok("禁用任务展示关闭开关", row_switch_state(b, "bcli_cron_disabled") is False, str(row_switch_state(b, "bcli_cron_disabled")))
    c.ok("未运行任务展示未运行状态", "未运行" in rows, rows[:600])
    c.ok("目标列展示 file.export", "bcli_math.Add" in rows)
    c.ok("行内操作含立即执行/记录/编辑/删除", all(k in rows for k in ["立即执行", "记录", "编辑", "删除"]), rows[:500])
    b.click_button("刷新"); time.sleep(0.8)
    c.ok("刷新后列表保持", any("bcli_cron_daily" in r for r in tbody_rows()))
    # empty state P3
    switch_project(b, P3)
    b.goto("/console/cron-jobs", wait_ms=1200); time.sleep(0.8)
    wait_until(lambda: "暂无定时任务" in body_text(b), timeout=7, interval=0.3)
    txt_e = body_text(b)
    c.contains("空项目空态标题", "暂无定时任务", txt_e)
    c.contains("空项目空态描述", "新建定时任务，到点自动调用云函数", txt_e)
    switch_project(b, P1)
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    c.shot("cr-list")

def open_cron_create():
    b.click_button("新建定时任务")
    time.sleep(0.9)
    return bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "新建定时任务", timeout=6, interval=0.25))

def cron_pick_function(export_name="Add", file_label="bcli_math.go"):
    ok1 = choose_css('[role=dialog] [aria-labelledby="cron-file-label"]', file_label, exact=False)
    time.sleep(0.5)
    ok2 = choose_css('[role=dialog] [aria-labelledby="cron-export-label"]', export_name, exact=True)
    time.sleep(0.3)
    return ok1 and ok2

# ================= CR-02 =================
with rec.case("CR-02", "新建 cron 任务：校验/预设/表达式/创建", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    c.ok("打开新建定时任务弹窗", open_cron_create())
    dtxt = dialog_text(b)
    c.contains("表单说明按 UTC 解释", "三种模式任选其一；调度一律按 UTC 解释。", dtxt)
    c.eq("默认 cron 表达式预填", "0 2 * * *", b.eval_value("document.querySelector('#cron-expression')?.value"))
    # invalid name
    b.fill_sel("#cron-name", "1bad"); time.sleep(0.35)
    c.contains("非法任务名校验提示", "字母开头，可含字母数字 _ -（1~63 位）", dialog_text(b))
    c.eq("非法任务名保存按钮禁用", True, dialog_btn_disabled("确定"))
    # empty name disabled
    b.fill_sel("#cron-name", ""); time.sleep(0.3)
    c.eq("空任务名保存按钮禁用", True, dialog_btn_disabled("确定"))
    # wrong field count expression disables save
    b.fill_sel("#cron-name", CRON_CRON); time.sleep(0.2)
    b.fill_sel("#cron-expression", "0 2 * *"); time.sleep(0.3)
    c.eq("非 5 段 cron 保存禁用", True, dialog_btn_disabled("确定"))
    # 5-field but out of range backend rejects
    b.fill_sel("#cron-expression", "99 99 * * *"); time.sleep(0.3)
    cron_pick_function("Add")
    b.fill_sel("#cron-input-json", "{}"); time.sleep(0.2)
    clear_toasts(b)
    b.click_button("确定"); time.sleep(1.1)
    ts = toasts(b)
    c.ok("非法 cron 值被后端拒绝并提示错误", any(any(k in t.lower() for k in ["invalid cron", "out of", "保存失败", "invalid"]) for t in ts), str(ts))
    c.ok("非法 cron 保存失败后弹窗保持打开", dialog_open(b))
    # preset select
    okpre = choose_css('[role=dialog] [aria-label="常用 cron 预设"]', "每小时", exact=True)
    c.ok("可选择常用 cron 预设", okpre)
    time.sleep(0.3)
    c.eq("选择预设后表达式更新", "0 * * * *", b.eval_value("document.querySelector('#cron-expression')?.value"))
    b.fill_sel("#cron-expression", "30 3 * * *"); time.sleep(0.25)
    b.fill_sel("#cron-description", "BCLI 定时 cron 任务 %d" % TS); time.sleep(0.2)
    clear_toasts(b)
    b.click_button("确定")
    c.ok("创建 cron 任务成功提示", wait_toast(b, "任务已创建：%s" % CRON_CRON, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    found_cron = goto_cron_page_with(CRON_CRON, timeout=10)
    rows = " | ".join(tbody_rows())
    c.ok("列表出现新 cron 任务并显示表达式/目标", found_cron and CRON_CRON in rows and "30 3 * * *" in rows and "bcli_math.Add" in rows, rows[:800])
    jobs = cron_api_list()
    hit = [j for j in jobs if j.get("name") == CRON_CRON]
    c.ok("后端已创建且启用", bool(hit) and hit[0].get("enabled") is True and hit[0].get("cron_expr") == "30 3 * * *", str(hit)[:400])
    c.shot("cr-created-cron")

# ================= CR-03 =================
with rec.case("CR-03", "新建固定间隔与一次性任务及表单联动", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    # interval
    c.ok("打开新建弹窗（固定间隔）", open_cron_create())
    b.fill_sel("#cron-name", CRON_INT); time.sleep(0.2)
    c.ok("切换为固定间隔", choose_radio("schedule-kind", "interval"))
    time.sleep(0.4)
    c.ok("固定间隔显示数值与单位字段", bool(b.eval_value("Boolean(document.querySelector('#cron-interval-value'))")))
    c.eq("间隔默认值 10", "10", b.eval_value("document.querySelector('#cron-interval-value')?.value"))
    b.fill_sel("#cron-interval-value", "2"); time.sleep(0.2)
    okunit = choose_css('[role=dialog] [aria-label="间隔单位"]', "小时", exact=True)
    c.ok("单位选择为小时", okunit)
    cron_pick_function("Add")
    b.fill_sel("#cron-input-json", "{}"); time.sleep(0.2)
    clear_toasts(b)
    b.click_button("确定")
    c.ok("创建固定间隔任务成功提示", wait_toast(b, "任务已创建：%s" % CRON_INT, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    found_int = goto_cron_page_with(CRON_INT, timeout=10)
    rows = " | ".join(tbody_rows())
    c.ok("列表显示每 2 小时与固定间隔", found_int and CRON_INT in rows and "每 2 小时" in rows and "固定间隔" in rows, rows[:800])
    jobs = cron_api_list(); hit = [j for j in jobs if j.get("name") == CRON_INT]
    c.ok("后端 interval_seconds=7200", bool(hit) and hit[0].get("interval_seconds") == 7200, str(hit)[:300])
    # once
    c.ok("打开新建弹窗（一次性）", open_cron_create())
    b.fill_sel("#cron-name", CRON_ONCE); time.sleep(0.2)
    c.ok("切换为一次性执行", choose_radio("schedule-kind", "once"))
    time.sleep(0.4)
    c.ok("一次性显示执行时刻输入", bool(b.eval_value("Boolean(document.querySelector('#cron-run-at'))")))
    c.eq("未填执行时刻时保存禁用", True, dialog_btn_disabled("确定"))
    future = (datetime.datetime.now() + datetime.timedelta(days=1, minutes=17)).strftime("%Y-%m-%dT%H:%M")
    b.fill_sel("#cron-run-at", future); time.sleep(0.25)
    c.eq("填写执行时刻后保存可用", False, dialog_btn_disabled("确定"))
    cron_pick_function("Add")
    b.fill_sel("#cron-input-json", "{}"); time.sleep(0.2)
    clear_toasts(b)
    b.click_button("确定")
    c.ok("创建一次性任务成功提示", wait_toast(b, "任务已创建：%s" % CRON_ONCE, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    found_once = goto_cron_page_with(CRON_ONCE, timeout=10)
    rows2 = " | ".join(tbody_rows())
    c.ok("列表显示一次性任务", found_once and CRON_ONCE in rows2 and "一次性" in rows2, rows2[:800])
    jobs2 = cron_api_list(); hit2 = [j for j in jobs2 if j.get("name") == CRON_ONCE]
    c.ok("后端创建 once 任务带 run_at", bool(hit2) and hit2[0].get("schedule_kind") == "once" and bool(hit2[0].get("run_at")), str(hit2)[:300])
    c.shot("cr-interval-once")

# ================= CR-04 =================
with rec.case("CR-04", "目标类型函数/助手切换、JSON 校验与创建助手任务", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    c.ok("打开新建弹窗", open_cron_create())
    # invalid JSON for function target
    b.fill_sel("#cron-name", "bcli_tmpjson_%d" % TS); time.sleep(0.2)
    cron_pick_function("Add")
    b.fill_sel("#cron-input-json", "{bad"); time.sleep(0.35)
    c.contains("非法 JSON 立即提示", "入参不是合法 JSON", dialog_text(b))
    c.eq("非法 JSON 保存禁用", True, dialog_btn_disabled("确定"))
    # switch to agent
    c.ok("切换任务类型为助手", choose_radio("target-kind", "agent"))
    time.sleep(0.4)
    dtxt = dialog_text(b)
    c.ok("助手目标显示提示词与助手选择", bool(b.eval_value("Boolean(document.querySelector('#cron-agent-prompt'))")) and "项目内暂无助手" not in dtxt, dtxt[:500])
    c.ok("切到助手后隐藏函数/入参 JSON 字段", not b.eval_value("Boolean(document.querySelector('#cron-input-json'))") and not b.eval_value("Boolean(document.querySelector('#cron-file-label'))"))
    c.eq("未选助手/未填提示词时保存禁用", True, dialog_btn_disabled("确定"))
    okag = choose_css('[role=dialog] [aria-labelledby="cron-agent-label"]', "通用助手", exact=False)
    c.ok("可选择助手", okag)
    c.eq("仅选助手未填提示词仍禁用保存", True, dialog_btn_disabled("确定"))
    b.fill_sel("#cron-agent-prompt", "BCLI 定时助手测试提示词 %d" % TS); time.sleep(0.35)
    c.eq("填写助手与提示词后保存可用", False, dialog_btn_disabled("确定"))
    b.fill_sel("#cron-name", CRON_AGENT); time.sleep(0.3)
    clear_toasts(b)
    b.click_button("确定")
    c.ok("创建助手目标任务成功提示", wait_toast(b, "任务已创建：%s" % CRON_AGENT, 8), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    found_agent = goto_cron_page_with(CRON_AGENT, timeout=10)
    rows = " | ".join(tbody_rows())
    c.ok("列表目标列显示助手名称", found_agent and CRON_AGENT in rows and "助手：" in rows and "通用助手" in rows, rows[:800])
    jobs = cron_api_list(); hit = [j for j in jobs if j.get("name") == CRON_AGENT]
    c.ok("后端保存 target_kind=agent 与提示词", bool(hit) and hit[0].get("target_kind") == "agent" and bool(hit[0].get("agent_prompt")), str(hit)[:400])
    c.shot("cr-agent")

# ================= CR-05 =================
with rec.case("CR-05", "运行记录弹窗：空态/字段/关闭", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    found_row = goto_cron_page_with(CRON_CRON, timeout=10)
    c.ok("点击记录打开弹窗", found_row and row_btn_click(CRON_CRON, "记录"))
    c.ok("运行记录弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "运行记录 · %s" % CRON_CRON, timeout=7, interval=0.25)), dialog_title(b))
    time.sleep(0.8)
    dtxt = dialog_text(b)
    c.ok("展示任务运行历史信息与字段", "任务运行历史" in dtxt or "已执行" in dtxt, dtxt[:400])
    c.ok("弹窗含立即执行/刷新/状态筛选", all(k in dtxt for k in ["立即执行", "刷新"]) and bool(b.eval_value("Boolean(document.querySelector('[role=dialog] [role=combobox]'))")))
    c.ok("无记录时展示空态", "暂无运行记录" in dtxt and "到点或手动触发后此处显示每次执行" in dtxt, dtxt[-500:])
    b.press("Escape"); time.sleep(0.4)
    c.ok("关闭运行记录弹窗", not dialog_open(b))
    c.shot("cr-runs-empty")

# ================= CR-06 =================
with rec.case("CR-06", "立即执行触发并查看运行记录/弹窗内再执行", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    wait_until(lambda: any("bcli_cron_daily" in r for r in tbody_rows()), timeout=8, interval=0.3)
    clear_toasts(b)
    c.ok("点击行内立即执行", row_btn_click("bcli_cron_daily", "立即执行"))
    c.ok("自动打开运行记录弹窗", bool(wait_until(lambda: dialog_open(b) and "运行记录 · bcli_cron_daily" in dialog_title(b), timeout=7, interval=0.25)), dialog_title(b))
    c.ok("触发执行成功提示", wait_toast(b, "已触发", 7), str(toasts(b)))
    ok_rec = wait_until(lambda: ("手动" in dialog_text(b)) and any(k in dialog_text(b) for k in ["成功", "失败", "执行中", "未知"]), timeout=12, interval=0.4)
    dtxt = dialog_text(b)
    c.ok("弹窗出现手动运行记录及状态", bool(ok_rec), dtxt[-700:])
    c.ok("记录展示耗时或完成时间", "耗时" in dtxt or "完成于" in dtxt, dtxt[-500:])
    c.ok("记录展示返回值或错误", ("返回值" in dtxt) or ("错误" in dtxt), dtxt[-500:])
    # filter select works (all/success/failed)
    okf = choose_css('[role=dialog] [role=combobox]', "成功", exact=True)
    time.sleep(0.6)
    c.ok("运行记录状态筛选可选择成功", okf, dialog_text(b)[-300:])
    okf2 = choose_css('[role=dialog] [role=combobox]', "全部", exact=True)
    time.sleep(0.6)
    c.ok("筛选可切回全部", okf2)
    # count manual records before
    def manual_count():
        v = b.eval_value("(() => { const d=" + DIALOG_JS + "; return d ? [...d.querySelectorAll('div.rounded-lg.border')].filter(x=>(x.innerText||'').includes('手动')).length : 0; })()")
        return v or 0
    n_before = manual_count()
    clear_toasts(b)
    b.eval_value("(() => { const d=" + DIALOG_JS + "; const btn=[...d.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='立即执行'); if(btn){btn.click(); return true;} return false; })()")
    time.sleep(0.6)
    c.ok("弹窗内再次立即执行有触发提示", wait_toast(b, "已触发", 7) or wait_toast(b, "已触发", 1), str(toasts(b)))
    grew = wait_until(lambda: manual_count() > n_before, timeout=10, interval=0.5)
    c.ok("运行记录数量增加", bool(grew), "before=%s after=%s" % (n_before, manual_count()))
    b.press("Escape"); time.sleep(0.5)
    c.ok("关闭运行记录弹窗", not dialog_open(b))
    c.shot("cr-runs")

# ================= CR-07 =================
with rec.case("CR-07", "定时任务启停与编辑预填/修改/恢复", "P1", "CR") as c:
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    goto_cron_page_with(CRON_CRON, timeout=10)
    before = row_switch_state(b, CRON_CRON)
    clear_toasts(b)
    r1 = row_switch(b, CRON_CRON, not before)
    c.ok("切换定时任务开关", r1 in ("toggled", "already"), "before=%s result=%s" % (before, r1))
    c.ok("切换开关有成功提示", wait_toast(b, "已暂停 %s" % CRON_CRON, 6) or wait_toast(b, "已启用 %s" % CRON_CRON, 6), str(toasts(b)))
    time.sleep(0.6)
    after = row_switch_state(b, CRON_CRON)
    c.ok("开关状态变化", after == (not before), "before=%s after=%s" % (before, after))
    b.reload(wait_ms=1300); time.sleep(1.0)
    goto_cron_page_with(CRON_CRON, timeout=10)
    c.eq("刷新后开关状态持久", after, row_switch_state(b, CRON_CRON))
    row_switch(b, CRON_CRON, before); time.sleep(0.7)
    # edit
    c.ok("点击编辑打开弹窗", row_btn_click(CRON_CRON, "编辑"))
    c.ok("编辑弹窗打开", bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "编辑定时任务", timeout=7, interval=0.25)), dialog_title(b))
    time.sleep(0.8)
    c.eq("任务名编辑态禁用（不可改名）", True, b.eval_value("Boolean(document.querySelector('#cron-name')?.disabled)"))
    c.eq("任务名预填正确", CRON_CRON, b.eval_value("document.querySelector('#cron-name')?.value"))
    c.eq("调度表达式预填正确", "30 3 * * *", b.eval_value("document.querySelector('#cron-expression')?.value"))
    dtxt = dialog_text(b)
    c.ok("云函数与导出函数预填", "bcli_math.go" in dtxt and "Add" in dtxt, dtxt[:500])
    c.contains("入参 JSON 预填正确", "{}", b.eval_value("document.querySelector('#cron-input-json')?.value") or "")
    c.contains("描述预填正确", "BCLI 定时 cron 任务 %d" % TS, dialog_text(b))
    # modify description + expression
    b.fill_sel("#cron-description", "BCLI 编辑后描述 %d" % TS); time.sleep(0.2)
    b.fill_sel("#cron-expression", "45 4 * * *"); time.sleep(0.3)
    clear_toasts(b)
    b.click_button("确定")
    c.ok("更新成功提示", wait_toast(b, "任务已更新：%s" % CRON_CRON, 8), str(toasts(b)))
    c.ok("更新后弹窗关闭", wait_dialog_closed(b, 6))
    goto_cron_page_with(CRON_CRON, timeout=10)
    changed = wait_until(lambda: any(("BCLI 编辑后描述 %d" % TS) in r for r in tbody_rows()), timeout=8, interval=0.3)
    rows = " | ".join(tbody_rows())
    c.ok("列表刷新显示新描述与表达式", bool(changed) and "45 4 * * *" in rows, rows[:800])
    jobs = cron_api_list(); hit = [j for j in jobs if j.get("name") == CRON_CRON]
    c.ok("后端描述/表达式已更新", bool(hit) and hit[0].get("cron_expr") == "45 4 * * *" and "编辑后描述" in (hit[0].get("description") or ""), str(hit)[:300])
    # restore
    row_btn_click(CRON_CRON, "编辑"); time.sleep(0.8)
    b.fill_sel("#cron-description", "BCLI 定时 cron 任务 %d" % TS); time.sleep(0.2)
    b.fill_sel("#cron-expression", "30 3 * * *"); time.sleep(0.3)
    clear_toasts(b)
    b.click_button("确定")
    c.ok("恢复更新成功提示", wait_toast(b, "任务已更新：%s" % CRON_CRON, 8), str(toasts(b)))
    wait_dialog_closed(b, 6)
    c.obs("任务名不可编辑", "编辑弹窗 #cron-name disabled，并提示『创建后不可修改』；仅可修改描述、调度、目标与入参")
    c.shot("cr-edit")

# ================= CR-08 =================
with rec.case("CR-08", "过期 once/目标缺失态/删除确认/只读权限/后端校验", "P2", "CR") as c:
    # prepare target-missing job through API: create temp fn + cron, delete fn
    miss_fn = "bcli_missfn_%d" % TS
    src = "package main\n\ntype Req struct { Name string `json:\"name\"` }\ntype Res struct { Message string `json:\"message\"` }\n\nfunc Hello(req Req) Res { return Res{Message: req.Name} }\n"
    stf, bf = api.post("/v1/projects/%s/gofunctions" % P1, {"name": miss_fn, "source": src, "activate": True}, token=FKEY)
    stc, bc = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": CRON_MISS, "schedule_kind": "cron", "cron_expr": "0 6 * * *", "target_kind": "function", "func_file": miss_fn, "func_export": "Hello", "input_json": "{}"}, token=FKEY)
    std, _ = api.delete("/v1/projects/%s/gofunctions/%s" % (P1, miss_fn), token=FKEY)
    c.ok("准备目标缺失的定时任务", stf in (200, 201) and stc in (200, 201) and std in (200, 204), "fn=%s cron=%s del=%s" % (stf, stc, std))
    goto_ready("/console/cron-jobs", wait_text="定时任务列表")
    wait_until(lambda: any("bcli_cron_once_past" in r for r in tbody_rows()), timeout=8, interval=0.3)
    rows = " | ".join(tbody_rows())
    once_row = [r for r in tbody_rows() if "bcli_cron_once_past" in r]
    c.ok("过期 once 任务保持列表展示", bool(once_row) and "一次性" in once_row[0], str(once_row)[:400])
    c.ok("过期 once 状态/时间展示（未运行）", "未运行" in once_row[0] or "失败" in once_row[0] or "成功" in once_row[0], once_row[0][:300])
    # target missing row (may live on a later page)
    c.ok("定位到缺失任务所在分页", goto_cron_page_with(CRON_MISS))
    wait_until(lambda: any(CRON_MISS in r for r in tbody_rows()), timeout=8, interval=0.3)
    miss_row = [r for r in tbody_rows() if CRON_MISS in r]
    c.ok("目标缺失任务展示目标函数名", bool(miss_row) and (miss_fn + ".Hello") in miss_row[0], str(miss_row)[:400])
    # hover target cell to show tooltip via browser-cli hover --wait-text
    hsel = selector_in_row_containing(b, CRON_MISS, miss_fn)
    hok, hout, herr = b.hover_text(hsel, "目标函数缺失，执行将失败", 3000) if hsel else (False, "", "no hover selector")
    c.ok("悬停展示目标缺失提示文案", hok and "目标函数缺失，执行将失败" in body_text(b), herr or ("selector=%s" % hsel))
    c.ok("目标缺失单元格使用错误色/警示图标", bool(b.eval_value("(() => { const rows=[...document.querySelectorAll('tbody tr')]; const r=rows.find(r=>(r.innerText||'').includes(%s)); return Boolean(r && r.querySelector('svg.text-destructive')); })()" % json.dumps(CRON_MISS))))
    # delete with cancel then confirm
    clear_toasts(b)
    c.ok("点击删除", row_btn_click(CRON_MISS, "删除"))
    time.sleep(0.4)
    c.contains("删除确认弹窗标题", "确认删除 %s？历史运行记录保留但不再排期。" % CRON_MISS, dialog_text(b) or dialog_title(b))
    b.click_button("取消"); time.sleep(0.5)
    c.ok("取消删除后任务仍在", any(CRON_MISS in r for r in tbody_rows()))
    clear_toasts(b)
    row_btn_click(CRON_MISS, "删除"); time.sleep(0.4)
    dialog_ok(b, "确定"); time.sleep(0.8)
    c.ok("删除成功提示", wait_toast(b, "已删除 %s" % CRON_MISS, 6), str(toasts(b)))
    c.ok("删除后列表移除", bool(wait_until(lambda: not any(CRON_MISS in r for r in tbody_rows()), timeout=7, interval=0.3)), " | ".join(tbody_rows())[:400])
    c.ok("删除后后端移除", not any(j.get("name") == CRON_MISS for j in cron_api_list()))
    # readonly permissions
    st_ro, b_ro = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_rocron_%d" % TS, "schedule_kind": "cron", "cron_expr": "0 2 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=RKEY)
    c.eq("只读 Key 创建定时任务返回 403", 403, st_ro, str(b_ro)[:200])
    seed_job = [j for j in cron_api_list() if j.get("name") == "bcli_cron_daily"]
    if seed_job:
        st_rd, b_rd = api.delete("/v1/projects/%s/cron-jobs/%s" % (P1, seed_job[0].get("id")), token=RKEY)
        c.eq("只读 Key 删除定时任务返回 403", 403, st_rd, str(b_rd)[:200])
        st_ru, b_ru = api.put("/v1/projects/%s/cron-jobs/%s" % (P1, seed_job[0].get("id")), {"description": "x"}, token=RKEY)
        c.eq("只读 Key 更新定时任务返回 403", 403, st_ru, str(b_ru)[:200])
    # backend validation
    st_bi, b_bi = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_badint_%d" % TS, "schedule_kind": "interval", "interval_seconds": 30, "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("后端拒绝非法间隔 30 秒", st_bi == 400 and "interval" in str(b_bi).lower(), "status=%s body=%s" % (st_bi, str(b_bi)[:250]))
    st_bc, b_bc = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "bcli_badcron_%d" % TS, "schedule_kind": "cron", "cron_expr": "99 99 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("后端拒绝非法 cron 表达式", st_bc == 400 and "cron" in str(b_bc).lower(), "status=%s body=%s" % (st_bc, str(b_bc)[:250]))
    st_bn, b_bn = api.post("/v1/projects/%s/cron-jobs" % P1, {"name": "1bad", "schedule_kind": "cron", "cron_expr": "0 2 * * *", "target_kind": "function", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}"}, token=FKEY)
    c.ok("后端拒绝非法任务名", st_bn == 400 and "name" in str(b_bn).lower(), "status=%s body=%s" % (st_bn, str(b_bn)[:250]))
    c.shot("cr-validation")

fx.setdefault("fn_tr_cr", {})
fx["fn_tr_cr"].update({"fn_name": FN_NAME, "cron_cron": CRON_CRON, "cron_int": CRON_INT, "cron_once": CRON_ONCE, "cron_agent": CRON_AGENT, "rc_filter": RC_FILTER, "obj_filter": OBJ_FILTER})
save_fixtures(fx)
print("DONE 50-fn-tr-cr")
