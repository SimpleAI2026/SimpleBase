#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
import ui as _ui
from common import switch_project, logout_ui

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
FKEY = fx["projects"][P1]["full_key"]
RKEY = fx["projects"][P1]["readonly_key"]
RAW = Api()  # no bearer token: exercise project API keys only

def hdr(key):
    return {"X-API-Key": key, "X-SimpleBase-Project": P1}

def goto_sb():
    prepare(b, "/console/sandboxes", P1)
    b.goto("/console/sandboxes", wait_ms=1000)
    b.wait_sel("table", timeout_ms=9000)
    wait_until(lambda: "云沙盒列表" in body_text(b), timeout=8, interval=0.3)
    time.sleep(0.4)

def rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r => { const q=r.getBoundingClientRect(); return q.width>0 && q.height>0; }).map(r => (r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def headers():
    v = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    return v if isinstance(v, list) else []

def wait_rows(timeout=12, needle=None):
    def _ok():
        rs = rows()
        if needle:
            return any(needle in r for r in rs)
        return bool(rs)
    wait_until(_ok, timeout=timeout, interval=0.3)

def row_of(needle):
    for r in rows():
        if needle in r:
            return r
    return None

def dialog_btn_state(label):
    return _ui.dialog_button_state(b, label)

def dialog_click(label):
    return _ui.dialog_click(b, label, wait=0.4)

def el_value(sel):
    return b.eval_value("(() => { const e=document.querySelector(%s); return e ? e.value : null; })()" % json.dumps(sel))

def sel_option(label, option):
    return choose_option(b, '[aria-label="%s"]' % label, option, exact=True)

def sb_create(name, timeout_s=600, template="host"):
    st, body = RAW.post("/e2b/sandboxes", {"templateID": template, "timeout": timeout_s,
                                            "metadata": {"name": name}}, headers=hdr(FKEY))
    return st, (body.get("sandboxID") if isinstance(body, dict) else None), body

def sb_list():
    st, body = RAW.get("/e2b/v2/sandboxes", headers=hdr(FKEY))
    return st, (body if isinstance(body, list) else [])

def ensure_running(name):
    """Ensure sandbox row is running via UI; returns True if running."""
    goto_sb()
    wait_rows(10, name)
    r = row_of(name)
    if r and " running " in (" " + r + " "):
        return True
    row_click(b, name, "恢复")
    wait_until(lambda: "沙盒已恢复" in " ".join(toasts(b)), timeout=6, interval=0.25)
    wait_until(lambda: (row_of(name) or "").find("running") >= 0, timeout=8, interval=0.3)
    return " running " in (" " + (row_of(name) or "") + " ")

# ================= SB-01 =================
with rec.case("SB-01", "沙盒列表：表头八列、状态/来源筛选、空态、刷新", "P1", "SB") as c:
    goto_sb()
    wait_rows(12)
    h = headers()
    c.eq("表头八列", ["名称", "状态", "模板", "规格", "来源", "最近活跃", "到期", "操作"], h)
    txt = body_text(b)
    c.contains("加载云沙盒列表卡片标题", "云沙盒列表", txt)
    rs = rows()
    c.ok("存在种子/遗留沙盒行", any("bcli-sandbox" in r for r in rs), str(rs)[:500])
    r0 = row_of("bcli-sandbox") or (rs[0] if rs else "")
    c.contains("行含模板 host", "host", r0)
    c.contains("行含规格 1C / 256M", "1C / 256M", r0)
    c.contains("状态为 paused", "paused", r0)
    c.shot("list")
    # 状态筛选 running -> 空态
    c.ok("按状态筛选选 running", sel_option("按状态过滤", "running"))
    time.sleep(0.5)
    time.sleep(0.2)
    txt2 = body_text(b)
    c.ok("running 筛选结果为空态", "没有符合当前筛选条件的结果" in txt2 or "暂无云沙盒" in txt2, txt2[-500:])
    c.contains("空态提供清除筛选", "清除筛选", txt2)
    c.shot("filter-empty")
    okc, _, _ = b.click_button("清除筛选")
    time.sleep(0.6)
    c.ok("点击清除筛选恢复列表", okc and bool(rows()), str(rows())[:300])
    # 状态 paused + 来源 控制台
    c.ok("按状态筛选选 paused", sel_option("按状态过滤", "paused"))
    time.sleep(0.4)
    c.ok("paused 过滤后 bcli-sandbox 可见", bool(row_of("bcli-sandbox")), str(rows())[:300])
    c.ok("按来源筛选存在", bool(b.eval_value("Boolean(document.querySelector('[aria-label=\"按来源过滤\"]'))")))
    c.ok("按来源筛选选 Agent", sel_option("按来源过滤", "Agent"))
    time.sleep(0.4)
    c.ok("Agent 来源筛选为空态", not rows(), str(rows())[:300])
    c.ok("按来源筛选选 控制台", sel_option("按来源过滤", "控制台"))
    time.sleep(0.4)
    c.ok("控制台来源 + paused 行可见", bool(row_of("bcli-sandbox")), str(rows())[:300])
    # 还原两个筛选项为全部
    c.ok("状态筛选还原全部", sel_option("按状态过滤", "全部"))
    time.sleep(0.3)
    c.ok("来源筛选还原全部", sel_option("按来源过滤", "全部"))
    time.sleep(0.3)
    # 刷新
    okr, _, _ = b.click_button("刷新")
    time.sleep(1.0)
    c.ok("刷新按钮可用且列表保持", okr and bool(rows()), str(rows())[:300])

# ================= SB-02 =================
SB_NAME = "bcli-sb-%d" % TS
with rec.case("SB-02", "新建沙盒：名称/模板/存活时间校验与创建", "P1", "SB") as c:
    goto_sb()
    ok, _, err = b.click_button("新建沙盒")
    time.sleep(0.6)
    c.ok("打开新建云沙盒弹窗", ok and dialog_open(b), err)
    c.eq("弹窗标题", "新建云沙盒", dialog_title(b))
    c.eq("存活时间默认 300", "300", str(el_value("#sb-create-timeout")))
    c.eq("默认模板 host", "host", str(el_value("#sb-create-image")))
    # 模板下拉可展开并含 host
    c.ok("模板 Select 可展开", choose_option(b, "#sb-create-image", "host", exact=True))
    # 非法名称
    b.fill_sel("#sb-create-name", "Bad_Name")
    time.sleep(0.35)
    dtxt = dialog_text(b)
    c.contains("非法名称错误提示", "仅限小写字母、数字与连字符，最长 63 位", dtxt)
    c.eq("非法名称时确定按钮禁用", True, dialog_btn_state("确定"))
    # 空名称（实现支持留空自动生成）
    b.fill_sel("#sb-create-name", "")
    time.sleep(0.3)
    c.eq("空名称时确定按钮可用", False, dialog_btn_state("确定"))
    c.obs("名称必填语义", "UI 标签为「名称（留空自动生成）」，空名称可提交；与需求条目『名称必填』表述不一致，按实现设计记录")
    # 合法名称 + 非法超时
    b.fill_sel("#sb-create-name", SB_NAME)
    b.fill_sel("#sb-create-timeout", "0")
    time.sleep(0.4)
    c.contains("超时 0 校验提示", "请输入 1 到 1800 之间的整数", dialog_text(b))
    c.eq("超时 0 时确定按钮禁用", True, dialog_btn_state("确定"))
    b.fill_sel("#sb-create-timeout", "2000")
    time.sleep(0.4)
    c.eq("超时 2000 时确定按钮禁用", True, dialog_btn_state("确定"))
    b.fill_sel("#sb-create-timeout", "600")
    time.sleep(0.4)
    c.eq("超时合法时确定按钮可用", False, dialog_btn_state("确定"))
    c.shot("create-modal")
    # 提交创建
    okc = dialog_click("确定")
    c.ok("点击确定提交创建", okc)
    got_toast = wait_until(lambda: any("云沙盒已创建" in t for t in toasts(b)), timeout=25, interval=0.35)
    c.ok("创建成功 toast", bool(got_toast), "toasts=" + str(toasts(b)))
    closed = wait_until(lambda: not dialog_open(b), timeout=8, interval=0.25)
    c.ok("创建后弹窗关闭", bool(closed))
    wait_rows(20, SB_NAME)
    time.sleep(0.5)
    row = row_of(SB_NAME)
    c.ok("新沙盒出现在列表", bool(row), str(rows())[:500])
    c.ok("新沙盒状态 running", "running" in (row or ""), row or "")
    c.shot("created")
    fx2 = load_fixtures()
    fx2["sandbox"] = {"name": SB_NAME, "timeout": 600}
    save_fixtures(fx2)

# ================= SB-03 =================
with rec.case("SB-03", "沙盒抽屉：信息/终端连接与 echo/文件页签/关闭", "P1", "SB") as c:
    name = (load_fixtures().get("sandbox") or {}).get("name") or "bcli-sandbox"
    running = ensure_running(name)
    c.ok("目标沙盒处于 running", running, "name=" + name + " row=" + str(row_of(name)))
    ok = row_click(b, name, "打开")
    time.sleep(0.6)
    c.ok("打开沙盒抽屉", ok and dialog_open(b), "dialog=" + dialog_title(b))
    dtxt = dialog_text(b)
    c.contains("抽屉标题为沙盒名", name, dialog_title(b))
    snap = b.snap()
    c.contains("存在终端页签", "终端", dtxt)
    c.contains("存在文件页签", "文件", dtxt)
    c.contains("存在信息页签", "信息", dtxt)
    # 等待终端连接
    def term_status():
        return b.eval_value("(() => { const e=document.querySelector('[data-testid=terminal-status]'); return e?e.innerText.trim():''; })()") or ""
    connected = wait_until(lambda: "已连接" in term_status(), timeout=15, interval=0.4)
    c.ok("终端连接成功（状态已连接）", bool(connected), "status=" + str(term_status()) + " dialog=" + dialog_text(b)[:300])
    c.shot("terminal")
    if connected:
        pt = b.eval_value("(() => { const e=document.querySelector('[data-testid=terminal-host]'); if(!e) return null; const r=e.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()")
        if isinstance(pt, dict):
            b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
            time.sleep(0.35)
            cmd = "echo BCLI_TERM_%d" % TS
            b.run(["keyboard", "inserttext", cmd])
            time.sleep(0.25)
            b.press("Enter")
            def term_text():
                v = b.eval_value("(() => { const e=document.querySelector('.xterm-screen') || document.querySelector('[data-testid=terminal-host]'); return e?e.innerText:''; })()")
                return v or ""
            got = wait_until(lambda: ("BCLI_TERM_%d" % TS) in term_text(), timeout=8, interval=0.4)
            c.ok("终端 echo 命令回显输出", bool(got), "term=" + term_text()[-300:])
            c.shot("terminal-echo")
        else:
            c.fail("定位终端宿主元素", "terminal-host not found")
    # 信息页签
    ok, _, _ = b.click_tab("信息")
    time.sleep(0.5)
    itxt = dialog_text(b)
    c.ok("切换到信息页签", ok and ("状态 · 来源" in itxt), itxt[:300])
    c.contains("信息页展示模板/规格", "模板", itxt)
    c.contains("信息页展示 ID", "ID", itxt)
    c.contains("信息页展示启动时间", "启动时间", itxt)
    c.contains("信息页展示到期时间", "到期时间", itxt)
    c.contains("信息页展示 E2B 接入片段", "E2B SDK 接入", itxt)
    c.absent("SSH 未启用时不展示 SSH 登录段", "SSH 登录", itxt)
    c.ok("存在复制接入片段按钮", "复制接入片段" in itxt)
    c.ok("存在复制 curl 示例按钮", "复制 curl 示例" in itxt)
    # 复制接入片段：验证提示与 clipboard read 内容
    before = set(toasts(b))
    okc, _, _ = b.click_button("复制接入片段")
    time.sleep(0.7)
    nt = [t for t in toasts(b) if t not in before]
    c.ok("复制接入片段成功提示", okc and any("接入片段已复制" in t for t in nt), "click=%s new_toasts=%s" % (okc, nt))
    snippet = b.clipboard_read()
    c.ok("剪贴板内容为 E2B 接入片段", ("E2B_API_KEY" in snippet) and ("E2B_API_URL" in snippet) and ("E2B_SANDBOX_URL" in snippet) and ("Sandbox.connect" in snippet), snippet[:200])
    c.shot("info")
    # 文件页签
    okf, _, _ = b.click_tab("文件")
    time.sleep(1.0)
    ftxt = dialog_text(b)
    c.ok("切换到文件页签", okf and ("上一级" in ftxt or "刷新" in ftxt), ftxt[:400])
    c.obs("文件页签加载内容", ftxt[:400].replace("\n", " | "))
    # 关闭抽屉
    b.press("Escape")
    time.sleep(0.5)
    if dialog_open(b):
        b.click_button("Close")
        time.sleep(0.4)
    c.ok("关闭抽屉", not dialog_open(b))
    gone = b.eval_value("document.querySelectorAll('[data-testid=terminal-host]').length")
    c.eq("关闭后终端宿主已卸载", 0, gone)

# ================= SB-04 =================
with rec.case("SB-04", "暂停/恢复沙盒并在刷新后保持状态", "P1", "SB") as c:
    name = (load_fixtures().get("sandbox") or {}).get("name") or "bcli-sandbox"
    c.ok("准备 running 状态", ensure_running(name), str(row_of(name)))
    # 暂停
    clear_toasts(b)
    okp = row_click(b, name, "暂停")
    c.ok("点击行内暂停", okp)
    got = wait_until(lambda: any("沙盒已暂停" in t for t in toasts(b)), timeout=8, interval=0.3)
    c.ok("暂停成功 toast", bool(got), str(toasts(b)))
    wait_until(lambda: "paused" in (row_of(name) or ""), timeout=8, interval=0.3)
    c.ok("暂停后行状态为 paused", "paused" in (row_of(name) or ""), str(row_of(name)))
    c.shot("paused")
    # 刷新后保持 paused
    b.goto("/console/sandboxes", wait_ms=1200)
    wait_rows(12, name)
    c.ok("刷新后仍为 paused", "paused" in (row_of(name) or ""), str(row_of(name)))
    # 恢复
    clear_toasts(b)
    okr = row_click(b, name, "恢复")
    c.ok("点击行内恢复", okr)
    got2 = wait_until(lambda: any("沙盒已恢复" in t for t in toasts(b)), timeout=10, interval=0.3)
    c.ok("恢复成功 toast", bool(got2), str(toasts(b)))
    wait_until(lambda: "running" in (row_of(name) or ""), timeout=10, interval=0.3)
    c.ok("恢复后行状态为 running", "running" in (row_of(name) or ""), str(row_of(name)))
    # 刷新后保持 running
    b.goto("/console/sandboxes", wait_ms=1200)
    wait_rows(12, name)
    c.ok("刷新后仍为 running", "running" in (row_of(name) or ""), str(row_of(name)))
    c.shot("resumed")

# ================= SB-05 =================
DEL_NAME = "bcli-sb-del-%d" % TS
with rec.case("SB-05", "状态/来源筛选与删除确认/取消/移除（清理临时沙盒）", "P1", "SB") as c:
    st, sid, body = sb_create(DEL_NAME, timeout_s=180)
    c.eq("API 创建临时待删沙盒", 201, st, str(body)[:300])
    c.ok("返回 sandboxID", bool(sid), str(sid))
    goto_sb()
    okr, _, _ = b.click_button("刷新")
    time.sleep(1.0)
    wait_rows(10, DEL_NAME)
    c.ok("刷新后列表出现待删沙盒", bool(row_of(DEL_NAME)), str(rows())[:500])
    # 组合筛选 running + API
    c.ok("筛选状态 running", sel_option("按状态过滤", "running"))
    time.sleep(0.5)
    c.ok("筛选来源 API", sel_option("按来源过滤", "API"))
    time.sleep(0.5)
    rs = rows()
    c.ok("筛选中包含 API 新建沙盒", any(DEL_NAME in r for r in rs), str(rs)[:400])
    c.ok("筛选排除控制台沙盒", not any("bcli-sandbox" in r for r in rs), str(rs)[:400])
    c.shot("filter-api-running")
    # 取消删除
    okc = row_click(b, DEL_NAME, "删除")
    time.sleep(0.6)
    c.ok("打开删除确认弹窗", okc and dialog_open(b), "dialog=" + dialog_title(b))
    c.contains("删除确认包含沙盒名", DEL_NAME, dialog_text(b))
    okcancel, _, _ = b.click_button("取消")
    time.sleep(0.5)
    c.ok("取消删除后弹窗关闭", okcancel and not dialog_open(b))
    c.ok("取消后沙盒仍存在", bool(row_of(DEL_NAME)), str(rows())[:300])
    # 确认删除
    clear_toasts(b)
    row_click(b, DEL_NAME, "删除")
    time.sleep(0.6)
    okd = dialog_click("确定")
    c.ok("点击确定确认删除", okd)
    got = wait_until(lambda: any("沙盒已删除" in t for t in toasts(b)), timeout=10, interval=0.3)
    c.ok("删除成功 toast", bool(got), str(toasts(b)))
    wait_until(lambda: not row_of(DEL_NAME), timeout=10, interval=0.35)
    c.ok("删除后列表行消失", not row_of(DEL_NAME), str(rows())[:400])
    stl, lst = sb_list()
    ids = [x.get("sandboxID") for x in lst]
    c.ok("API 列表不含已删除沙盒", sid not in ids, "ids=" + str(ids))
    c.ok("主测试沙盒仍保留", bool(row_of((load_fixtures().get("sandbox") or {}).get("name") or "")) or any("bcli-sandbox" in r for r in rows()), str(rows())[:400])
    # 重置筛选
    sel_option("按状态过滤", "全部"); time.sleep(0.2)
    sel_option("按来源过滤", "全部"); time.sleep(0.2)
    fx2 = load_fixtures()
    fx2["sandbox_deleted"] = {"name": DEL_NAME, "id": sid}
    save_fixtures(fx2)

# ================= SB-06 =================
with rec.case("SB-06", "capabilities 探测/系统项目降级/只读 Key 权限", "P1", "SB") as c:
    st, caps = RAW.get("/e2b/ext/capabilities", headers=hdr(FKEY))
    c.eq("capabilities 200", 200, st)
    c.eq("sandbox available", True, caps.get("available") if isinstance(caps, dict) else None)
    c.eq("backend local", "local", caps.get("backend") if isinstance(caps, dict) else None)
    c.eq("terminal 开启", True, caps.get("terminal") if isinstance(caps, dict) else None)
    c.ok("images 含 host", "host" in (caps.get("images") or []), str(caps.get("images")))
    c.eq("timeout_max_s=1800", 1800, caps.get("timeout_max_s") if isinstance(caps, dict) else None)
    c.obs("能力可用性", "当前实例沙盒可用（available=true）；SB-02 已用前端超时上限 1800 验证能力透传")
    # 只读 Key 写操作被拒
    ro_name = "bcli-sb-ro-%d" % TS
    stc, bodyc = RAW.post("/e2b/sandboxes", {"templateID": "host", "timeout": 60, "metadata": {"name": ro_name}}, headers=hdr(RKEY))
    c.eq("只读 Key 创建沙盒被拒(403)", 403, stc, str(bodyc)[:300])
    c.ok("只读 Key 未创建沙盒", not any(ro_name in json.dumps(x) for x in sb_list()[1]))
    main_name = (load_fixtures().get("sandbox") or {}).get("name") or ""
    stl, lst = sb_list()
    main_id = next((x.get("sandboxID") for x in lst if main_name and main_name in json.dumps(x)), None)
    if main_id:
        stp, bodyp = RAW.post("/e2b/sandboxes/%s/pause" % main_id, headers=hdr(RKEY))
        c.eq("只读 Key 暂停沙盒被拒", True, stp in (401, 403), "status=%s body=%s" % (stp, str(bodyp)[:200]))
        std, bodyd = RAW.delete("/e2b/sandboxes/%s" % main_id, headers=hdr(RKEY))
        c.eq("只读 Key 删除沙盒被拒", True, std in (401, 403), "status=%s body=%s" % (std, str(bodyd)[:200]))
    else:
        c.obs("主测试沙盒 ID 解析", "未能从列表解析主沙盒 ID，跳过只读暂停/删除探测")
    # 只读 Key 仍可读列表
    stg, bodyg = RAW.get("/e2b/v2/sandboxes", headers=hdr(RKEY))
    c.eq("只读 Key 可读取列表", 200, stg)
    # 系统项目降级提示
    ok = switch_project(b, "sb-admin")
    c.ok("切换到系统项目 sb-admin", ok)
    b.goto("/console/sandboxes", wait_ms=1000)
    time.sleep(0.8)
    txt = body_text(b)
    c.contains("系统项目展示不支持云沙盒提示", "系统项目不支持云沙盒", txt)
    c.contains("系统项目提示切换普通项目", "请切换到普通项目使用", txt)
    c.ok("系统项目不展示新建沙盒按钮", not b.eval_value("(() => { const bs=[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}); return bs.some(x=>(x.innerText||'').includes('新建沙盒')); })()"))
    c.shot("admin-project")
    switch_project(b, P1)

# ================= SB-07 =================
with rec.case("SB-07", "375px 视口沙盒列表与抽屉不横向溢出", "P2", "SB") as c:
    prepare(b, "/console/sandboxes", P1)
    b.set_viewport(375, 800)
    b.goto("/console/sandboxes", wait_ms=1000)
    wait_rows(12)
    c.ok("375px 列表无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (
        b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    c.shot("375-list")
    name = (load_fixtures().get("sandbox") or {}).get("name") or "bcli-sandbox"
    ok = row_click(b, name, "打开")
    time.sleep(0.8)
    c.ok("375px 可打开沙盒抽屉", ok and dialog_open(b))
    c.ok("375px 抽屉打开后无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (
        b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    drect = b.eval_value("(() => { const d=%s; if(!d) return null; const r=d.getBoundingClientRect(); return {w:r.width,h:r.height,l:r.left,r:r.right}; })()" % DIALOG_JS)
    c.ok("抽屉宽度不超出视口", isinstance(drect, dict) and drect["w"] <= 375 and drect["l"] >= -1 and drect["r"] <= 376, str(drect))
    c.shot("375-drawer")
    b.press("Escape")
    time.sleep(0.5)
    if dialog_open(b):
        b.click_button("Close")
    c.ok("关闭抽屉", not dialog_open(b))
    b.set_viewport(1280, 800)
