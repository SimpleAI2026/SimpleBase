#!/usr/bin/env python3
import os, sys, time, json, subprocess
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()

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

def api_input_val(ph):
    return b.eval_value("(document.querySelector('input[placeholder=%s]')?.value ?? null)" % json.dumps(ph))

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

with rec.case("API-03", "路径预览占位符替换/编码/复制 cURL", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/databases/{databaseID}/schema")
    c.ok("选中多占位符端点", ok)
    api_wait_input("projectID", P1); time.sleep(0.8)
    dbid = fx["projects"][P1].get("db_id") or ""
    b.fill_sel('input[placeholder="databaseID"]', dbid); time.sleep(0.4)
    sn = api_snippets(); joined = "\n".join(sn)
    c.ok("路径占位符全部替换", "{projectID}" not in joined and "{databaseID}" not in joined and ("/v1/projects/%s/databases/%s/schema" % (P1, dbid)) in joined, joined[:600])
    ok2 = api_select("GET", "/go/{projectID}/{name}/{functionName}")
    c.ok("选中云函数 GET 端点", ok2)
    api_wait_input("projectID", P1); time.sleep(0.5)
    b.fill_sel('input[placeholder="name"]', "a b"); time.sleep(0.2)
    b.fill_sel('input[placeholder="functionName"]', "x/y"); time.sleep(0.4)
    sn2 = api_snippets()
    c.ok("路径参数执行 URL 编码", any("/go/%s/a%%20b/x%%2Fy" % P1 in s for s in sn2), str(sn2)[:500])
    copy_btns = b.eval_json("[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>(x.innerText||x.getAttribute('aria-label')||'').trim()).filter(t=>t.includes('复制'))")
    c.ok("页面提供复制 cURL 按钮", isinstance(copy_btns, list) and len(copy_btns) > 0, "copy_buttons=%s" % copy_btns)
    c.obs("API 预览无复制按钮", "API 预览页面的 cURL/JavaScript/Go 代码块均为纯 pre.sb-code，无复制按钮")

with rec.case("API-04", "Try it out 试跑/响应展示/异常提示", "P1", "API") as c:
    api_ready()
    clear_errors(b)
    ok = api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("选中可试跑 GET 端点", ok, api_selected_path if False else "")
    c.eq("端点标题路径正确", "/v1/projects/{projectID}/databases", b.eval_value("document.querySelector('section code')?.innerText") or "")
    api_wait_input("projectID", P1)
    okr, errr = api_click_run()
    c.ok("点击发送请求", okr, errr)
    got = wait_until(lambda: "响应 · 200" in api_response_text(), timeout=8, interval=0.3)
    resp = api_response_text()
    c.ok("响应区展示状态码 200", got and "响应 · 200" in resp, resp[:300])
    c.contains("响应体包含数据库列表数据", "bcli_main", resp)
    ok2 = api_select("POST", "/v1/projects/{projectID}/databases")
    c.ok("选中写请求端点", ok2)
    api_wait_input("projectID", P1); time.sleep(0.5)
    b.fill_sel("textarea", "{bad json"); time.sleep(0.25)
    api_click_run(); time.sleep(0.4)
    c.contains("非法 JSON 请求体校验提示", "请求体必须是合法 JSON", body_text(b))
    ok3 = api_select("GET", "/go/{projectID}/{name}/{functionName}")
    c.ok("选中云函数 GET 端点", ok3)
    api_wait_input("projectID", P1); time.sleep(0.5)
    b.fill_sel('input[placeholder="name"]', ""); time.sleep(0.25)
    api_click_run(); time.sleep(0.4)
    c.contains("必填路径参数缺失提示", "请填写路径参数 name", body_text(b))
    ok4 = api_select("GET", "/v1/projects/{projectID}/agents/{agentID}")
    c.ok("选中助手详情端点", ok4)
    api_wait_input("projectID", P1); time.sleep(1.2)
    b.fill_sel('input[placeholder="agentID"]', "bcli_missing_agent")
    b.press("Escape")
    c.ok("agentID 参数已输入", bool(wait_until(lambda: api_input_val("agentID") == "bcli_missing_agent", timeout=3, interval=0.2)), "val=%r" % api_input_val("agentID"))
    time.sleep(0.4)
    api_click_run()
    got404 = wait_until(lambda: "响应 · 404" in api_response_text(), timeout=8, interval=0.3)
    c.ok("失败响应展示 404 状态码与错误体", got404 and "响应 · 404" in api_response_text() and "not_found" in api_response_text(), api_response_text()[:400])
    c.obs("404 响应交互", "页面将 404 作为响应区状态码展示（未抛 validationError），错误体可见")
    c.shot("api-tryit")

with rec.case("API-07", "代码片段 cURL/JavaScript/Go 与复制按钮", "P1", "API") as c:
    api_ready()
    ok = api_select("GET", "/v1/projects/{projectID}/databases")
    c.ok("选中端点展示代码片段", ok)
    api_wait_input("projectID", P1)
    labels = api_snippet_labels()
    c.ok("存在 cURL/JavaScript/Go 三种片段标签", all(x in labels for x in ["cURL", "JavaScript", "Go"]), str(labels))
    sn = api_snippets(); joined = "\n".join(sn)
    c.ok("cURL 片段内容合理", "curl -X GET" in joined and "/v1/projects/%s/databases" % P1 in joined and "Authorization: Bearer" in joined, joined[:500])
    c.ok("JavaScript 片段内容合理", "await fetch" in joined and "method: 'GET'" in joined, joined[:500])
    c.ok("Go 片段内容合理", 'http.NewRequest("GET"' in joined and "http.DefaultClient.Do" in joined, joined[:500])
    c.obs("代码片段同屏展示", "cURL / JavaScript / Go 三份片段同时展示，无切换交互")
    copy_btns = b.eval_json("[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}).map(x=>(x.innerText||x.getAttribute('aria-label')||'').trim()).filter(t=>t.includes('复制'))")
    c.ok("提供代码片段复制按钮", isinstance(copy_btns, list) and len(copy_btns) > 0, "copy_buttons=%s" % copy_btns)
    c.shot("api-snippets")

S3_PREFIX_SEL = 'input[placeholder="前缀筛选，如 images/"]'
def s3_ready():
    b.set_viewport(1280, 800)
    prepare(b, "/console/s3", P1)
    b.wait_sel(S3_PREFIX_SEL, timeout_ms=9000)
    time.sleep(0.7)
def s3_rows():
    v = b.eval_json("""[...document.querySelectorAll('tbody tr')].filter(r => { const q=r.getBoundingClientRect(); return q.width>0 && q.height>0; }).map(r => (r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []
def s3_wait_row(key, timeout=8):
    return bool(wait_until(lambda: any(key in t for t in s3_rows()), timeout=timeout, interval=0.3))
def s3_row_btn(key, btn_text):
    expr = """(() => { const key=%s, btn=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const bs=[...r.querySelectorAll('button')].filter(x=>{const q=x.getBoundingClientRect(); return q.width>0&&q.height>0;}); const t=bs.find(x=>(x.innerText||'').trim()===btn)||bs.find(x=>(x.innerText||'').includes(btn)); if(t && !t.disabled){t.click(); return true;} } return false; })()""" % (json.dumps(key), json.dumps(btn_text))
    ok = bool(b.eval_value(expr)); time.sleep(0.35); return ok
def s3_row_switch(key, want):
    expr = """(() => { const key=%s, want=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const sw=r.querySelector('[role=switch], button[data-state]'); if(!sw) continue; const on = sw.getAttribute('aria-checked')==='true' || sw.getAttribute('data-state')==='checked'; if (on !== want) { sw.click(); return 'clicked'; } return 'already'; } return 'notfound'; })()""" % (json.dumps(key), "true" if want else "false")
    r = b.eval_value(expr); time.sleep(0.6); return r
def s3_row_public_info(key):
    expr = """(() => { const key=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const sw=r.querySelector('[role=switch], button[data-state]'); const link=r.querySelector('.sb-public-url a'); return { checked: sw ? (sw.getAttribute('aria-checked')==='true' || sw.getAttribute('data-state')==='checked') : null, url: link ? link.getAttribute('href') : '' }; } return null; })()""" % json.dumps(key)
    return b.eval_value(expr)
def s3_preview_open_ready(name, timeout=8):
    return bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == name, timeout=timeout, interval=0.25))
def sys_clipboard():
    try:
        p = subprocess.run(["pbpaste"], capture_output=True, text=True, timeout=5)
        return (p.stdout or "").strip()
    except Exception:
        return ""

text_name = (fx.get("s3") or {}).get("text_name") or "bcli_s3_upload_37220.txt"
with rec.case("S3-07", "复制链接：公开直链 vs 私有站点 URL 与复制反馈", "P1", "S3") as c:
    s3_ready()
    s3_wait_row(text_name, 8)
    if not (s3_row_public_info(text_name) or {}).get("checked"):
        s3_row_switch(text_name, True)
        wait_toast(b, "已开启外部访问", 6); time.sleep(0.8)
    site_base = "http://localhost:8080/sites/%s" % P1
    expected_url = site_base + "/" + text_name
    clear_toasts(b)
    pt = b.eval_value("""(() => { const key=%s; const rows=[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect(); return q.width>0&&q.height>0;}); for (const r of rows) { if(!(r.innerText||'').includes(key)) continue; const c=r.querySelector('.sb-copy-url'); if(c){ c.scrollIntoView({block:'center'}); const q=c.getBoundingClientRect(); return {x: q.left+q.width/2, y: q.top+q.height/2}; } } return null; })()""" % json.dumps(text_name))
    okcopy = False
    if isinstance(pt, dict):
        rc_c, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
        okcopy = rc_c == 0
    c.ok("点击行内访问 URL 复制按钮", bool(okcopy), str(pt))
    c.ok("复制公开 URL 有成功提示", wait_toast(b, "访问 URL 已复制", 5), str(toasts(b)))
    clip = sys_clipboard()
    c.obs("公开 URL 剪贴板读取", "browser-cli clipboard read 不可用；系统 pbpaste=%r；页面行内 URL=%s；toast=访问 URL 已复制" % (clip[:80], expected_url))
    c.eq("公开对象访问 URL 为直链", expected_url, (s3_row_public_info(text_name) or {}).get("url"))
    s3_row_switch(text_name, False)
    wait_toast(b, "已关闭外部访问", 6); time.sleep(0.8)
    c.ok("打开私有对象预览", s3_row_btn(text_name, "打开"))
    c.ok("预览弹窗打开", s3_preview_open_ready(text_name, 8), dialog_title(b))
    time.sleep(0.5)
    clear_toasts(b)
    okcl, _, _ = b.click_button("复制链接")
    c.ok("复制私有链接有成功提示", okcl and wait_toast(b, "私有链接已复制", 5), "click=%s toast=%s" % (okcl, toasts(b)))
    clip2 = sys_clipboard()
    c.obs("私有链接剪贴板读取", "browser-cli clipboard read 不可用；系统 pbpaste=%r；站点 toast=私有链接已复制" % clip2[:80])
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

print("DONE retest")
