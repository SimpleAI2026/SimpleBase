#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder()
b = rec.browser
api = api_with_token(rec)
fx = load_fixtures()

b.set_viewport(1280, 800)
# normalize locale before assertions
b.goto("/", wait_ms=500)
ensure_zh_locale(b)
time.sleep(0.4)

# ---------- H-01 ----------
with rec.case("H-01", "首页首屏营销区与入口", "P0", "H") as c:
    ensure_home_logged_out(b)
    txt = b.read()
    c.contains("主标题前半", "为 SaaS 构建的", txt)
    c.contains("主标题高亮", "AI 工作台", txt)
    c.contains("主 CTA 进入工作台", "进入工作台", txt)
    c.contains("上线指南链接", "查看上线指南", txt)
    c.contains("使用文档入口", "使用文档", txt)
    c.contains("GitHub 外链", "开源地址", b.snap())
    links = b.eval_json("""[...document.querySelectorAll('a')].map(a => ({text:(a.innerText||'').trim().slice(0,40), href:a.getAttribute('href'), target:a.getAttribute('target'), rel:a.getAttribute('rel')}))""")
    cta = next((l for l in links if "进入工作台" in (l["text"] or "")), None)
    docs = next((l for l in links if "查看上线指南" in (l["text"] or "")), None)
    gh = next((l for l in links if "github.com" in (l["href"] or "")), None)
    c.ok("主 CTA 指向控制台", bool(cta and "/console" in cta["href"]), str(cta))
    c.ok("上线指南指向文档站", bool(docs and "/docs/" in docs["href"]), str(docs))
    c.ok("GitHub 链接 target=_blank + rel=noopener", bool(gh and gh.get("target") == "_blank" and "noopener" in (gh.get("rel") or "")), str(gh))
    c.ok("语言选择器存在", 'combobox "界面语言"' in b.snap())
    c.ok("无页面 JS 错误", b.errors() == "", b.errors())
    c.shot("home")

# ---------- H-02 ----------
with rec.case("H-02", "首页语言切换中英并恢复", "P1", "H") as c:
    ok = switch_locale_via_ui(b, option_text="English")
    time.sleep(0.5)
    txt = b.read()
    c.js("切换 html lang 为 en", "document.documentElement.lang === 'en'", True, "lang=" + str(b.eval_value("document.documentElement.lang")))
    c.contains("英文主标题", "Build SaaS with an", txt)
    c.contains("英文 CTA", "Open workbench", txt)
    c.ok("英文首页无横向溢出", no_horizontal_overflow(b))
    c.shot("home-en")
    ok2 = switch_locale_via_ui(b, option_text="简体中文")
    time.sleep(0.5)
    txt2 = b.read()
    c.contains("切回中文主标题", "为 SaaS 构建的", txt2)
    c.js("恢复 html lang zh-CN", "document.documentElement.lang === 'zh-CN'", True, "lang=" + str(b.eval_value("document.documentElement.lang")))
    c.ok("语言切换入口可用", bool(ok and ok2), "en=%s zh=%s" % (ok, ok2))

