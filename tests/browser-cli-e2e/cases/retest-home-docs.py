#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000

with rec.case("H-06", "StarterLaunchModal 校验/引擎/预览", "P1", "H") as c:
    prepare(b, "/console/agents", P1)
    b.goto("/", wait_ms=900); time.sleep(0.4)
    b.eval_value("document.querySelector('[data-starter=\"jd\"]').click(); true"); time.sleep(0.5)
    c.eq("弹窗标题", "开始搭建", dialog_title(b))
    default_name = b.eval_value("document.querySelector('#starter-project-name')?.value")
    c.eq("项目名默认值为模板标题", "仿 JD 购物商城", default_name)
    c.contains("新建项目提示", "每次开始都会新建一个项目", dialog_text(b))
    c.contains("引擎下拉默认 DuckDB", "DuckDB", b.snap())
    b.fill_sel("#starter-project-name", ""); time.sleep(0.3)
    dt = dialog_text(b)
    c.obs("空名称校验表现", "留空项目名时无内联错误文案（validateProjectName 空串返回空），通过按钮禁用拦截")
    ok_btn_disabled = b.eval_value("(() => { const bs=[...document.querySelectorAll('[role=dialog] button')]; const x=bs.find(x=>(x.innerText||'').trim()==='开始搭建'); return x ? x.disabled : null; })()")
    c.eq("空名称时开始按钮禁用", True, ok_btn_disabled)
    b.fill_sel("#starter-project-name", "bad/name"); time.sleep(0.3)
    c.contains("非法字符校验提示", "名称不能包含路径分隔符或控制字符", dialog_text(b))
    b.fill_sel("#starter-project-name", "bcli_starter_h06pv"); time.sleep(0.3)
    ok_btn_disabled2 = b.eval_value("(() => { const bs=[...document.querySelectorAll('[role=dialog] button')]; const x=bs.find(x=>(x.innerText||'').trim()==='开始搭建'); return x ? x.disabled : null; })()")
    c.eq("合法名称时开始按钮可用", False, ok_btn_disabled2)
    b.snap()
    combos = list_combobox_refs(b)
    c.ok("弹窗存在引擎下拉", len(combos) >= 1, str(combos))
    if combos:
        ok_sel = choose_option(b, combos[0][0], "SQLite")
        c.ok("引擎可切换为 SQLite", ok_sel and "SQLite" in b.snap(), b.snap()[:300])
    b.eval_value("(() => { const d=document.querySelector('[data-starter-preview]'); if(d) d.open = true; return true; })()")
    time.sleep(0.2)
    pre = b.eval_value("document.querySelector('[data-starter-preview] pre')?.innerText || ''")
    c.contains("提示词预览包含目标文本", "目标：做一个仿 JD", pre)
    c.ok("取消弹窗", cancel_dialog(b))

with rec.case("H-07", "确认启动样例创建项目并跳转工作台", "P1", "H") as c:
    pname = "bcli_starter_h07_%d" % TS
    b.goto("/", wait_ms=900); time.sleep(0.4)
    b.eval_value("document.querySelector('[data-starter=\"jd\"]').click(); true"); time.sleep(0.5)
    b.fill_sel("#starter-project-name", pname); time.sleep(0.25)
    ok, out, err = b.click_button("开始搭建")
    c.ok("点击开始搭建", ok, err)
    reached = b.wait_url("**/console/threads*", 12000)
    time.sleep(1.5)
    url = b.url()
    c.ok("跳转到协作群工作台", "/console/threads" in url, url)
    if "starter=" not in url:
        c.obs("starter 参数处理", "跳转后 query 为 %s（工作台自动创建会话并替换 query）" % url.split("?")[-1])
    snap = b.snap()
    c.contains("项目切换器显示新项目", pname, snap)
    txt = b.read()
    c.ok("工作台页面正常渲染", "协作群" in txt or "助手" in txt, txt[:200])
    st, body = api.get("/v1/projects")
    pid = None
    if st == 200 and isinstance(body, dict):
        plist = body.get("projects") or body.get("items") or []
        for p in plist:
            if p.get("name") == pname:
                pid = p.get("id")
    c.ok("服务端已创建项目", bool(pid), "status=%s pid=%s" % (st, pid))
    if pid:
        fx.setdefault("starter_project", {})["id"] = pid
        save_fixtures(fx)
    c.shot("starter-workspace")
    err_text = b.eval_value("document.querySelector('[data-starter-error]')?.innerText || ''")
    if err_text:
        c.obs("starter 自动流程提示", err_text[:200])
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    switch_project(b, P1); time.sleep(0.6)

