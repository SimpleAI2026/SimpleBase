#!/usr/bin/env python3
import os, sys, re, time, json, base64, subprocess
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
TMP = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), ".state", "tmp")
os.makedirs(TMP, exist_ok=True)
DL_DIR = os.path.join(rec.run_dir, "downloads")
os.makedirs(DL_DIR, exist_ok=True)

# ---------------- API helpers ----------------
def api_ready():
    b.set_viewport(1280, 800)
    prepare(b, "/console/api-preview", P1)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=9000)
    time.sleep(0.5)

def api_search(q):
    b.fill_sel('input[placeholder="搜索端点"]', q)
    time.sleep(0.55)

def api_select(method, path):
    needle = (method + " " + path).lower()
    api_search(needle)
    time.sleep(0.35)
    expr = """(() => {
      const t = %s;
      const norm = s => (s || '').replace(/\s+/g, ' ').trim();
      const bs = [...document.querySelectorAll('aside button')].filter(x => { const r = x.getBoundingClientRect(); return r.width > 0 && r.height > 0; });
      const hit = bs.find(x => { const k = norm(x.innerText).toLowerCase(); return k === t || k.startsWith(t + ' '); });
      if (!hit) return false;
      hit.click();
      return true;
    })()""" % json.dumps(needle)
    ok = bool(b.eval_value(expr))
    time.sleep(0.35)
    api_search("")
    time.sleep(0.55)
    return ok

def api_selected_path():
    v = b.eval_value("(() => { const c=document.querySelector('section code'); return c ? c.innerText.trim() : ''; })()")
    return v or ""

def api_input_val(ph):
    v = b.eval_value("(document.querySelector('input[placeholder=%s]')?.value ?? null)" % json.dumps(ph))
    return v

def api_wait_input(ph, expected=None, timeout=5):
    if expected is None:
        return bool(wait_until(lambda: bool((api_input_val(ph) or '').strip()), timeout=timeout, interval=0.25))
    return bool(wait_until(lambda: api_input_val(ph) == expected, timeout=timeout, interval=0.25))

def api_snippets():
    v = b.eval_json("[...document.querySelectorAll('section.grid pre.sb-code')].map(e => e.innerText || '')")
    return v if isinstance(v, list) else []

def api_snippet_labels():
    v = b.eval_json("[...document.querySelectorAll('section.grid p')].map(e => (e.innerText||'').trim())")
    return v if isinstance(v, list) else []

def api_response_text():
    v = b.eval_value("(() => { const ps=[...document.querySelectorAll('p')].filter(p => /^响应 · /.test((p.innerText||'').trim())); return ps.length ? ps[0].parentElement.innerText : ''; })()")
    return v or ""

def api_click_run():
    ok, _, err = b.click_button("发送请求")
    time.sleep(0.25)
    return ok, err

# ---------------- S3 helpers ----------------
S3_PREFIX_SEL = 'input[placeholder="前缀筛选，如 images/"]'

def s3_ready():
    b.set_viewport(1280, 800)
    prepare(b, "/console/s3", P1)
    b.wait_sel(S3_PREFIX_SEL, timeout_ms=9000)
    time.sleep(0.7)

def s3_set_prefix(text, wait=0.9):
    b.fill_sel(S3_PREFIX_SEL, text)
    time.sleep(wait)