# ---------- H-03 ----------
with rec.case("H-03", "HomeDemo 演示阶段/暂停/重播", "P1", "H") as c:
    b.goto("/", wait_ms=900)
    c.ok("演示区存在", bool(b.eval_value("Boolean(document.querySelector('[data-home-demo]'))")))
    c.ok("演示 aria-label 正确", b.eval_value("document.querySelector('[data-home-demo]')?.getAttribute('aria-label')") == "订单应用演示")
    stages = b.eval_json("[...document.querySelectorAll('[data-home-demo] [data-stage]')].map(e=>(e.innerText||'').trim())")
    c.eq("三阶段按钮", ["想法", "本地", "云端"], stages)
    # pause
    b.click_sel("[data-demo-toggle]"); time.sleep(0.3)
    c.js("暂停后 data-state=paused", "document.querySelector('[data-home-demo]').dataset.state === 'paused'", True, str(b.eval_value("document.querySelector('[data-home-demo]').dataset.state")))
    lab = b.eval_value("document.querySelector('[data-demo-toggle]')?.getAttribute('aria-label')")
    c.eq("暂停按钮 aria 变为继续演示", "继续演示", lab)
    c.shot("home-demo-paused")
    # manual stage while paused
    b.eval_value("document.querySelector('[data-home-demo] [data-stage=\"1\"]').click(); true"); time.sleep(0.3)
    c.ok("本地阶段显示工作区文件树", bool(b.eval_value("Boolean(document.querySelector('[data-workspace]'))")))
    b.eval_value("document.querySelector('[data-home-demo] [data-stage=\"2\"]').click(); true"); time.sleep(0.3)
    c.ok("云端阶段显示结果底座", bool(b.eval_value("Boolean(document.querySelector('[data-foundation]'))")))
    c.contains("云端阶段重放文案", "项变更已重放到云端", body_text(b))
    c.js("云端阶段 stage=2 且 current", "document.querySelector('[data-home-demo] [data-stage=\"2\"]').getAttribute('aria-current') === 'step'", True)
    # resume
    b.click_sel("[data-demo-toggle]"); time.sleep(0.3)
    c.js("继续后 state 非 paused", "document.querySelector('[data-home-demo]').dataset.state !== 'paused'", True)
    # replay
    b.click_sel("[data-demo-replay]"); time.sleep(0.25)
    c.js("重播回到阶段 0", "document.querySelector('[data-home-demo] [data-stage=\"0\"]').getAttribute('aria-current') === 'step'", True)
    c.ok("重播后显示想法提问", "帮我建一张订单表" in body_text(b))
    c.ok("演示交互无页面错误", b.errors() == "", b.errors())

# ---------- H-04 ----------
with rec.case("H-04", "HomeDemo 手动阶段与减少动态模式", "P2", "H") as c:
    b.goto("/", wait_ms=800)
    # pause then click stages to verify consistency
    st = b.eval_value("document.querySelector('[data-home-demo]')?.dataset.state")
    if st != "paused":
        b.click_sel("[data-demo-toggle]"); time.sleep(0.25)
    for i, expect in [(0, "[data-ask]"), (1, "[data-workspace]"), (2, "[data-foundation]")]:
        b.eval_value("document.querySelector('[data-home-demo] [data-stage=\"%d\"]').click(); true" % i)
        time.sleep(0.3)
        c.ok("手动切阶段 %d 渲染正确" % i, bool(b.eval_value("Boolean(document.querySelector('%s'))" % expect)))
        cur = b.eval_value("document.querySelector('[data-home-demo] [data-stage=\"%d\"]').getAttribute('aria-current')" % i)
        c.eq("阶段 %d aria-current" % i, "step", cur)
    # reduce motion emulation via eval matchMedia check; set via CDP not exposed -> record observation
    rm = b.eval_value("matchMedia('(prefers-reduced-motion: reduce)').matches")
    c.obs("减少动态模式", "当前浏览器 prefers-reduced-motion=%s；未强制注入 reduce 媒体特性，仅记录现状" % rm)
    if st != "paused":
        b.click_sel("[data-demo-toggle]"); time.sleep(0.2)

# ---------- H-05 ----------
with rec.case("H-05", "试试这样说卡片与确认弹窗", "P1", "H") as c:
    b.goto("/", wait_ms=800)
    cards = b.eval_json("[...document.querySelectorAll('[data-starter-grid] [data-starter]')].map(e=>({id:e.dataset.starter, text:(e.innerText||'').trim()}))")
    c.eq("样例卡片数量", 3, len(cards))
    c.ok("包含仿 JD 卡片", any(x["id"] == "jd" and "仿 JD 购物商城" in x["text"] for x in cards), str([x["id"] for x in cards]))
    c.ok("包含微信卡片", any(x["id"] == "wechat" and "微信聊天网页版" in x["text"] for x in cards))
    c.ok("包含 feeds 卡片", any(x["id"] == "x-feeds" and "类 X 的 feeds 平台" in x["text"] for x in cards))
    b.eval_value("document.querySelector('[data-starter=\"jd\"]').click(); true"); time.sleep(0.45)
    c.eq("弹窗标题", "开始搭建", dialog_title(b))
    dt = dialog_text(b)
    c.contains("弹窗说明模板描述", "建商品、购物车", dt)
    c.contains("提示词预览折叠入口", "查看将发送给助手的提示词", dt)
    c.ok("可取消弹窗", cancel_dialog(b))
    c.ok("取消后弹窗关闭", not dialog_open(b))

