#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
FKEY = fx["projects"][P1]["full_key"]
RAW = Api()

def hdr(key):
    return {"X-API-Key": key, "X-SimpleBase-Project": P1}

def goto_sb():
    prepare(b, "/console/sandboxes", P1)
    b.goto("/console/sandboxes", wait_ms=1000)
    b.wait_sel("table", timeout_ms=9000)
    wait_until(lambda: "云沙盒列表" in body_text(b), timeout=8, interval=0.3)
    time.sleep(0.4)

def rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim()).filter(t=>t && !t.includes('暂无数据') && !t.includes('没有符合当前筛选条件的结果'))""")
    return v if isinstance(v, list) else []

def all_rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def wait_rows(timeout=12, needle=None):
    wait_until(lambda: bool(rows()), timeout=timeout, interval=0.3)
    if needle:
        wait_until(lambda: bool(row_of(needle)), timeout=timeout, interval=0.3)

def row_of(needle):
    for r in rows():
        if needle in r:
            return r
    return None

def sel_option(label, option):
    return choose_option(b, '[aria-label="%s"]' % label, option, exact=True)

def dialog_btn_state(label):
    return b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); return x ? x.disabled : null; })()" % json.dumps(label))

def dialog_click(label):
    pt = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); if(!x||x.disabled) return null; const r=x.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()" % json.dumps(label))
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(0.4)
    return rc == 0

def el_value(sel):
    return b.eval_value("(() => { const e=document.querySelector(%s); return e ? e.value : null; })()" % json.dumps(sel))

def sb_create(name, timeout_s=300, template="host"):
    st, body = RAW.post("/e2b/sandboxes", {"templateID": template, "timeout": timeout_s, "metadata": {"name": name}}, headers=hdr(FKEY))
    return st, (body.get("sandboxID") if isinstance(body, dict) else None), body

def sb_list():
    st, body = RAW.get("/e2b/v2/sandboxes", headers=hdr(FKEY))
    return st, (body if isinstance(body, list) else [])

# ================= SB-01 retest =================
with rec.case("SB-01", "沙盒列表：表头八列、状态/来源筛选、空态、刷新（重测）", "P1", "SB") as c:
    goto_sb()
    wait_rows(12)
    h = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("表头八列", ["名称", "状态", "模板", "规格", "来源", "最近活跃", "到期", "操作"], h if isinstance(h, list) else h)
    txt = body_text(b)
    c.contains("加载云沙盒列表卡片标题", "云沙盒列表", txt)
    rs = rows()
    c.ok("存在遗留沙盒行", bool(rs), str(rs)[:400])
    r0 = rs[0] if rs else ""
    c.contains("行含模板 alias base", "base", r0)
    c.contains("行含规格 1C / 256M", "1C / 256M", r0)
    c.ok("行含来源与状态", ("running" in r0 or "paused" in r0) and ("控制台" in r0 or "API" in r0), r0[:250])
    c.obs("模板列展示 alias", "列表模板列展示接口 alias（base）；创建弹窗模板选项来自 capabilities.images（host），两处展示不同名")
    c.shot("list")
    # 状态筛选 running：若当前无 running 行则为空（SB-02/04 后已有 running）
    has_running = any("running" in r for r in rs)
    c.ok("按状态筛选选 running", sel_option("按状态过滤", "running"))
    time.sleep(0.6)
    rs_run = rows()
    if has_running:
        c.ok("running 筛选仅展示运行中行", bool(rs_run) and all("running" in r for r in rs_run), str(rs_run)[:300])
    else:
        c.ok("running 筛选展示空态", not rs_run and "没有符合当前筛选条件的结果" in body_text(b), str(all_rows())[:300])
    # 状态筛选 paused
    c.ok("按状态筛选选 paused", sel_option("按状态过滤", "paused"))
    time.sleep(0.6)
    rs_p = rows()
    c.ok("paused 筛选仅展示 paused 行", all("paused" in r for r in rs_p) and any("bcli-sandbox" in r for r in rs_p), str(rs_p)[:300])
    # 来源筛选 Agent -> 空态（过滤掉空态占位行后）
    c.ok("按来源筛选选 Agent", sel_option("按来源过滤", "Agent"))
    time.sleep(0.6)
    txt2 = body_text(b)
    c.ok("Agent 来源筛选结果为空态", not rows() and "没有符合当前筛选条件的结果" in txt2, "rows=%s" % str(all_rows())[:300])
    c.contains("空态提供清除筛选", "清除筛选", txt2)
    c.shot("filter-empty")
    okc, _, _ = b.click_button("清除筛选")
    time.sleep(0.7)
    c.ok("点击清除筛选恢复列表", okc and bool(rows()), str(rows())[:300])
    # 来源 控制台
    c.ok("按来源筛选选 控制台", sel_option("按来源过滤", "控制台"))
    time.sleep(0.6)
    c.ok("控制台来源筛选仅展示控制台行", bool(rows()) and all("控制台" in r for r in rows()), str(rows())[:300])
    sel_option("按状态过滤", "全部"); time.sleep(0.3)
    sel_option("按来源过滤", "全部"); time.sleep(0.3)
    okr, _, _ = b.click_button("刷新")
    time.sleep(1.0)
    c.ok("刷新按钮可用且列表保持", okr and bool(rows()), str(rows())[:300])

# ================= SB-02 retest =================
SB_NAME = "bcli-sb2-%d" % TS
with rec.case("SB-02", "新建沙盒：名称/模板/存活时间校验与创建（重测）", "P1", "SB") as c:
    goto_sb()
    ok, _, err = b.click_button("新建沙盒")
    time.sleep(0.6)
    c.ok("打开新建云沙盒弹窗", ok and dialog_open(b), err)
    c.eq("弹窗标题", "新建云沙盒", dialog_title(b))
    c.eq("存活时间默认 300", "300", str(el_value("#sb-create-timeout")))
    tmpl_txt = str(b.eval_value("(document.querySelector('#sb-create-image')?.innerText||'').trim()"))
    c.contains("默认模板展示 host", "host", tmpl_txt)
    c.ok("模板 Select 可展开并选 host", choose_option(b, "#sb-create-image", "host", exact=True))
    b.fill_sel("#sb-create-name", "Bad_Name"); time.sleep(0.35)
    c.contains("非法名称错误提示", "仅限小写字母、数字与连字符，最长 63 位", dialog_text(b))
    c.eq("非法名称时确定按钮禁用", True, dialog_btn_state("确定"))
    b.fill_sel("#sb-create-name", ""); time.sleep(0.3)
    c.eq("空名称时确定按钮可用", False, dialog_btn_state("确定"))
    c.obs("名称必填语义", "UI 标签为「名称（留空自动生成）」，空名称可提交；与需求『名称必填』表述不一致，按实现设计记录")
    b.fill_sel("#sb-create-name", SB_NAME)
    b.fill_sel("#sb-create-timeout", "0"); time.sleep(0.4)
    c.contains("超时 0 校验提示", "请输入 1 到 1800 之间的整数", dialog_text(b))
    c.eq("超时 0 时确定按钮禁用", True, dialog_btn_state("确定"))
    b.fill_sel("#sb-create-timeout", "2000"); time.sleep(0.4)
    c.eq("超时 2000 时确定按钮禁用", True, dialog_btn_state("确定"))
    b.fill_sel("#sb-create-timeout", "600"); time.sleep(0.4)
    c.eq("超时合法时确定按钮可用", False, dialog_btn_state("确定"))
    c.shot("create-modal")
    clear_toasts(b)
    okc = dialog_click("确定")
    c.ok("点击确定提交创建", okc)
    got = wait_until(lambda: any("云沙盒已创建" in t for t in toasts(b)), timeout=25, interval=0.35)
    c.ok("创建成功 toast", bool(got), "toasts=" + str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 8))
    wait_rows(20, SB_NAME)
    time.sleep(0.5)
    row = row_of(SB_NAME)
    c.ok("新沙盒出现在列表", bool(row), str(rows())[:500])
    c.ok("新沙盒状态 running", "running" in (row or ""), row or "")
    c.shot("created")
    fx2 = load_fixtures()
    fx2["sandbox"] = {"name": SB_NAME, "timeout": 600}
    save_fixtures(fx2)

# ================= SB-03 retest =================
with rec.case("SB-03", "沙盒抽屉：信息/终端连接与 echo/文件页签/关闭（重测）", "P1", "SB") as c:
    name = (load_fixtures().get("sandbox") or {}).get("name") or "bcli-sb-38459"
    goto_sb()
    wait_rows(12, name)
    row = row_of(name) or ""
    if "running" not in row:
        row_click(b, name, "恢复")
        wait_until(lambda: "running" in (row_of(name) or ""), timeout=10, interval=0.3)
    c.ok("目标沙盒 running", "running" in (row_of(name) or ""), str(row_of(name)))
    b.clear_console()
    clear_toasts(b)
    ok = row_click(b, name, "打开")
    time.sleep(0.7)
    c.ok("打开沙盒抽屉", ok and dialog_open(b), "dialog=" + dialog_title(b))
    c.contains("抽屉标题为沙盒名", name, dialog_title(b))
    dtxt = dialog_text(b)
    c.ok("抽屉含终端/文件/信息页签", all(k in dtxt for k in ["终端", "文件", "信息"]), dtxt[:200])
    def term_status():
        return b.eval_value("(() => { const e=document.querySelector('[data-testid=terminal-status]'); return e?e.innerText.trim():''; })()") or ""
    connected = wait_until(lambda: "已连接" in term_status(), timeout=8, interval=0.4)
    status_txt = term_status()
    # 后端票据 API 复核
    st, lst = sb_list()
    sid = next((x.get("sandboxID") for x in lst if name in json.dumps(x)), None)
    api2 = Api(); api2.login(fx["admin_user"], fx["admin_pass"])
    st_t, body_t = api2.post("/e2b/ext/sandboxes/%s/terminal-tickets" % sid, headers={"X-SimpleBase-Project": P1}) if sid else (0, None)
    c.ok("后端 terminal-tickets 接口返回票据", st_t == 200 and isinstance(body_t, dict) and bool(body_t.get("ticket")), "status=%s body=%s" % (st_t, str(body_t)[:200]))
    if connected:
        c.ok("终端连接成功（状态已连接）", True, status_txt)
        pt = b.eval_value("(() => { const e=document.querySelector('[data-testid=terminal-host]'); if(!e) return null; const r=e.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()")
        b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
        time.sleep(0.35)
        b.run(["keyboard", "inserttext", "echo BCLI_TERM_%d" % TS]); time.sleep(0.25)
        b.press("Enter")
        got = wait_until(lambda: ("BCLI_TERM_%d" % TS) in (b.eval_value("(document.querySelector('.xterm-screen')?.innerText)||''") or ""), timeout=8, interval=0.4)
        c.ok("终端 echo 命令回显输出", bool(got), "term=" + str(b.eval_value("(document.querySelector('.xterm-screen')?.innerText)||''"))[-250:])
        c.shot("terminal-echo")
    else:
        con = b.console()
        c.block("终端连接", "状态=%r；xterm 动态依赖当前 dev 服务不可用（Vite 504 Outdated Optimize Dep / ui/node_modules 缺失），后端票据接口 200 正常；console=%s" % (status_txt, con[-350:]))
        c.obs("终端失败文案归因", "SandboxTerminal.connect 的 catch 将 xterm 模块加载失败与取票失败统一显示为『无法获取终端票据』，未区分原因")
        c.shot("terminal-blocked")
    # 信息页签
    ok, _, _ = b.click_tab("信息")
    time.sleep(0.5)
    itxt = dialog_text(b)
    c.ok("切换到信息页签", ok and ("状态 · 来源" in itxt), itxt[:300])
    for kw in ["模板", "ID", "规格", "启动时间", "最近活跃", "到期时间", "E2B SDK 接入"]:
        c.contains("信息页展示 " + kw, kw, itxt)
    c.absent("SSH 未启用时不展示 SSH 登录段", "SSH 登录", itxt)
    c.ok("存在复制接入片段按钮", "复制接入片段" in itxt and "复制 curl 示例" in itxt)
    before = set(toasts(b))
    okc, _, _ = b.click_button("复制接入片段"); time.sleep(0.7)
    nt = [t for t in toasts(b) if t not in before]
    c.obs("复制接入片段反馈", "click=%s new_toasts=%s" % (okc, nt))
    c.shot("info")
    # 文件页签
    okf, _, _ = b.click_tab("文件"); time.sleep(1.0)
    ftxt = dialog_text(b)
    c.ok("切换到文件页签", okf and ("上一级" in ftxt or "刷新" in ftxt), ftxt[:400])
    c.obs("文件页签加载内容", ftxt[:350].replace("\n", " | "))
    b.press("Escape"); time.sleep(0.5)
    if dialog_open(b):
        b.click_button("Close"); time.sleep(0.4)
    c.ok("关闭抽屉", not dialog_open(b))
    c.eq("关闭后终端宿主已卸载", 0, b.eval_value("document.querySelectorAll('[data-testid=terminal-host]').length"))

# ================= SB-05 retest =================
DEL_NAME = "bcli-sb-del2-%d" % TS
with rec.case("SB-05", "状态/来源筛选与删除确认/取消/移除（重测）", "P1", "SB") as c:
    st, sid, body = sb_create(DEL_NAME, timeout_s=180)
    c.eq("API 创建临时待删沙盒", 201, st, str(body)[:300])
    c.ok("返回 sandboxID", bool(sid), str(sid))
    goto_sb()
    b.click_button("刷新"); time.sleep(1.0)
    wait_rows(10, DEL_NAME)
    c.ok("刷新后列表出现待删沙盒", bool(row_of(DEL_NAME)), str(rows())[:500])
    c.ok("筛选状态 running", sel_option("按状态过滤", "running")); time.sleep(0.5)
    c.ok("筛选来源 API", sel_option("按来源过滤", "API")); time.sleep(0.5)
    rs = rows()
    c.ok("筛选中包含 API 新建沙盒", any(DEL_NAME in r for r in rs), str(rs)[:400])
    c.ok("筛选排除控制台沙盒", not any("bcli-sandbox" in r for r in rs), str(rs)[:400])
    c.shot("filter-api-running")
    okc = row_click(b, DEL_NAME, "删除"); time.sleep(0.6)
    c.ok("打开删除确认弹窗", okc and dialog_open(b), "dialog=" + dialog_title(b))
    c.contains("删除确认包含沙盒名", DEL_NAME, dialog_text(b))
    okcancel, _, _ = b.click_button("取消"); time.sleep(0.5)
    c.ok("取消删除后弹窗关闭", okcancel and not dialog_open(b))
    c.ok("取消后沙盒仍存在", bool(row_of(DEL_NAME)), str(rows())[:300])
    clear_toasts(b)
    row_click(b, DEL_NAME, "删除"); time.sleep(0.6)
    okd = dialog_click("确定")
    c.ok("点击确定确认删除", okd)
    got = wait_until(lambda: any("沙盒已删除" in t for t in toasts(b)), timeout=10, interval=0.3)
    c.ok("删除成功 toast", bool(got), str(toasts(b)))
    wait_until(lambda: not row_of(DEL_NAME), timeout=10, interval=0.35)
    c.ok("删除后列表行消失", not row_of(DEL_NAME), str(rows())[:400])
    stl, lst = sb_list()
    c.ok("API 列表不含已删除沙盒", sid not in [x.get("sandboxID") for x in lst], "sid=" + str(sid))
    # 重置筛选后确认主测试沙盒仍保留
    sel_option("按状态过滤", "全部"); time.sleep(0.3)
    sel_option("按来源过滤", "全部"); time.sleep(0.4)
    main_name = (load_fixtures().get("sandbox") or {}).get("name") or ""
    c.ok("主测试沙盒仍保留", bool(main_name) and bool(row_of(main_name)), "main=%s rows=%s" % (main_name, str(rows())[:400]))
    c.shot("after-delete")
    fx2 = load_fixtures(); fx2["sandbox_deleted"] = {"name": DEL_NAME, "id": sid}; save_fixtures(fx2)

print("DONE retest-sb")