def s3_rows():
    v = b.eval_json("""[...document.querySelectorAll('tbody tr')].filter(r => { const q=r.getBoundingClientRect(); return q.width>0 && q.height>0; }).map(r => (r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def s3_wait_row(key, timeout=8):
    return bool(wait_until(lambda: any(key in t for t in s3_rows()), timeout=timeout, interval=0.3))

def s3_wait_no_row(key, timeout=6):
    return bool(wait_until(lambda: not any(key in t for t in s3_rows()), timeout=timeout, interval=0.3))

def s3_click_folder(folder):
    ok, _, _ = b.find_row(folder, button=folder)
    if not ok:
        expr = """(() => { const t=%s; const bs=[...document.querySelectorAll('tbody button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); const b=bs.find(x=>(x.innerText||'').replace(/\s+/g,' ').trim()===t); if(b){b.click(); return true;} return false; })()""" % json.dumps(folder)
        ok = bool(b.eval_value(expr))
    time.sleep(0.8)
    return ok

def s3_row_btn(key, btn_text):
    ok, _, _ = b.find_row(key, button=btn_text)
    if not ok:
        expr = """(() => { const key=%s, btn=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const bs=[...r.querySelectorAll('button')].filter(x=>{const q=x.getBoundingClientRect(); return q.width>0&&q.height>0;}); const t=bs.find(x=>(x.innerText||'').trim()===btn)||bs.find(x=>(x.innerText||'').includes(btn)); if(t && !t.disabled){t.click(); return true;} } return false; })()""" % (json.dumps(key), json.dumps(btn_text))
        ok = bool(b.eval_value(expr))
    time.sleep(0.35)
    return ok

def s3_row_switch(key, want):
    expr = """(() => { const key=%s, want=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const sw=r.querySelector('[role=switch], button[data-state]'); if(!sw) continue; const on = sw.getAttribute('aria-checked')==='true' || sw.getAttribute('data-state')==='checked'; if (on !== want) { sw.click(); return 'clicked'; } return 'already'; } return 'notfound'; })()""" % (json.dumps(key), "true" if want else "false")
    r = b.eval_value(expr)
    time.sleep(0.6)
    return r

def s3_row_public_info(key):
    expr = """(() => { const key=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const sw=r.querySelector('[role=switch], button[data-state]'); const link=r.querySelector('.sb-public-url a'); return { checked: sw ? (sw.getAttribute('aria-checked')==='true' || sw.getAttribute('data-state')==='checked') : null, url: link ? link.getAttribute('href') : '' }; } return null; })()""" % json.dumps(key)
    return b.eval_value(expr)

def s3_upload(path, timeout=12):
    ok, out, err = b.ok(["upload", "input[type=file]", path])
    return ok, out, err

def s3_preview_open_ready(name, timeout=8):
    return bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == name, timeout=timeout, interval=0.25))

def make_file(name, data):
    p = os.path.join(TMP, name)
    mode = "wb" if isinstance(data, bytes) else "w"
    with open(p, mode) as f:
        f.write(data)
    return p

def pub_paths():
    st, body = api.get("/v1/projects/%s/s3/public" % P1, token=api.token)
    if isinstance(body, dict):
        return body.get("paths") or []
    return []

text_name = "bcli_s3_upload_%d.txt" % TS
cn_name = "bcli_中文_%d.txt" % TS
empty_name = "bcli_empty_%d.txt" % TS
png_name = "bcli_pixel_%d.png" % TS
toobig_name = "bcli_toobig_%d.bin" % TS
del_name = "bcli_delete_%d.txt" % TS
bigtxt_name = "bcli_bigtext_%d.txt" % TS
PNG_1X1 = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")

# ================= API-01 =================
with rec.case("API-01", "分组列表加载/折叠/搜索过滤/模块文案", "P1", "API") as c:
    api_ready()
    txt = body_text(b)
    c.contains("页面标题说明", "从当前路由表生成文档与调用示例", txt)
    c.ok("搜索框存在", bool(b.eval_value("Boolean(document.querySelector('input[placeholder=\"搜索端点\"]'))")))
    groups = b.eval_json("[...document.querySelectorAll('aside button[aria-expanded]')].map(x => ({name:(x.innerText||'').replace(/\\s+/g,' ').trim(), expanded:x.getAttribute('aria-expanded')}))")
    c.ok("分组列表加载（>=5 组）", isinstance(groups, list) and len(groups) >= 5, str(groups)[:500])
    gnames = " ".join([g.get("name", "") for g in (groups or [])])
    c.ok("中文模块文案存在", any(k in gnames for k in ["数据管理", "运维治理", "数据库", "Key-Value", "云函数与自动化"]), gnames[:400])
    # collapse / expand first group
    target_group = None
    for g in (groups or []):
        if "数据管理" in g.get("name", ""):
            target_group = g
            break
    if not target_group and groups:
        target_group = groups[0]
    gname = (target_group or {}).get("name", "").rsplit(" ", 1)[0]
    def group_state():
        return b.eval_value("(() => { const bs=[...document.querySelectorAll('aside button[aria-expanded]')]; const g=bs.find(x=>(x.innerText||'').replace(/\\s+/g,' ').trim().startsWith(%s)); return g ? g.getAttribute('aria-expanded') : null; })()" % json.dumps(gname))
    before_exp = group_state()
    b.eval_value("(() => { const bs=[...document.querySelectorAll('aside button[aria-expanded]')]; const g=bs.find(x=>(x.innerText||'').replace(/\\s+/g,' ').trim().startsWith(%s)); if(g){g.click();} return true; })()" % json.dumps(gname))
    time.sleep(0.4)
    after_collapse = group_state()
    b.eval_value("(() => { const bs=[...document.querySelectorAll('aside button[aria-expanded]')]; const g=bs.find(x=>(x.innerText||'').replace(/\\s+/g,' ').trim().startsWith(%s)); if(g){g.click();} return true; })()" % json.dumps(gname))
    time.sleep(0.4)
    after_expand = group_state()
    c.ok("分组可折叠/展开", bool(before_exp) and after_collapse != before_exp and after_expand == before_exp, "before=%s toggled1=%s toggled2=%s group=%s" % (before_exp, after_collapse, after_expand, gname))
    # search filter
    api_search("databases")
    time.sleep(0.5)
    txt2 = body_text(b)
    c.ok("搜索命中显示 databases 端点", "/v1/projects/{projectID}/databases" in txt2, txt2[:500])
    api_search("zzzz_no_such_endpoint_bcli")
    time.sleep(0.55)
    txt3 = body_text(b)
    c.contains("无匹配有空态", "没有符合当前筛选条件的结果", txt3)
    c.ok("搜索无结果时不显示端点按钮", not b.eval_value("Boolean(document.querySelector('aside button:not([aria-expanded])'))"))
    api_search("")
    time.sleep(0.4)
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    c.shot("api-groups")

# ================= API-02 =================
with rec.case("API-02", "参数自动填充与切换端点重置/查询参数编辑", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("选中列出数据库端点", ok)
    c.ok("projectID 自动填充为当前项目", api_wait_input("projectID", P1), "value=%r" % api_input_val("projectID"))
    sn = api_snippets()
    c.ok("cURL 路径替换 projectID", any("/v1/projects/%s/databases" % P1 in s for s in sn), str(sn)[:400])
    # endpoint with databaseID dependency
    ok2 = api_select("GET", "/v1/projects/{projectID}/databases/{databaseID}/schema")
    c.ok("选中数据库 Schema 端点", ok2)
    api_wait_input("projectID", P1)
    time.sleep(0.8)
    db_val = api_input_val("databaseID")
    dbid = fx["projects"][P1].get("db_id")
    c.ok("databaseID 自动填充为当前项目唯一数据库", bool(db_val) and (db_val == dbid or (dbid is None)), "databaseID=%r expected=%r" % (db_val, dbid))
    # manual edit databaseID
    b.fill_sel('input[placeholder="databaseID"]', "bcli_manual_db")
    time.sleep(0.3)
    sn2 = api_snippets()
    c.ok("路径参数可手动编辑", any("bcli_manual_db" in s for s in sn2), str(sn2)[:300])
    # endpoint without path-only params resets query
    b.fill_sel('input[placeholder="limit=20&offset=0"]', "limit=5")
    time.sleep(0.3)
    sn3 = api_snippets()
    c.ok("查询字符串编辑反映到代码片段", any("?limit=5" in s for s in sn3), str(sn3)[:300])
    ok3 = api_select("GET", "/v1/projects/{projectID}/s3/objects")
    c.ok("切换端点成功", ok3)
    time.sleep(0.7)
    c.ok("切换端点后 projectID 仍自动带当前项目", api_wait_input("projectID", P1), "value=%r" % api_input_val("projectID"))
    qval = b.eval_value("(document.querySelector('input[placeholder=\"limit=20&offset=0\"]')?.value ?? null)")
    c.eq("切换端点后查询字符串重置", "", qval)
    c.ok("切换端点后旧响应清空", api_response_text() == "", api_response_text()[:120])
    c.shot("api-params")

# ================= API-03 =================
with rec.case("API-03", "路径预览占位符替换/编码/复制 cURL", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/databases/{databaseID}/schema")
    c.ok("选中多占位符端点", ok)
    api_wait_input("projectID", P1)
    time.sleep(0.8)
    dbid = fx["projects"][P1].get("db_id") or ""
    b.fill_sel('input[placeholder="databaseID"]', dbid)
    time.sleep(0.4)
    sn = api_snippets()
    joined = "\n".join(sn)
    c.ok("路径占位符全部替换", "{projectID}" not in joined and "{databaseID}" not in joined and ("/v1/projects/%s/databases/%s/schema" % (P1, dbid)) in joined, joined[:600])
    # encoding via go function params
    ok2 = api_select("GET", "/go/{projectID}/{name}/{functionName}")
    c.ok("选中云函数 GET 端点", ok2)
    api_wait_input("projectID", P1)
    time.sleep(0.4)
    b.fill_sel('input[placeholder="name"]', "a b")
    time.sleep(0.2)
    b.fill_sel('input[placeholder="functionName"]', "x/y")
    time.sleep(0.4)
    sn2 = api_snippets()
    c.ok("路径参数执行 URL 编码", any("/go/%s/a%%20b/x%%2Fy" % P1 in s for s in sn2), str(sn2)[:500])
    copy_meta = b.eval_json("[...document.querySelectorAll('button[data-copy-snippet]')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>({label:x.getAttribute('data-copy-snippet'), text:(x.innerText||'').trim()}))")
    c.ok("页面提供复制 cURL 按钮", isinstance(copy_meta, list) and any(x.get("label") == "cURL" and x.get("text") == "复制" for x in copy_meta), "copy_buttons=%s" % copy_meta)
    clear_toasts(b)
    rc_c, out_c, err_c = b.run(["click", 'button[data-copy-snippet="cURL"]'])
    time.sleep(0.5)
    c.ok("点击复制 cURL 按钮", rc_c == 0, err_c or out_c)
    c.ok("复制成功 toast 提示", wait_toast(b, "已复制", 5), str(toasts(b)))
    clip_c = b.clipboard_read()
    c.ok("剪贴板为路径已替换编码的 cURL", clip_c.startswith("curl -X GET") and ("/go/%s/a%%20b/x%%2Fy" % P1) in clip_c, clip_c[:260])
    c.log("复制按钮文案", str(copy_meta))
    c.shot("api-path-preview")

# ================= API-04 =================
with rec.case("API-04", "Try it out 试跑/响应展示/异常提示", "P1", "API") as c:
    api_ready()
    clear_errors(b)
    ok = api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("选中可试跑 GET 端点", ok, "selected_path=%s" % api_selected_path())
    c.eq("端点标题路径正确", "/v1/projects/{projectID}/databases", api_selected_path())
    api_wait_input("projectID", P1)
    okr, errr = api_click_run()
    c.ok("点击发送请求", okr, errr)
    got = wait_until(lambda: "响应 · 200" in api_response_text(), timeout=8, interval=0.3)
    resp = api_response_text()
    c.ok("响应区展示状态码 200", got and "响应 · 200" in resp, resp[:300])
    c.contains("响应体包含数据库列表数据", "bcli_main", resp)
    # invalid JSON validation (POST endpoint)
    ok2 = api_select("POST", "/v1/projects/{projectID}/databases")
    c.ok("选中写请求端点", ok2)
    api_wait_input("projectID", P1)
    time.sleep(0.4)
    b.fill_sel("textarea", "{bad json")
    time.sleep(0.25)
    api_click_run()
    time.sleep(0.4)
    txt = body_text(b)
    c.contains("非法 JSON 请求体校验提示", "请求体必须是合法 JSON", txt)
    # required parameter validation
    ok3 = api_select("GET", "/go/{projectID}/{name}/{functionName}")
    c.ok("选中云函数 GET 端点", ok3)
    api_wait_input("projectID", P1)
    b.fill_sel('input[placeholder="name"]', "")
    time.sleep(0.25)
    api_click_run()
    time.sleep(0.4)
    c.contains("必填路径参数缺失提示", "请填写路径参数 name", body_text(b))
    # real 404 response
    ok4 = api_select("GET", "/v1/projects/{projectID}/agents/{agentID}")
    c.ok("选中助手详情端点", ok4)
    api_wait_input("projectID", P1)
    time.sleep(1.2)
    b.fill_sel('input[placeholder="agentID"]', "bcli_missing_agent")
    b.press("Escape")
    c.ok("agentID 参数已输入", bool(wait_until(lambda: api_input_val("agentID") == "bcli_missing_agent", timeout=3, interval=0.2)), "val=%r" % api_input_val("agentID"))
    time.sleep(0.4)
    api_click_run()
    got404 = wait_until(lambda: "响应 · 404" in api_response_text(), timeout=8, interval=0.3)
    c.ok("失败响应展示 404 状态码与错误体", got404 and "响应 · 404" in api_response_text(), api_response_text()[:400])
    c.obs("404 响应交互", "页面将 404 作为响应区状态码展示（未抛 validationError），错误体可见")
    c.shot("api-tryit")

# ================= API-05 =================
with rec.case("API-05", "非 tryable 端点提示与禁用发送", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/logs/export")
    c.ok("选中非 tryable 端点（日志导出）", ok)
    time.sleep(0.5)
    txt = body_text(b)
    c.contains("展示不可试跑说明", "该流式、下载或 provider 回调端点不支持页面试跑", txt)
    disabled = b.eval_value("(() => { const bs=[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); const x=bs.find(b=>(b.innerText||'').trim()==='发送请求'); return x ? x.disabled : null; })()")
    c.eq("发送请求按钮禁用", True, disabled)
    # another non-tryable endpoint
    ok2 = api_select("GET", "/v1/projects/{projectID}/s3/objects/content")
    c.ok("选中下载对象端点", ok2)
    time.sleep(0.5)
    c.contains("下载端点同样提示不可试跑", "该流式、下载或 provider 回调端点不支持页面试跑", body_text(b))
    c.shot("api-not-tryable")

# ================= API-06 =================
with rec.case("API-06", "设置页签限频说明/校验/保存/恢复默认", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("选中项目范围端点", ok)
    api_wait_input("projectID", P1)
    ok_tab, _, err_tab = b.click_tab("设置")
    c.ok("切换到设置页签", ok_tab, err_tab)
    time.sleep(0.8)
    txt = body_text(b)
    c.contains("限频说明展示", "限制每个调用令牌", txt)
    c.ok("展示当前生效/全局默认", "当前生效" in txt and "全局默认" in txt and "60/s" in txt and "300/min" in txt, txt[:800])
    c.contains("展示可设置范围", "可设置范围 1 ~ 100000", txt)
    # fill by label using keyboard
    def fill_label_input(label, value):
        okf = b.eval_value("(() => { const l=[...document.querySelectorAll('label')].find(x=>(x.innerText||'').trim()===%s); const i=l?.parentElement?.querySelector('input'); if(!i) return false; i.focus(); i.select(); return document.activeElement===i; })()" % json.dumps(label))
        if not okf:
            return False
        if str(value) == "":
            b.press("Backspace")
        else:
            b.run(["keyboard", "type", str(value)])
        time.sleep(0.25)
        return True
    # invalid order: perMinute < perSecond
    fill_label_input("每秒上限", "100")
    fill_label_input("每分钟上限", "50")
    clear_toasts(b)
    b.click_button("保存"); time.sleep(0.5)
    txt_bad = body_text(b)
    c.contains("每分钟小于每秒校验提示", "每分钟上限不能小于每秒上限", txt_bad)
    c.ok("非法值不触发保存成功提示", not any("限频已保存" in t for t in toasts(b)), str(toasts(b)))
    # valid save 5/s 30/min
    fill_label_input("每秒上限", "5")
    fill_label_input("每分钟上限", "30")
    clear_toasts(b)
    b.click_button("保存")
    c.ok("保存成功有反馈", wait_toast(b, "限频已保存并立即生效", 5), str(toasts(b)))
    # reload & verify persistence
    b.reload(wait_ms=1200); time.sleep(1.0)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=8000)
    api_select("GET", "/v1/projects/{projectID}/databases")
    time.sleep(0.8)
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=5000)
    # select again persists endpoint? reload loses selected endpoint; reselect then settings
    b.click_tab("设置"); time.sleep(0.8)
    txt2 = body_text(b)
    c.ok("刷新后限频规则持久（项目规则 5/s · 30/min）", "项目规则" in txt2 and "5/s" in txt2 and "30/min" in txt2, txt2[:600])
    # reset default
    clear_toasts(b)
    b.click_button("恢复默认"); time.sleep(0.5)
    c.contains("恢复默认确认弹窗", "恢复默认限频", dialog_text(b) or dialog_title(b))
    dialog_ok(b, "确定"); time.sleep(0.6)
    c.ok("恢复默认有成功反馈", wait_toast(b, "已恢复默认限频", 5), str(toasts(b)))
    time.sleep(0.6)
    txt3 = body_text(b)
    c.ok("恢复默认后回到全局默认 60/s · 300/min", "全局默认" in txt3 and "60/s" in txt3 and "300/min" in txt3, txt3[:500])
    st, rl = api.get("/v1/projects/%s/rate-limits" % P1, token=fx["projects"][P1]["full_key"])
    c.ok("API 侧限频规则已清空", st == 200 and isinstance(rl, dict) and len(rl.get("rules") or []) == 0, str(rl)[:300])
    c.shot("api-settings")

# ================= API-07 =================
with rec.case("API-07", "代码片段 cURL/JavaScript/Go 与复制按钮", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("选中端点展示代码片段", ok)
    api_wait_input("projectID", P1)
    labels = api_snippet_labels()
    c.ok("存在 cURL/JavaScript/Go 三种片段标签", all(x in labels for x in ["cURL", "JavaScript", "Go"]), str(labels))
    sn = api_snippets()
    joined = "\n".join(sn)
    c.ok("cURL 片段内容合理", "curl -X GET" in joined and "/v1/projects/%s/databases" % P1 in joined and "Authorization: Bearer" in joined, joined[:500])
    c.ok("JavaScript 片段内容合理", "await fetch" in joined and "method: 'GET'" in joined, joined[:500])
    c.ok("Go 片段内容合理", "http.NewRequest(\"GET\"" in joined and "http.DefaultClient.Do" in joined, joined[:500])
    c.obs("代码片段同屏展示", "cURL / JavaScript / Go 三份片段同时展示，无切换交互（无需切换即可查看全部）")
    copy_meta = b.eval_json("[...document.querySelectorAll('button[data-copy-snippet]')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>({label:x.getAttribute('data-copy-snippet'), text:(x.innerText||'').trim()}))")
    labels = sorted([x.get("label") for x in (copy_meta or []) if isinstance(x, dict)])
    c.ok("提供 cURL/JavaScript/Go 三个复制按钮", labels == ["Go", "JavaScript", "cURL"] and all(x.get("text") == "复制" for x in (copy_meta or [])), "copy_buttons=%s" % copy_meta)
    for label, needle in [("cURL", "curl -X GET"), ("JavaScript", "await fetch"), ("Go", "http.NewRequest")]:
        clear_toasts(b)
        rc_p, out_p, err_p = b.run(["click", 'button[data-copy-snippet="%s"]' % label])
        time.sleep(0.4)
        clip = b.clipboard_read()
        c.ok("点击复制 %s 片段并写入剪贴板" % label, rc_p == 0 and (needle in clip) and ("/v1/projects/%s/databases" % P1) in clip, (err_p or clip)[:240])
        c.ok("复制 %s 片段出现已复制提示" % label, wait_toast(b, "已复制", 4), str(toasts(b)))
    c.shot("api-snippets")

# ================= API-08 =================
with rec.case("API-08", "375px 视口与长路径折行", "P2", "API") as c:
    b.set_viewport(375, 812)
    prepare(b, "/console/api-preview", P1, viewport=(375, 812))
    b.wait_sel('input[placeholder="搜索端点"]', timeout_ms=9000)
    time.sleep(0.8)
    c.ok("375px 无整页横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    ok = api_select("GET", "/v1/projects/{projectID}/databases/{databaseID}/data/collections/{collection}/aggregate")
    c.ok("移动端可选择长路径端点", ok)
    api_wait_input("projectID", P1)
    time.sleep(0.5)
    code_ok = b.eval_value("(() => { const pres=[...document.querySelectorAll('pre.sb-code')]; if(!pres.length) return false; return pres.every(p => { const cs=getComputedStyle(p); return ['auto','scroll'].includes(cs.overflowX) || cs.whiteSpace.includes('pre') || p.scrollWidth <= p.clientWidth + 2; }); })()")
    c.ok("代码块可滚动/折行不破坏布局", bool(code_ok))
    c.ok("移动端仍无整页横向溢出", no_horizontal_overflow(b), "scrollWidth=%s" % b.eval_value("document.documentElement.scrollWidth"))
    c.shot("api-375")
    b.set_viewport(1280, 800)

# ================= S3-01 =================
with rec.case("S3-01", "对象列表/目录进入/面包屑/空态/刷新", "P0", "S3") as c:
    s3_ready()
    txt = body_text(b)
    c.contains("页面副标题", "对象的上传、浏览与删除", txt)
    c.contains("列表卡片标题与说明", "对象列表", txt)
    headers = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.ok("表头包含六列", all(h in headers for h in ["文件", "大小", "修改时间", "外部访问", "访问 URL", "操作"]), str(headers))
    rows = s3_rows()
    rtxt = " | ".join(rows)
    c.ok("根目录文件夹分组展示", all(f in rtxt for f in ["big/", "docs/", "images/", "reports/"]), rtxt[:500])
    c.contains("站点地址说明展示", "站点地址：http://localhost:8080/sites/%s" % P1, txt)
    # enter folder
    c.ok("进入 images/ 目录", s3_click_folder("images/"))
    time.sleep(0.6)
    rows2 = s3_rows()
    r2 = " | ".join(rows2)
    c.ok("目录内展示对象与大小", "empty.bin" in r2 and "0 B" in r2 and "note.txt" in r2 and "42 B" in r2, r2[:500])
    c.ok("面包屑出现根目录与当前目录", "根目录" in body_text(b) and "images" in body_text(b), body_text(b)[:400])
    ok_root = bool(click_js_exact(b, "根目录", "button"))
    time.sleep(0.5)
    wait_until(lambda: any("docs/" in r for r in s3_rows()), timeout=5, interval=0.3)
    rows3 = s3_rows(); r3 = " | ".join(rows3)
    c.ok("返回根目录恢复文件夹列表", ok_root and "docs/" in r3 and "reports/" in r3, "click=%s rows=%s" % (ok_root, r3[:300]))
    # refresh button
    clear_toasts(b)
    b.click_button("刷新"); time.sleep(0.9)
    c.ok("刷新按钮可用且列表仍正常", any("docs/" in r for r in s3_rows()), str(s3_rows())[:300])
    # empty state via prefix
    s3_set_prefix("zzz_none_%d/" % TS, wait=1.1)
    c.contains("空前缀无结果空态", "暂无对象", body_text(b))
    s3_set_prefix("", wait=1.0)
    c.ok("清空前缀恢复根目录", any("docs/" in r for r in s3_rows()), str(s3_rows())[:300])
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    c.shot("s3-root")

# ================= S3-02 =================
with rec.case("S3-02", "上传对象（文本/中文名/空文件/图片）与预览", "P1", "S3") as c:
    s3_ready()
    p_text = make_file(text_name, "bcli s3 upload payload 中文 %d\n" % TS)
    p_cn = make_file(cn_name, "中文文件名内容 %d" % TS)
    p_empty = make_file(empty_name, b"")
    p_png = make_file(png_name, PNG_1X1)
    for path, name, size in [
        (p_text, text_name, os.path.getsize(p_text)),
        (p_cn, cn_name, os.path.getsize(p_cn)),
        (p_empty, empty_name, 0),
        (p_png, png_name, os.path.getsize(p_png)),
    ]:
        clear_toasts(b)
        ok, out, err = s3_upload(path)
        c.ok("上传文件 %s 命令成功" % name, ok, err[:200])
        c.ok("上传后 toast 提示成功: %s" % name, wait_toast(b, "%s 上传成功" % name, 8), str(toasts(b)))
        if size == 0:
            c.ok("列表出现空文件 %s 且显示 0 B" % name, s3_wait_row(name, 8) and any(name in r and "0 B" in r for r in s3_rows()), str(s3_rows())[:500])
        else:
            c.ok("列表出现 %s 且大小正确 %d B" % (name, size), s3_wait_row(name, 8) and any(name in r and ("%d B" % size) in r for r in s3_rows()), str(s3_rows())[:500])
    # preview uploaded text
    okop = s3_row_btn(text_name, "打开")
    c.ok("点击打开查看上传对象", okop)
    c.ok("预览弹窗标题为文件名", s3_preview_open_ready(text_name, 8), dialog_title(b))
    txt = dialog_text(b)
    c.contains("预览内容为上传文本", "bcli s3 upload payload", txt)
    c.contains("预览描述包含 key/大小", text_name, txt)
    b.click_button("关闭"); time.sleep(0.5)
    c.ok("关闭预览弹窗", not dialog_open(b))
    c.obs("单文件输入不支持多选", "S3 上传 input[type=file] 无 multiple 属性，每次仅能选 1 个文件；多文件需逐个上传或使用「上传目录」")
    c.shot("s3-uploaded")

# ================= S3-03 =================
with rec.case("S3-03", "上传取消/失败/不存在文件/超限", "P1", "S3") as c:
    s3_ready()
    # nonexistent file (tool-level)
    missing = os.path.join(TMP, "bcli_does_not_exist_%d.txt" % TS)
    okm, outm, errm = s3_upload(missing)
    c.ok("上传不存在文件被拒绝（CLI 返回错误）", not okm, (outm + " " + errm)[:300])
    c.obs("不存在文件错误信息", "browser-cli upload 返回: %s" % ((outm + " " + errm).strip()[:200]))
    # oversized file >50MB
    p_big = make_file(toobig_name, b"")
    os.truncate(p_big, 51 * 1024 * 1024)
    clear_toasts(b)
    okb, outb, errb = s3_upload(p_big)
    ok_toast = wait_toast(b, "超过上限 50MB", 6)
    c.ok("选择超过 50MB 文件被前端拒绝并提示", okb and ok_toast and ("51.0MB" in " ".join(toasts(b))), "rc_ok=%s toast=%s err=%s" % (okb, toasts(b), errb[:200]))
    time.sleep(0.5)
    c.ok("超限文件未出现在列表", not any(toobig_name in r for r in s3_rows()), str(s3_rows())[:300])
    st, body = api.get("/v1/projects/%s/s3/objects" % P1, token=api.token)
    c.ok("超限文件未写入后端对象存储", isinstance(body, list) and not any(toobig_name in o.get("key", "") for o in body if isinstance(o, dict)), str(body)[:200])
    try:
        os.remove(p_big)
    except Exception:
        pass
    c.obs("单文件上传无取消上传按钮", "取消上传按钮仅在「上传目录」进行中且 uploadAbort 存在时显示；单文件上传不展示取消按钮（源码 S3Manager.vue v-if=\"uploading && uploadAbort\"）")
    # readonly key write rejected
    ro = fx["projects"][P1]["readonly_key"]
    st_del, b_del = api.delete("/v1/projects/%s/s3/objects?key=docs/README.md" % P1, token=ro)
    c.eq("只读 Key 删除对象返回 403", 403, st_del, str(b_del)[:200])
    st_pub, b_pub = api.put("/v1/projects/%s/s3/public" % P1, {"key": "docs/README.md", "kind": "file", "public": True}, token=ro)
    c.eq("只读 Key 修改外部访问返回 403", 403, st_pub, str(b_pub)[:200])
    c.shot("s3-upload-errors")

# ================= S3-04 =================
with rec.case("S3-04", "对象预览：文本/Markdown/图片/二进制降级与按钮", "P1", "S3") as c:
    s3_ready()
    # image preview from root (png uploaded to root)
    c.ok("点击打开图片对象", s3_row_btn(png_name, "打开"))
    c.ok("图片预览弹窗打开", s3_preview_open_ready(png_name, 8), dialog_title(b))
    img_ok = wait_until(lambda: bool(b.eval_value("(() => { const im=document.querySelector('[role=dialog] img'); return Boolean(im && im.complete && im.naturalWidth > 0); })()")), timeout=6, interval=0.3)
    c.ok("图片预览正常加载（naturalWidth>0）", bool(img_ok), b.eval_value("(() => { const im=document.querySelector('[role=dialog] img'); return im ? {src:(im.getAttribute('src')||'').slice(0,60), complete:im.complete, w:im.naturalWidth} : null; })()"))
    c.ok("图片预览不显示复制内容按钮", not b.eval_value("Boolean([...document.querySelectorAll('[role=dialog] button')].find(x=>(x.innerText||'').trim()==='复制内容'))"))
    b.click_button("关闭"); time.sleep(0.5)
    c.ok("关闭图片预览后进入 docs/ 目录", s3_click_folder("docs/"))
    time.sleep(0.5)
    c.ok("点击打开 README.md", s3_row_btn("README.md", "打开"))
    c.ok("预览弹窗打开 README.md", s3_preview_open_ready("README.md", 8), dialog_title(b))
    time.sleep(0.7)
    dtxt = dialog_text(b)
    c.contains("预览描述包含 key/大小/时间", "docs/README.md", dtxt)
    rendered = b.eval_value("document.querySelector('[data-testid=\"s3-preview-markdown\"]')?.innerText || ''")
    c.contains("Markdown 默认渲染视图", "BCLI 对象文档", rendered)
    ok_src = click_js_exact(b, "源码", "button,[role=radio],[role=tab]")
    time.sleep(0.4)
    raw = b.eval_value("(() => { const d=" + DIALOG_JS + "; const p=d?.querySelector('pre.sb-mono'); return p?p.innerText:''; })()") or ""
    c.ok("可切换 Markdown 源码视图", ok_src and "# BCLI 对象文档" in raw, "ok=%s raw=%s" % (ok_src, raw[:200]))
    # copy content + browser-cli clipboard read
    clear_toasts(b)
    okcc, _, errcc = b.click_button("复制内容")
    c.ok("复制内容有成功提示", wait_toast(b, "已复制", 5), "click=%s/%s toast=%s" % (okcc, errcc, toasts(b)))
    clip = b.clipboard_read()
    c.ok("剪贴板读取到对象原文内容", "BCLI 对象文档" in clip and "用于预览测试" in clip, repr(clip[:140]))
    # copy link + browser-cli clipboard read
    clear_toasts(b)
    okcl, _, errcl = b.click_button("复制链接")
    c.ok("复制私有链接有成功提示", wait_toast(b, "私有链接已复制", 5), "click=%s/%s toast=%s" % (okcl, errcl, toasts(b)))
    clip2 = b.clipboard_read()
    c.ok("剪贴板读取到私有签名链接", clip2.startswith(b.base + "/files/") and len(clip2) > len(b.base) + 12, clip2[:160])
    c.ok("预览弹窗提供在站点中打开按钮", bool(b.eval_value("Boolean([...document.querySelectorAll('[role=dialog] button')].find(x=>(x.innerText||'').trim()==='在站点中打开' && !x.disabled))")))
    c.ok("预览弹窗提供下载按钮", bool(b.eval_value("Boolean([...document.querySelectorAll('[role=dialog] button')].find(x=>(x.innerText||'').trim()==='下载' && !x.disabled))")))
    # download via browser-cli download and assert saved file content
    b.snap(flags=["-i", "-c", "--scope", "dialog"])
    ref_dl = b.ref(r'button "下载"')
    dl_path = os.path.join(DL_DIR, "s3-04-README.md")
    if os.path.exists(dl_path):
        os.remove(dl_path)
    okdl, dl_info, dl_err = b.download(ref_dl, dl_path) if ref_dl else (False, {}, "no download ref")
    c.ok("点击下载将对象保存到本地", okdl and os.path.exists(dl_path) and dl_info.get("filename") == "README.md" and dl_info.get("size", 0) > 0, dl_err or str(dl_info))
    dl_txt = open(dl_path, encoding="utf-8", errors="replace").read() if os.path.exists(dl_path) else ""
    c.contains("下载文件内容为对象原文", "BCLI 对象文档", dl_txt)
    b.click_button("关闭"); time.sleep(0.5)
    c.ok("关闭 README 预览", not dialog_open(b))
    # navigate root then images/
    click_js_exact(b, "根目录", "button"); time.sleep(0.7)
    c.ok("进入 images/ 目录", s3_click_folder("images/"))
    time.sleep(0.5)
    # empty.bin binary degrade
    c.ok("点击打开二进制对象", s3_row_btn("empty.bin", "打开"))
    c.ok("二进制预览弹窗打开", s3_preview_open_ready("empty.bin", 8), dialog_title(b))
    time.sleep(0.6)
    dtxt2 = dialog_text(b)
    c.contains("二进制对象展示不支持预览提示", "暂不支持预览该类型", dtxt2)
    c.contains("二进制对象提示可下载查看", "可以点击下方「下载」保存到本地查看", dtxt2)
    b.click_button("关闭"); time.sleep(0.5)
    # text preview note.txt
    c.ok("点击打开 note.txt", s3_row_btn("note.txt", "打开"))
    c.ok("文本预览弹窗打开", s3_preview_open_ready("note.txt", 8), dialog_title(b))
    time.sleep(0.6)
    c.contains("文本预览内容正确", "这是一个文本占位", dialog_text(b))
    b.click_button("关闭"); time.sleep(0.4)
    c.shot("s3-preview")

# ================= S3-05 =================
with rec.case("S3-05", "公开/私有访问开关与访问 URL 列联动及持久化", "P1", "S3") as c:
    s3_ready()
    c.ok("测试对象存在", s3_wait_row(text_name, 8), str(s3_rows())[:300])
    clear_toasts(b)
    st = s3_row_switch(text_name, True)
    c.ok("切换外部访问开关为开启", st in ("clicked", "already"), st)
    c.ok("开启外部访问有成功提示", wait_toast(b, "已开启外部访问", 6), str(toasts(b)))
    time.sleep(0.8)
    info = s3_row_public_info(text_name) or {}
    site_base = "http://localhost:8080/sites/%s" % P1
    expected_url = site_base + "/" + text_name
    c.eq("行内展示公开访问 URL", expected_url, info.get("url"))
    c.eq("开关状态为开启", True, info.get("checked"))
    paths = pub_paths()
    c.ok("后端公开路径包含该对象", any(text_name in str(p) for p in paths), str(paths)[:300])
    # reload persistence
    b.reload(wait_ms=1300); time.sleep(1.0)
    s3_wait_row(text_name, 8)
    info2 = s3_row_public_info(text_name) or {}
    c.ok("刷新后公开状态持久", info2.get("checked") is True and expected_url == info2.get("url"), str(info2))
    # toggle off
    clear_toasts(b)
    st2 = s3_row_switch(text_name, False)
    c.ok("切换外部访问开关为关闭", st2 in ("clicked", "already"), st2)
    c.ok("关闭外部访问有成功提示", wait_toast(b, "已关闭外部访问", 6), str(toasts(b)))
    time.sleep(0.8)
    info3 = s3_row_public_info(text_name) or {}
    c.ok("关闭后 URL 列清空且开关关闭", info3.get("checked") is False and info3.get("url") == "", str(info3))
    c.ok("后端公开路径移除该对象", not any(text_name in str(p) for p in pub_paths()), str(pub_paths())[:300])
    b.reload(wait_ms=1300); time.sleep(1.0)
    s3_wait_row(text_name, 8)
    info4 = s3_row_public_info(text_name) or {}
    c.ok("刷新后私有状态持久", info4.get("checked") is False and info4.get("url") == "", str(info4))
    c.shot("s3-public")


# ================= S3-06 =================
with rec.case("S3-06", "前缀筛选/无结果空态/清空恢复", "P1", "S3") as c:
    s3_ready()
    s3_set_prefix("reports/", wait=1.1)
    r1 = " | ".join(s3_rows())
    c.ok("前缀 reports/ 只显示其子目录", "2026/" in r1 and "docs/" not in r1 and "images/" not in r1, r1[:400])
    s3_set_prefix("reports/2026/11/", wait=1.1)
    r2 = " | ".join(s3_rows())
    c.ok("前缀 reports/2026/11/ 精确列出两个 CSV", "report-a.csv" in r2 and "report-b.csv" in r2 and "docs/" not in r2 and "images/" not in r2, r2[:500])
    s3_set_prefix("zzz_no_such_prefix_%d/" % TS, wait=1.1)
    c.contains("无结果空态", "暂无对象", body_text(b))
    s3_set_prefix("", wait=1.1)
    r3 = " | ".join(s3_rows())
    c.ok("清空前缀恢复根目录", "docs/" in r3 and "images/" in r3 and "reports/" in r3, r3[:400])
    c.shot("s3-prefix")

# ================= S3-07 =================
with rec.case("S3-07", "复制链接：公开直链 vs 私有站点 URL 与复制反馈", "P1", "S3") as c:
    s3_ready()
    s3_wait_row(text_name, 8)
    # ensure public on for public URL copy
    if not (s3_row_public_info(text_name) or {}).get("checked"):
        s3_row_switch(text_name, True)
        wait_toast(b, "已开启外部访问", 6)
        time.sleep(0.8)
    site_base = "http://localhost:8080/sites/%s" % P1
    expected_url = site_base + "/" + text_name
    # click row-scoped copy URL button via find row, then read clipboard
    clear_toasts(b)
    okcopy, _, errcopy = b.find_row(text_name, button="复制 URL")
    c.ok("点击行内访问 URL 复制按钮", okcopy, errcopy)
    c.ok("复制公开 URL 有成功提示", wait_toast(b, "访问 URL 已复制", 5), str(toasts(b)))
    clip = b.clipboard_read()
    c.ok("剪贴板读取到公开访问直链", clip.strip() == expected_url, "clip=%r expected=%r" % (clip[:120], expected_url))
    c.eq("公开对象访问 URL 为直链", expected_url, (s3_row_public_info(text_name) or {}).get("url"))
    # turn private and verify preview copy link
    s3_row_switch(text_name, False)
    wait_toast(b, "已关闭外部访问", 6)
    time.sleep(0.8)
    c.ok("打开私有对象预览", s3_row_btn(text_name, "打开"))
    c.ok("预览弹窗打开", s3_preview_open_ready(text_name, 8), dialog_title(b))
    time.sleep(0.5)
    clear_toasts(b)
    okcl, _, _ = b.click_button("复制链接")
    c.ok("复制私有链接有成功提示", okcl and wait_toast(b, "私有链接已复制", 5), "click=%s toast=%s" % (okcl, toasts(b)))
    clip2 = b.clipboard_read()
    c.ok("剪贴板读取到私有签名链接", clip2.strip().startswith(b.base + "/files/") and len(clip2.strip()) > len(b.base) + 12, clip2[:160])
    st, link = api.post("/v1/projects/%s/s3/link" % P1, {"key": text_name, "ttl_seconds": 900}, token=api.token)
    c.ok("后端私有链接为相对 /files/ 路径", st == 200 and isinstance(link, dict) and str(link.get("url", "")).startswith("/files/"), str(link)[:160])
    if st == 200 and isinstance(link, dict):
        stf, bodyf = api.request("GET", "http://127.0.0.1:8080" + str(link.get("url")), token="")
        c.ok("后端私有链接 /files/ 可访问对象内容", stf == 200 and "bcli s3 upload payload" in str(bodyf), "status=%s body=%s" % (stf, str(bodyf)[:100]))
        stdev, bodydev = api.request("GET", b.base + str(link.get("url")), token="")
        if stdev == 200 and "<!doctype html" in str(bodydev).lower():
            c.obs("dev 代理未转发 /files", "Vite dev server 未代理 /files，当前站点 origin 下的私有链接返回 SPA index.html；后端 8080 的 /files/ 正常；同源部署时不受影响")
    b.click_button("关闭"); time.sleep(0.4)
    c.shot("s3-copy-link")

# ================= S3-08 =================
with rec.case("S3-08", "删除对象确认/取消/只读权限被拒", "P1", "S3") as c:
    s3_ready()
    p_del = make_file(del_name, "delete me %d" % TS)
    clear_toasts(b)
    okup, _, errup = s3_upload(p_del)
    c.ok("上传待删除对象", okup and wait_toast(b, "%s 上传成功" % del_name, 8), errup[:200])
    c.ok("待删除对象出现在列表", s3_wait_row(del_name, 8))
    # click delete → cancel
    c.ok("点击删除按钮", s3_row_btn(del_name, "删除"))
    time.sleep(0.45)
    c.contains("删除确认弹窗", "确认删除该对象？", dialog_text(b) or dialog_title(b))
    b.click_button("取消"); time.sleep(0.5)
    c.ok("取消删除后对象仍在列表", any(del_name in r for r in s3_rows()), str(s3_rows())[:300])
    st, body = api.get("/v1/projects/%s/s3/objects" % P1, token=api.token)
    c.ok("取消删除后对象仍在后端", isinstance(body, list) and any(o.get("key") == del_name for o in body if isinstance(o, dict)))
    # delete → confirm
    clear_toasts(b)
    c.ok("再次点击删除按钮", s3_row_btn(del_name, "删除"))
    time.sleep(0.4)
    dialog_ok(b, "确定"); time.sleep(0.7)
    c.ok("删除成功有提示", wait_toast(b, "删除成功", 5), str(toasts(b)))
    c.ok("删除后对象从列表移除", s3_wait_no_row(del_name, 6), str(s3_rows())[:300])
    st2, body2 = api.get("/v1/projects/%s/s3/objects" % P1, token=api.token)
    c.ok("删除后对象从后端移除", isinstance(body2, list) and not any(o.get("key") == del_name for o in body2 if isinstance(o, dict)))
    # readonly write rejected (API)
    ro = fx["projects"][P1]["readonly_key"]
    boundary = "bcliboundary%d" % TS
    multipart = ("--%s\r\nContent-Disposition: form-data; name=\"key\"\r\n\r\nbcli_ro_write_%d.txt\r\n--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"bcli_ro_write_%d.txt\"\r\nContent-Type: text/plain\r\n\r\nblocked\r\n--%s--\r\n" % (boundary, TS, boundary, TS, boundary)).encode()
    st3, b3 = api.request("POST", "/v1/projects/%s/s3/objects" % P1, raw=multipart, headers={"Content-Type": "multipart/form-data; boundary=%s" % boundary}, token=ro)
    c.eq("只读 Key 上传对象返回 403", 403, st3, str(b3)[:200])
    c.shot("s3-delete")

# ================= S3-09 =================
with rec.case("S3-09", "0B/2MB 大小显示、大文本降级、分页", "P2", "S3") as c:
    # seed pagination files + big text via API (test data all bcli_ prefixed)
    st, body = api.get("/v1/projects/%s/s3/objects" % P1, token=fx["projects"][P1]["full_key"])
    existing = {o.get("key") for o in body if isinstance(o, dict)} if isinstance(body, list) else set()
    for i in range(12):
        k = "bcli_pager/item-%02d.txt" % i
        if k in existing:
            continue
        boundary = "bnd%d%d" % (TS, i)
        mp = ("--%s\r\nContent-Disposition: form-data; name=\"key\"\r\n\r\n%s\r\n--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"%s\"\r\nContent-Type: text/plain\r\n\r\nitem-%02d\r\n--%s--\r\n" % (boundary, k, boundary, "item-%02d.txt" % i, i, boundary)).encode()
        api.request("POST", "/v1/projects/%s/s3/objects" % P1, raw=mp, headers={"Content-Type": "multipart/form-data; boundary=%s" % boundary}, token=fx["projects"][P1]["full_key"])
    bigtxt_key = "big/" + bigtxt_name
    if bigtxt_key not in existing:
        data = (b"bcli big text line\n" * (70000))  # ~1.33 MB > 1MB preview limit
        boundary = "bndbig%d" % TS
        mp = ("--%s\r\nContent-Disposition: form-data; name=\"key\"\r\n\r\n%s\r\n--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"%s\"\r\nContent-Type: text/plain\r\n\r\n" % (boundary, bigtxt_key, boundary, bigtxt_name)).encode() + data + ("\r\n--%s--\r\n" % boundary).encode()
        api.request("POST", "/v1/projects/%s/s3/objects" % P1, raw=mp, headers={"Content-Type": "multipart/form-data; boundary=%s" % boundary}, token=fx["projects"][P1]["full_key"])
    s3_ready()
    # big/ 2MB size + binary degrade
    c.ok("进入 big/ 目录", s3_click_folder("big/"))
    time.sleep(0.6)
    rows_big = " | ".join(s3_rows())
    c.ok("2MB 对象大小显示为 2.0 MB", "big-2mb.bin" in rows_big and "2.0 MB" in rows_big, rows_big[:400])
    c.ok("点击打开 big-2mb.bin", s3_row_btn("big-2mb.bin", "打开"))
    c.ok("2MB 二进制预览弹窗打开", s3_preview_open_ready("big-2mb.bin", 8), dialog_title(b))
    time.sleep(0.6)
    c.contains("2MB 二进制对象降级提示", "暂不支持预览该类型", dialog_text(b))
    b.click_button("关闭"); time.sleep(0.5)
    # big text >1MB degrade
    c.ok("点击打开超 1MB 文本对象", s3_row_btn(bigtxt_name, "打开"))
    c.ok("大文本预览弹窗打开", s3_preview_open_ready(bigtxt_name, 8), dialog_title(b))
    time.sleep(0.7)
    c.contains("超过 1MB 文本给出预览上限降级提示", "文件超过 1.0 MB 预览上限，请下载后查看", dialog_text(b))
    b.click_button("关闭"); time.sleep(0.4)
    # images/ 0B size
    click_js_exact(b, "根目录", "button"); time.sleep(0.7)
    c.ok("进入 images/ 查看 0B", s3_click_folder("images/"))
    time.sleep(0.5)
    rows_img = " | ".join(s3_rows())
    c.ok("0B 对象大小显示为 0 B", "empty.bin" in rows_img and "0 B" in rows_img, rows_img[:400])
    # pagination with prefix bcli_pager/
    click_js_exact(b, "根目录", "button"); time.sleep(0.6)
    s3_set_prefix("bcli_pager/", wait=1.2)
    rows_p1 = s3_rows()
    c.ok("bcli_pager/ 分页第 1 页最多 10 条", 1 <= len([r for r in rows_p1 if "item-" in r]) <= 10, "rows=%s" % len(rows_p1))
    c.contains("分页信息显示共 12 条", "12", body_text(b))
    # click next page pager
    next_ok = b.eval_value("(() => { const bs=[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); const x=bs.find(b=>/下一页|next/i.test(b.getAttribute('aria-label')||b.innerText||'')); if(x && !x.disabled){x.click(); return true;} return false; })()")
    time.sleep(0.6)
    rows_p2 = s3_rows()
    c.ok("分页下一页展示剩余 2 条", bool(next_ok) and len([r for r in rows_p2 if "item-" in r]) == 2 and "item-10.txt" in " ".join(rows_p2), "next=%s rows=%s" % (next_ok, rows_p2[:4]))
    s3_set_prefix("", wait=1.0)
    c.shot("s3-sizes-pager")

# ================= S3-10 =================
with rec.case("S3-10", "375px 视口 S3 列表/预览弹窗", "P2", "S3") as c:
    b.set_viewport(375, 812)
    prepare(b, "/console/s3", P1, viewport=(375, 812))
    b.wait_sel(S3_PREFIX_SEL, timeout_ms=9000)
    time.sleep(0.8)
    c.ok("375px S3 列表无整页横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    c.ok("移动端可进入 images/", s3_click_folder("images/"))
    time.sleep(0.6)
    c.ok("移动端点击打开 note.txt", s3_row_btn("note.txt", "打开"))
    c.ok("移动端预览弹窗打开", s3_preview_open_ready("note.txt", 8), dialog_title(b))
    time.sleep(0.6)
    dlg_ok = b.eval_value("(() => { const d=%s; if(!d) return false; const r=d.getBoundingClientRect(); const btn=[...d.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='关闭'); return r.width <= window.innerWidth + 2 && Boolean(btn); })()" % DIALOG_JS)
    c.ok("移动端预览弹窗宽度不溢出且关闭按钮可达", bool(dlg_ok), str(b.eval_value("(() => { const d=%s; return d ? {w:d.getBoundingClientRect().width, vw:window.innerWidth} : null; })()" % DIALOG_JS)))
    c.ok("移动端弹窗内文本可见", "这是一个文本占位" in dialog_text(b))
    b.click_button("关闭"); time.sleep(0.4)
    c.shot("s3-375")
    b.set_viewport(1280, 800)

# save fixture hints for later modules
fx.setdefault("s3", {})
fx["s3"].update({"text_name": text_name, "png_name": png_name, "bigtxt_key": "big/" + bigtxt_name})
save_fixtures(fx)
print("DONE 40-api-s3")