# ---------- H-06 ----------
with rec.case("H-06", "StarterLaunchModal 校验/引擎/预览", "P1", "H") as c:
    b.eval_value("document.querySelector('[data-starter=\"jd\"]').click(); true"); time.sleep(0.45)
    c.eq("弹窗标题", "开始搭建", dialog_title(b))
    default_name = b.eval_value("document.querySelector('#starter-project-name')?.value")
    c.eq("项目名默认值为模板标题", "仿 JD 购物商城", default_name)
    c.contains("新建项目提示", "每次开始都会新建一个项目", dialog_text(b))
    c.contains("引擎下拉默认 DuckDB", "DuckDB", b.snap())
    # clear name -> validation + disabled
    b.fill_sel("#starter-project-name", "")
    time.sleep(0.3)
    dt = dialog_text(b)
    c.obs("空名称校验表现", "留空项目名时无内联错误文案（validateProjectName 空串返回空），通过按钮禁用拦截")
    ok_btn_disabled = b.eval_value("(() => { const bs=[...document.querySelectorAll('[role=dialog] button')]; const b=bs.find(x=>(x.innerText||'').trim()==='开始搭建'); return b ? b.disabled : null; })()")
    c.eq("空名称时开始按钮禁用", True, ok_btn_disabled)
    # invalid char
    b.fill_sel("#starter-project-name", "bad/name")
    time.sleep(0.3)
    c.contains("非法字符校验提示", "名称不能包含路径分隔符或控制字符", dialog_text(b))
    # valid name
    b.fill_sel("#starter-project-name", "bcli_starter_h06preview")
    time.sleep(0.3)
    ok_btn_disabled2 = b.eval_value("(() => { const bs=[...document.querySelectorAll('[role=dialog] button')]; const b=bs.find(x=>(x.innerText||'').trim()==='开始搭建'); return b ? b.disabled : null; })()")
    c.eq("合法名称时开始按钮可用", False, ok_btn_disabled2)
    # engine switch to SQLite
    snap = b.snap()
    combos = list_combobox_refs(b)
    c.ok("弹窗存在引擎下拉", len(combos) >= 1, str(combos))
    if combos:
        ok_sel = choose_option(b, combos[0][0], "SQLite")
        c.ok("引擎可切换为 SQLite", ok_sel and "SQLite" in b.snap(), b.snap()[:300])
    # preview expand
    b.eval_value("(() => { const d=document.querySelector('[data-starter-preview]'); if(d) d.open = true; return true; })()")
    time.sleep(0.2)
    pre = b.eval_value("document.querySelector('[data-starter-preview] pre')?.innerText || ''")
    c.contains("提示词预览包含目标文本", "目标：做一个仿 JD", pre)
    c.ok("取消弹窗", cancel_dialog(b))