with rec.case("H-09", "首页 375px 移动端与长文案", "P2", "H") as c:
    b.set_viewport(375, 812)
    b.goto("/", wait_ms=1200); time.sleep(0.4)
    b.wait_sel("h1", timeout_ms=5000)
    c.ok("375px 首页无整页横向溢出", no_horizontal_overflow(b))
    txt = b.read()
    c.ok("移动端 CTA 可见", any(k in txt for k in ["进入工作台", "继续使用"]), txt[:200])
    c.ok("移动端演示区可操作", bool(b.eval_value("Boolean(document.querySelector('[data-demo-toggle]'))")))
    c.ok("移动端样例卡可操作", bool(b.eval_value("document.querySelector('[data-starter-grid] [data-starter]') !== null")))
    c.shot("home-375")
    b.set_viewport(1280, 800)

with rec.case("DOC-03", "文档渲染：锚点/代码复制/表格/站内链接", "P1", "DOC") as c:
    b.set_viewport(1280, 800)
    b.goto("/docs", wait_ms=1200); time.sleep(0.5)
    b.wait_sel(".docs-md table", timeout_ms=6000)
    txt = b.read()
    c.ok("文档正文渲染", len(txt) > 200, str(len(txt)))
    html = b.eval_value("document.querySelector('.docs-md')?.innerHTML || ''")
    anchors = b.eval_value("document.querySelectorAll('.docs-md a[href^=\"#\"]').length")
    c.ok("渲染标题锚点链接", isinstance(anchors, int) and anchors >= 1, "anchors=%s html=%s" % (anchors, html[:200]))
    has_copy = b.eval_value("Boolean(document.querySelector('.docs-md [data-copy]'))")
    c.ok("文档代码块带复制按钮", bool(has_copy))
    if has_copy:
        clear_toasts(b)
        okc, outc, errc = b.click_sel('.docs-md [data-copy]')
        time.sleep(0.5)
        c.ok("复制代码有成功反馈", wait_toast(b, "代码已复制", 4), "click=%s/%s toast=%s" % (okc, errc, toasts(b)))
    tables = b.eval_value("document.querySelectorAll('.docs-md table').length")
    c.ok("表格样式渲染", isinstance(tables, int) and tables >= 1, "tables=%s" % tables)
    before = b.url()
    ok = b.eval_value("(() => { const a=[...document.querySelectorAll('.docs-md a')].find(a => (a.getAttribute('href')||'').startsWith('/docs/')); if(a){a.click(); return a.getAttribute('href');} return false; })()")
    time.sleep(1.0)
    c.ok("站内链接可跳转", bool(ok) and b.url() != before, "href=%s url=%s" % (ok, b.url()))
    c.ok("无 DOMPurify 误伤或脚本告警", b.errors() == "", b.errors()[:200])
    c.shot("docs-render")

with rec.case("DOC-05", "页内目录与锚点导航", "P1", "DOC") as c:
    b.goto("/docs", wait_ms=1200); time.sleep(0.5)
    toc_links = b.eval_json("[...document.querySelectorAll('aside[aria-label=\"本页目录\"] a')].map(a=>a.getAttribute('href'))")
    c.ok("页内目录渲染", isinstance(toc_links, list) and len(toc_links) >= 3, str(toc_links))
    if toc_links:
        target = toc_links[1]
        b.eval_value("document.querySelectorAll('aside[aria-label=\"本页目录\"] a')[1].click(); true")
        time.sleep(0.8)
        decoded_hash = b.eval_value("decodeURIComponent(location.hash || '')") or ""
        c.ok("点击目录项更新 URL hash", target == decoded_hash, "target=%s hash=%s url=%s" % (target, decoded_hash, b.url()))
        scrolled = b.eval_value("window.scrollY > 0 || (document.querySelector('.docs-md')?.scrollTop || 0) > 0 || (document.getElementById(decodeURIComponent((location.hash||'').slice(1)))?.getBoundingClientRect().top ?? 9999) < 300")
        c.ok("点击目录项触发滚动/定位", bool(scrolled), "scrollY=%s" % b.eval_value("window.scrollY"))
    b.goto("/docs", wait_ms=900); time.sleep(0.4)
    ok = b.eval_value("(() => { const a=document.querySelector('.docs-md a[href^=\"#\"]'); if(a){a.click(); return a.getAttribute('href');} return false; })()")
    time.sleep(0.6)
    c.ok("标题锚点可点击", bool(ok), str(ok))
    c.shot("docs-toc")