# ---------- H-07 ----------
H07_NAME = "bcli_starter_h07_%d" % (int(time.time()) % 100000)
with rec.case("H-07", "确认启动样例创建项目并跳转工作台", "P1", "H") as c:
    # login via console then return home
    b.goto("/console/agents", wait_ms=800)
    if "登录 SimpleBase" in b.read():
        login_ui(b)
        time.sleep(1.0)
    setup(b)
    b.goto("/", wait_ms=800)
    b.eval_value("document.querySelector('[data-starter=\"jd\"]').click(); true"); time.sleep(0.45)
    b.fill_sel("#starter-project-name", H07_NAME)
    time.sleep(0.25)
    ok, out, err = b.click_button("开始搭建")
    c.ok("点击开始搭建", ok, err)
    reached = b.wait_url("**/console/threads*", 12000)
    time.sleep(1.2)
    url = b.url()
    c.ok("跳转到协作群工作台", "/console/threads" in url, url)
    if "starter=" not in url:
        c.obs("starter 参数处理", "跳转后 query 为 %s（工作台自动创建会话并替换 query）" % url.split("?")[-1])
    snap = b.snap()
    c.contains("项目切换器显示新项目", H07_NAME, snap)
    txt = b.read()
    c.ok("工作台页面正常渲染", "协作群" in txt or "助手" in txt, txt[:200])
    # API verify project exists
    st, body = api.get("/v1/projects")
    pid = None
    if st == 200 and isinstance(body, dict):
        plist = body.get("projects") or body.get("items") or []
        for p in plist:
            if p.get("name") == H07_NAME:
                pid = p.get("id")
    c.ok("服务端已创建项目 %s" % H07_NAME, bool(pid), "status=%s pid=%s" % (st, pid))
    if pid:
        fx.setdefault("starter_project", {})["id"] = pid
        save_fixtures(fx)
    c.shot("starter-workspace")
    # observation of starter error / capability notice
    err_text = b.eval_value("document.querySelector('[data-starter-error]')?.innerText || ''")
    if err_text:
        c.obs("starter 自动流程提示", err_text[:200])
    c.ok("无未捕获页面错误", b.errors() == "", b.errors()[:300])
    # switch back to main project
    switch_project(b, P1)
    time.sleep(0.6)

# ---------- H-08 ----------
with rec.case("H-08", "首页能力介绍与页脚", "P2", "H") as c:
    b.goto("/", wait_ms=800)
    txt = b.read()
    c.contains("能力区标题", "从一句需求，到一个可用服务", txt)
    for h in ["AI 工作台", "Demo 一键上线", "一个对象存储底座"]:
        c.contains("能力卡 " + h, h, txt)
    c.contains("共享底座说明", "对象存储", txt)
    c.ok("命令示例渲染", "$ " in txt or "sbdev.py apply" in txt)
    c.contains("页脚版权/品牌", "SimpleBase", txt)
    links = b.eval_json("[...document.querySelectorAll('a')].map(a=>({text:(a.innerText||'').trim(), href:a.getAttribute('href'), rel:a.getAttribute('rel'), target:a.getAttribute('target')}))")
    foot_docs = [l for l in links if l["text"] == "使用文档"]
    gh = [l for l in links if "github.com" in (l["href"] or "")]
    c.ok("页脚使用文档链接存在", bool(foot_docs) and any((l["href"] or "").startswith("/docs") for l in foot_docs), str(foot_docs))
    c.ok("页脚 GitHub 链接存在", bool(gh))
    c.ok("整页无横向溢出", no_horizontal_overflow(b))
    c.shot("home-full", )

# ---------- H-09 ----------
with rec.case("H-09", "首页 375px 移动端与长文案", "P2", "H") as c:
    b.set_viewport(375, 812)
    b.goto("/", wait_ms=1200)
    b.wait_sel("h1", timeout_ms=5000)
    time.sleep(0.3)
    c.ok("375px 首页无整页横向溢出", no_horizontal_overflow(b))
    c.ok("移动端 CTA 可见", any(k in b.read() for k in ["进入工作台", "继续使用"]))
    c.ok("移动端演示区可操作", bool(b.eval_value("Boolean(document.querySelector('[data-demo-toggle]'))")))
    c.ok("移动端样例卡可操作", bool(b.eval_value("document.querySelector('[data-starter-grid] [data-starter]') !== null")))
    c.shot("home-375")
    b.set_viewport(1280, 800)

# ---------- DOC-01 ----------
with rec.case("DOC-01", "文档站默认模块与目录加载", "P1", "DOC") as c:
    b.set_viewport(1280, 800)
    b.goto("/docs", wait_ms=1100)
    txt = b.read()
    snap = b.snap()
    for tab in ["入门", "工作台", "数据", "自动化", "运维", "SDK", "博客"]:
        c.contains("模块页签 " + tab, 'tab "' + tab + '"', snap)
    c.contains("默认文档标题", "SimpleBase 入门", txt)
    c.absent("无加载失败告警", "未能加载文档", txt)
    side_links = b.eval_json("[...document.querySelectorAll('aside a')].map(a=>(a.innerText||'').trim())")
    c.ok("侧栏页面列表已渲染", isinstance(side_links, list) and len(side_links) >= 3, str(side_links)[:200])
    c.ok("文档页无 JS 错误", b.errors() == "", b.errors())
    c.shot("docs-home")

# ---------- DOC-02 ----------
with rec.case("DOC-02", "模块/页面切换与 URL 同步", "P1", "DOC") as c:
    b.goto("/docs", wait_ms=800)
    ok, _, _ = b.click_tab("数据")
    time.sleep(0.9)
    url = b.url()
    c.contains("切模块后 URL 同步", "/docs/data", url)
    txt = b.read()
    c.ok("模块内容切换", "数据概览" in txt or "SQL 与集合" in txt, txt[:200])
    # click sidebar page link (e.g., Key-Value)
    clicked = click_text_js(b, "Key-Value")
    time.sleep(0.9)
    url2 = b.url()
    c.ok("侧栏页面点击后 URL 为 /docs/data/<slug>", re.search(r"/docs/data/[^/]+", url2) is not None, url2)
    info = b.eval_json("({progress: document.querySelector('[data-docs-progress]')?.innerText || '', h1: document.querySelector('.docs-md h1')?.innerText || '', current: document.querySelector('aside a[aria-current=page]')?.innerText || ''})")
    c.ok("文档进度显示", bool(info and info.get("progress")), str(info))
    c.contains("当前侧栏项高亮", "Key-Value", info.get("current") or "")
    # prev/next click
    nxt = b.eval_value("(() => { const a=[...document.querySelectorAll('a')].find(x => (x.innerText||'').includes('下一篇')); if(a){a.scrollIntoView(); a.click(); return true;} return false; })()")
    time.sleep(0.9)
    c.ok("点击下一篇切换页面", bool(nxt) and b.url() != url2, "clicked=%s url=%s" % (nxt, b.url()))
    # boundary: first page prev absent
    b.goto("/docs/ops", wait_ms=800)
    # deep links reachable
    c.ok("深链直接访问文档模块", "/docs" in b.url() and len(b.read()) > 50, b.url())

# ---------- DOC-03 ----------
with rec.case("DOC-03", "文档渲染：锚点/代码复制/表格/站内链接", "P1", "DOC") as c:
    b.goto("/docs", wait_ms=1000)
    b.wait_sel(".docs-md table", timeout_ms=6000)
    time.sleep(0.3)
    txt = b.read()
    c.ok("文档正文渲染", len(txt) > 200, str(len(txt)))
    html = b.eval_value("document.querySelector('.docs-md')?.innerHTML || ''")
    c.ok("标题锚点链接存在", "id=\"first-use\"" in html or "链接到" in body_text(b) or "docs-anchor" in html or "heading" in html, html[:300])
    # heading anchor link present in accessible tree
    anchors = b.eval_value("document.querySelectorAll('.docs-md a[href^=\"#\"]').length")
    c.ok("渲染标题锚点链接", isinstance(anchors, int) and anchors >= 1, "anchors=%s" % anchors)
    # 表格渲染在默认文档页验证（quickstart 页不一定含表格）
    tbl_info = b.eval_json("(() => { const ts=[...document.querySelectorAll('.docs-md table')]; return {count: ts.length, display: ts.length ? getComputedStyle(ts[0]).display : ''}; })()")
    c.ok("表格样式渲染", isinstance(tbl_info, dict) and tbl_info.get("count", 0) >= 1 and tbl_info.get("display") == "table", str(tbl_info))
    # code copy
    has_copy = b.eval_value("Boolean([...document.querySelectorAll('button')].find(b => (b.innerText||'').includes('复制代码')))")
    if has_copy:
        clear_toasts(b)
        b.click_button("复制代码")
        time.sleep(0.4)
        c.ok("复制代码有成功反馈", wait_toast(b, "代码已复制", 4), str(toasts(b)))
    else:
        c.obs("当前文档无代码复制按钮", "改用其他页面验证复制")
        b.goto("/docs/getting-started/quickstart", wait_ms=900)
        has_copy2 = b.eval_value("Boolean([...document.querySelectorAll('button')].find(b => (b.innerText||'').includes('复制代码')))")
        if has_copy2:
            b.click_button("复制代码"); time.sleep(0.4)
            c.ok("复制代码有成功反馈", wait_toast(b, "代码已复制", 4), str(toasts(b)))
    # internal link navigation
    before = b.url()
    ok = b.eval_value("(() => { const a=[...document.querySelectorAll('.docs-md a')].find(a => (a.getAttribute('href')||'').startsWith('/docs/')); if(a){a.click(); return a.getAttribute('href');} return false; })()")
    time.sleep(0.9)
    c.ok("站内链接可跳转", bool(ok) and b.url() != before, "href=%s url=%s" % (ok, b.url()))
    c.ok("无 DOMPurify 误伤或脚本告警", b.errors() == "", b.errors())

# ---------- DOC-04 ----------
with rec.case("DOC-04", "文档搜索与结果跳转", "P1", "DOC") as c:
    b.goto("/docs", wait_ms=900)
    b.click_button("搜索文档"); time.sleep(0.4)
    c.ok("搜索弹窗打开", dialog_open(b))
    b.fill_label("输入文档搜索词", "云函数")
    time.sleep(1.2)
    opts = b.eval_json("[...document.querySelectorAll('#docs-search-results [role=option]')].map(e=>(e.innerText||'').trim().slice(0,80))")
    c.ok("搜索结果非空", isinstance(opts, list) and len(opts) > 0, str(opts)[:300])
    if opts:
        b.eval_value("document.querySelector('#docs-search-results [role=option]').click(); true")
        time.sleep(1.0)
        c.ok("点击结果跳转文档页", "/docs/" in b.url() and not dialog_open(b), b.url())
    # no match
    b.goto("/docs", wait_ms=800)
    b.click_button("搜索文档"); time.sleep(0.35)
    b.fill_label("输入文档搜索词", "zzzz-no-match-bcli-doc")
    time.sleep(1.0)
    c.contains("无匹配提示", "没有匹配的文档", body_text(b))
    b.press("Escape"); time.sleep(0.25)
    c.ok("关闭搜索弹窗", not dialog_open(b))

# ---------- DOC-05 ----------
with rec.case("DOC-05", "页内目录与锚点导航", "P1", "DOC") as c:
    b.goto("/docs", wait_ms=1000)
    toc_links = b.eval_json("[...document.querySelectorAll('aside[aria-label=\"本页目录\"] a')].map(a=>a.getAttribute('href'))")
    c.ok("页内目录渲染", isinstance(toc_links, list) and len(toc_links) >= 3, str(toc_links))
    if toc_links:
        target = toc_links[1]
        b.eval_value("document.querySelectorAll('aside[aria-label=\"本页目录\"] a')[1]?.click(); true")
        time.sleep(0.6)
        decoded_hash = b.eval_value("decodeURIComponent(location.hash || '')") or ""
        c.ok("点击目录项更新 URL hash", target == decoded_hash, "target=%s hash=%s url=%s" % (target, decoded_hash, b.url()))
        c.ok("点击目录项触发滚动", (b.eval_value("window.scrollY") or 0) > 0 or (b.eval_value("document.querySelector('.docs-md')?.scrollTop") or 0) > 0, "scrollY=%s" % b.eval_value("window.scrollY"))
    # anchor heading click as fallback
    b.goto("/docs", wait_ms=800)
    ok = b.eval_value("(() => { const a=document.querySelector('.docs-md a[href^=\"#\"]'); if(a){a.click(); return a.getAttribute('href');} return false; })()")
    time.sleep(0.5)
    c.ok("标题锚点可点击", bool(ok), str(ok))
    c.shot("docs-toc")

# ---------- DOC-06 ----------
with rec.case("DOC-06", "不存在文档与旧路径兼容", "P2", "DOC") as c:
    # legacy path
    b.goto("/docs/kv", wait_ms=900)
    time.sleep(0.6)
    legacy_url = b.url()
    c.eq("旧路径 /docs/kv 重定向", "/docs/data/kv", legacy_url.replace("http://127.0.0.1:5173", ""))
    # legacy module-only
    b.goto("/docs/gofunction", wait_ms=900)
    time.sleep(0.5)
    c.eq("旧路径 /docs/gofunction 重定向", "/docs/automation/gofunction", b.url().replace("http://127.0.0.1:5173", ""))
    # unknown module
    b.goto("/docs/no-such-module", wait_ms=900)
    time.sleep(0.6)
    c.obs("未知模块处理", "访问 /docs/no-such-module 后 URL=%s，内容标题=%s" % (b.url(), (b.eval_value("document.querySelector('.docs-md h1')?.innerText || ''"))))
    c.ok("未知模块有内容回退", len(b.read()) > 100, b.url())
    # unknown slug within valid module
    b.goto("/docs/data/no-such-slug", wait_ms=900)
    time.sleep(0.6)
    c.obs("未知 slug 处理", "访问 /docs/data/no-such-slug 后 URL=%s，页面=%s" % (b.url(), (b.eval_value("document.querySelector('.docs-md h1')?.innerText || ''"))))
    c.ok("未知 slug 页面有内容", len(b.read()) > 100, b.url())
    c.ok("无未捕获错误", b.errors() == "", b.errors())

# ---------- DOC-07 ----------
with rec.case("DOC-07", "移动端文档页", "P2", "DOC") as c:
    b.set_viewport(375, 812)
    b.goto("/docs/data/kv", wait_ms=1000)
    txt = b.read()
    c.ok("375px 文档无整页横向溢出", no_horizontal_overflow(b))
    c.ok("移动端页面选择控件存在", bool(b.eval_value("Boolean(document.querySelector('#docs-page-label')) && Boolean(document.querySelector('[aria-labelledby=docs-page-label]'))")))
    c.ok("侧栏在移动端隐藏", b.eval_value("getComputedStyle(document.querySelector('aside')).display") == "none")
    c.ok("文档正文可读", len(txt) > 100, str(len(txt)))
    c.shot("docs-375")
    b.set_viewport(1280, 800)

# ---------- DOC-08 ----------
with rec.case("DOC-08", "文档与控制台/首页互跳", "P2", "DOC") as c:
    b.set_viewport(1280, 800)
    b.goto("/docs", wait_ms=900)
    ok = click_text_js(b, "返回控制台")
    time.sleep(1.0)
    c.ok("返回控制台跳转", "/console" in b.url(), b.url())
    c.ok("保持登录态", "登录 SimpleBase" not in b.read())
    b.goto("/", wait_ms=800)
    ok2 = click_text_js(b, "查看上线指南")
    time.sleep(0.9)
    c.ok("首页进入文档", "/docs/" in b.url(), b.url())
    b.goto("/console/agents", wait_ms=900)
    c.ok("控制台仍保持登录", "登录 SimpleBase" not in b.read() and "/console" in b.url(), b.url())
    switch_project(b, P1)

print("HOME/DOC DONE", flush=True)
