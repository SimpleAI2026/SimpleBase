#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, wait_until
from common import mark_tours_done, tour_reset, login_ui, switch_project, goto_console, setup, logout_ui, open_change_password, submit_change_password, open_account_menu, close_account_menu

def dialog_open(b):
    return bool(b.eval_value("(() => { const d=[...document.querySelectorAll('[role=dialog],[role=alertdialog]')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); return Boolean(d); })()"))

rec = Recorder()
b = rec.browser
api = rec.api
fx = load_fixtures()
api.token = fx["admin_token"]
if api.get("/v1/auth/me")[0] != 200:
    api.login(fx["admin_user"], fx["admin_pass"])
P1, P2, P3 = "bclie2e1", "bclie2e2", "bclie2e3"

# Start from a clean known logged-in state if possible
b.goto("/console/agents")
if "登录 SimpleBase" in b.read():
    login_ui(b)
setup(b)
b.reload(); time.sleep(0.8)

with rec.case("G-01", "未登录访问首页渲染与入口", "P0", "G") as c:
    b.eval_value("localStorage.clear()")
    b.goto("/", wait_ms=900)
    txt = b.read()
    c.contains("首页标题", "为 SaaS 构建的 AI 工作台", txt)
    c.contains("进入工作台入口", "进入工作台", txt)
    c.contains("查看上线指南入口", "查看上线指南", txt)
    c.contains("语言选择器", "界面语言", b.snap())
    c.contains("使用文档链接", "使用文档", txt)
    c.contains("GitHub 链接", "GitHub", txt)
    c.shot("home")
    c.ok("无页面 JS 错误", b.errors() == "")

with rec.case("G-02", "未登录访问控制台出现登录界面", "P0", "G") as c:
    b.eval_value("localStorage.clear()")
    b.goto("/console/databases", wait_ms=900)
    snap = b.snap()
    c.contains("登录弹窗标题", "登录 SimpleBase", snap)
    c.contains("用户名输入", 'textbox "用户名"', snap)
    c.contains("密码输入", 'textbox "密码"', snap)
    c.ok("空表单登录按钮禁用", bool(re.search(r'button "登录" \[disabled', snap)))
    c.shot("login-modal")

with rec.case("G-03", "错误密码登录被拒", "P0", "G") as c:
    b.fill_label("用户名", "simplebase2026")
    b.fill_label("密码", "wrong-password-bcli")
    b.click_button("登录")
    time.sleep(1.3)
    txt = b.read()
    still = "登录 SimpleBase" in txt or "用户名" in b.snap()
    c.ok("仍停留登录态", still)
    c.ok("未写入访问令牌", not b.eval_value("Boolean(localStorage.getItem('sb_access_token'))"))
    c.ok("出现错误提示或保持登录表单", any(k in txt for k in ["错误", "失败", "invalid", "Invalid", "登录"]))

with rec.case("G-04", "正确口令登录并进入控制台", "P0", "G") as c:
    txt = b.read()
    if "登录 SimpleBase" not in txt:
        b.goto("/console/agents", wait_ms=800)
    b.fill_label("用户名", "simplebase2026")
    b.fill_label("密码", "simplebase2026")
    b.click_button("登录")
    time.sleep(1.8)
    txt = b.read()
    c.ok("登录后离开登录界面", "登录 SimpleBase" not in txt)
    c.ok("写入 access token", bool(b.eval_value("Boolean(localStorage.getItem('sb_access_token'))")))
    c.contains("进入控制台页面", "云助手", txt)
    c.ok("URL 位于控制台", "/console" in b.url())
    # observation about forced password change
    if "修改密码" in txt or "新密码" in txt or "当前密码" in txt:
        c.obs("首次登录强制改密", "出现强制改密弹窗；按确认方案改用 SimpleBase@2026 后继续")
    else:
        c.obs("首次登录未触发强制改密", "simplebase2026/simplebase2026 直接登录成功；保持该口令继续测试")
    # close tour if present
    if "关闭引导" in b.snap():
        c.obs("登录后自动出现控制台引导", "首次进入控制台显示 driver.js 引导（G-21 专门验证）")
        b.press("Escape")
    time.sleep(0.4)
    setup(b)
    c.shot("console-home")

with rec.case("G-05", "登录态刷新与深链保持", "P1", "G") as c:
    b.goto("/console/key-value", wait_ms=900)
    b.reload(wait_ms=1000)
    c.contains("刷新后仍在 Key-Value 页面", "Key-Value", b.read())
    c.ok("刷新后登录态保持", bool(b.eval_value("Boolean(localStorage.getItem('sb_access_token'))")))
    b.goto("/console/databases", wait_ms=900)
    c.contains("直接深链访问数据管理", "数据管理", b.read())

with rec.case("G-06", "失效会话触发统一重新登录", "P1", "G") as c:
    b.eval_value("localStorage.setItem('sb_access_token','invalid.token.value'); localStorage.setItem('sb_refresh_token','invalid.refresh.value'); 'ok'")
    b.goto("/console/databases", wait_ms=1200)
    txt = b.read()
    c.ok("出现登录界面", "登录 SimpleBase" in txt or 'textbox "用户名"' in b.snap())
    c.shot("re-login-required")
    # re-login for subsequent tests
    ok = login_ui(b)
    time.sleep(1.0)
    setup(b)
    c.ok("重新登录成功", ok and "登录 SimpleBase" not in b.read())

NAV = [
    ("云助手", "/console/agents"),
    ("运行监控", "/console/agent-runs"),
    ("监控大盘", "/console/dashboard"),
    ("数据管理", "/console/databases"),
    ("数据浏览", "/console/data"),
    ("Key-Value", "/console/key-value"),
    ("对象存储", "/console/s3"),
    ("云函数", "/console/gofunctions"),
    ("触发器", "/console/function-triggers"),
    ("定时任务", "/console/cron-jobs"),
    ("云沙盒", "/console/sandboxes"),
    ("API 预览", "/console/api-preview"),
    ("日志管理", "/console/logs"),
    ("用户管理", "/console/users"),
]

with rec.case("G-07", "侧栏 14 项菜单、路由与高亮", "P0", "G") as c:
    setup(b)
    b.goto("/console/agents", wait_ms=900)
    snap = b.snap()
    found = 0
    for label, path in NAV:
        if ('link "%s"' % label) in snap:
            found += 1
        else:
            c.fail("菜单项存在:" + label, "snapshot missing")
    c.eq("侧栏菜单项数量", 14, found)
    for label, path in NAV:
        b.snap()
        r = b.ref(r'^\s*- link "' + re.escape(label) + r'"')
        if not r:
            c.fail("点击导航:" + label, "ref not found")
            continue
        b.click_ref(r)
        time.sleep(0.85)
        url = b.url().strip()
        c.ok("导航到:" + label, path in url, "url=" + url)
    c.shot("nav-last-page")

with rec.case("G-08", "侧栏折叠与展开", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=900)
    js_width = "(() => { const a=document.querySelector('[data-slot=\"sidebar\"]') || document.querySelector('aside'); if(!a) return -1; const r=a.getBoundingClientRect(); return Math.round(r.width); })()"
    w0 = b.eval_value(js_width)
    b.snap()
    rs = b.refs(r'button "Toggle Sidebar"')
    clicked = False
    if rs:
        clicked = b.click_ref(rs[0])[0]
    time.sleep(0.6)
    w1 = b.eval_value(js_width)
    c.ok("折叠按钮可点击", clicked)
    c.ok("折叠后宽度变小", isinstance(w0, (int, float)) and isinstance(w1, (int, float)) and w1 < w0, "w0=%s w1=%s" % (w0, w1))
    b.snap()
    rs = b.refs(r'button "Toggle Sidebar"')
    if rs:
        b.click_ref(rs[0])
    time.sleep(0.6)
    w2 = b.eval_value(js_width)
    c.ok("展开后宽度恢复", isinstance(w2, (int, float)) and isinstance(w0, (int, float)) and w2 >= w0 - 2, "w0=%s w2=%s" % (w0, w2))
    c.shot("sidebar-expanded")

with rec.case("G-09", "项目切换器展开、搜索与切换", "P0", "G") as c:
    b.goto("/console/agents", wait_ms=900)
    setup(b)
    b.snap()
    r = b.ref(r'button "切换项目')
    c.ok("切换器可展开", bool(r) and b.click_ref(r)[0])
    time.sleep(0.4)
    snap = b.snap()
    c.contains("列表包含测试项目1", "bclie2e1", snap)
    c.contains("列表包含测试项目2", "bclie2e2", snap)
    c.contains("列表包含测试项目3", "bclie2e3", snap)
    ok_fill, _, _ = b.run(["find", "role", "textbox", "fill", "bclie2e1", "--name", "搜索项目名称或 ID"])
    if isinstance(ok_fill, tuple): ok_fill = ok_fill[0]
    time.sleep(0.7)
    snap2 = b.snap()
    c.contains("搜索保留目标任务", "bclie2e1", snap2)
    c.ok("搜索结果过滤掉其他项目", "bclie2e2" not in snap2 and "bclie2e3" not in snap2, snap2[-500:])
    # click option
    opt = None
    for line in snap2.splitlines():
        if "option" in line and "bclie2e1" in line:
            m = re.search(r"\[ref=(e\d+)\]", line)
            if m:
                opt = "@" + m.group(1)
    c.ok("点击项目选项", bool(opt) and b.click_ref(opt)[0])
    time.sleep(0.9)
    cur = b.eval_value("localStorage.getItem('sb_project_id')")
    c.eq("当前项目切换为 bclie2e1", "bclie2e1", cur)
    c.contains("切换器显示新项目", "BCLI E2E 主项目", b.snap())

G10_TS = int(time.time()) % 10000
G10_PID = "bcli%04d" % G10_TS
G10_NAME = "BCLI UI 项目%d" % G10_TS
with rec.case("G-10", "新建项目弹窗校验与创建", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=800)
    b.snap(); b.click_ref(b.ref(r'button "切换项目'))
    time.sleep(0.35)
    b.click_button("新建项目")
    time.sleep(0.5)
    snap = b.snap()
    c.contains("新建项目弹窗", "新建项目", snap)
    c.contains("项目名称字段", "项目名称", snap)
    c.contains("项目 ID 字段", "项目 ID", snap)
    c.ok("空表单确定按钮禁用", bool(re.search(r'button "确定" \[disabled', snap)))
    b.click_button("取消")
    time.sleep(0.3)
    c.ok("取消关闭弹窗", "新建项目" not in b.snap())
    # open again and create
    b.snap(); b.click_ref(b.ref(r'button "切换项目'))
    time.sleep(0.3)
    b.click_button("新建项目")
    if not wait_until(lambda: dialog_open(b), timeout=2.0, interval=0.15):
        b.snap(); rp = b.ref(r'button "切换项目')
        if rp:
            b.click_ref(rp); time.sleep(0.4)
        b.click_button("新建项目")
        wait_until(lambda: dialog_open(b), timeout=2.0, interval=0.15)
    time.sleep(0.3)
    b.fill_label("项目名称", G10_NAME)
    b.fill_label("项目 ID", G10_PID)
    time.sleep(0.3)
    # engine combobox default duckdb
    b.snap()
    r = b.ref(r'button "确定"')
    c.ok("填写后确定按钮可用", bool(r) and "disabled" not in [l for l in b.last_snap.splitlines() if r and r[1:] in l][0])
    if r:
        b.click_ref(r)
    time.sleep(1.2)
    st, body = api.get("/v1/projects")
    ids = [p.get("id") for p in (body.get("projects") or [])] if isinstance(body, dict) else []
    c.ok("项目 %s 已创建" % G10_PID, G10_PID in ids, "ids=%s" % ids)
    c.shot("project-created")

with rec.case("G-11", "普通用户个人项目配额展示", "P2", "G") as c:
    b.goto("/console/agents", wait_ms=800); setup(b)
    # login as normal user bcli_user to exercise quota (superadmin does not apply quota)
    b.snap(); r = b.ref(r'button "账号菜单"')
    if r:
        b.click_ref(r); time.sleep(0.3)
        b.click_button("退出登录"); time.sleep(1.0)
    b.fill_label("用户名", "bcli_user"); b.fill_label("密码", "BcliUser!2026"); b.click_button("登录"); time.sleep(1.5)
    setup(b)
    ok_user = "登录 SimpleBase" not in b.read()
    c.ok("普通用户登录成功", ok_user)
    b.goto("/console/agents", wait_ms=900)
    b.snap(); r = b.ref(r'button "切换项目')
    if r: b.click_ref(r)
    time.sleep(0.5)
    quota = b.eval_value("document.querySelector('[data-project-quota]')?.innerText || ''")
    snap = b.snap()
    c.ok("显示个人项目配额信息", bool(quota) and "/2" in str(quota), "quota=%r snap=%s" % (quota, snap[-400:]))
    c.contains("列表包含个人空间 myspace", "myspace", snap)
    b.press("Escape"); time.sleep(0.2)
    c.shot("user-quota")
    # restore admin login
    b.snap(); r = b.ref(r'button "账号菜单"')
    if r:
        b.click_ref(r); time.sleep(0.3)
        b.click_button("退出登录"); time.sleep(1.0)
    b.fill_label("用户名", "simplebase2026"); b.fill_label("密码", "simplebase2026"); b.click_button("登录"); time.sleep(1.5)
    setup(b)
    c.ok("恢复管理员登录", "登录 SimpleBase" not in b.read())

with rec.case("G-12", "顶栏入口与顺序约定", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=900)
    setup(b)
    info = b.eval_value("""(() => {
      const out = {};
      const docs = [...document.querySelectorAll('a,button')].find(e => (e.innerText||'').trim() === '使用文档');
      const sw = [...document.querySelectorAll('button')].find(e => (e.getAttribute('aria-label')||'').includes('切换项目'));
      const st = [...document.querySelectorAll('button')].find(e => (e.getAttribute('aria-label')||e.getAttribute('title')||'') === '设置');
      const refresh = [...document.querySelectorAll('button')].some(e => (e.innerText||'').trim() === '刷新页面');
      out.docs = docs ? docs.getBoundingClientRect().left : -1;
      out.sw = sw ? sw.getBoundingClientRect().left : -1;
      out.set = st ? st.getBoundingClientRect().left : -1;
      out.refresh = refresh;
      return JSON.stringify(out);
    })()""")
    try: info = json.loads(info) if isinstance(info, str) else info
    except Exception: info = {}
    c.ok("使用文档入口存在", isinstance(info, dict) and info.get("docs", -1) >= 0, str(info))
    c.ok("项目切换器存在", isinstance(info, dict) and info.get("sw", -1) >= 0, str(info))
    c.ok("设置入口存在", isinstance(info, dict) and info.get("set", -1) >= 0, str(info))
    c.ok("顺序为 使用文档 → 项目切换器 → 设置", isinstance(info, dict) and info.get("docs", 9999) < info.get("sw", -1) < info.get("set", -1), str(info))
    c.ok("无顶栏刷新页面按钮", isinstance(info, dict) and info.get("refresh") is False, str(info))

with rec.case("G-13", "深浅主题切换与持久化", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=800)
    setup(b)
    before = b.snap()
    r = b.ref(r'button "切换为深色主题"')
    c.ok("存在切换深色主题按钮", bool(r))
    if r: b.click_ref(r)
    time.sleep(0.5)
    dark1 = b.eval_value("document.documentElement.classList.contains('dark') || document.documentElement.getAttribute('data-theme')==='dark'")
    c.ok("切换后进入深色主题", bool(dark1))
    b.reload(wait_ms=800)
    dark2 = b.eval_value("document.documentElement.classList.contains('dark') || document.documentElement.getAttribute('data-theme')==='dark'")
    c.ok("刷新后深色主题保持", bool(dark2))
    b.snap()
    r = b.ref(r'button "切换为浅色主题"')
    if r: b.click_ref(r)
    time.sleep(0.4)
    light = not bool(b.eval_value("document.documentElement.classList.contains('dark') || document.documentElement.getAttribute('data-theme')==='dark'"))
    c.ok("切回浅色主题", light)

with rec.case("G-14", "中英语言切换与持久化", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=800)
    setup(b)
    def switch_locale(target_words):
        b.snap()
        r = b.ref(r'combobox "(界面语言|Interface language|Language)"')
        if not r:
            return False
        b.click_ref(r); time.sleep(0.4)
        snap = b.snap()
        for line in snap.splitlines():
            if "option" in line and any(w.lower() in line.lower() for w in target_words):
                m = re.search(r"ref=(e\d+)\]", line)
                if m:
                    return b.click_ref("@" + m.group(1))[0]
        return False
    ok_en = switch_locale(["English"])
    time.sleep(0.7)
    txt_en = b.read()
    c.ok("切换到英文", ok_en, "read=" + txt_en[:200])
    c.contains("英文导航出现", "Dashboard", txt_en)
    c.eq("html lang 为英文", "en", b.eval_value("document.documentElement.lang"))
    b.reload(wait_ms=800)
    c.contains("刷新后英文保持", "Dashboard", b.read())
    ok_zh = switch_locale(["简体中文", "中文", "zh-CN"])
    time.sleep(0.7)
    txt_zh = b.read()
    c.ok("切回中文", ok_zh and "监控大盘" in txt_zh, "ok=%s read=%s" % (ok_zh, txt_zh[:200]))
    c.eq("html lang 为中文", "zh-CN", b.eval_value("document.documentElement.lang"))
    c.shot("locale-zh-restored")

with rec.case("G-15", "设置弹窗三页签", "P1", "G") as c:
    goto_console(b, "agents?settings=1", wait_ms=900)
    snap = b.snap()
    c.contains("设置弹窗标题", 'heading "设置"', snap)
    for tab in ["连接", "存储", "备份"]:
        c.contains("页签存在:" + tab, 'tab "%s"' % tab, snap)
    c.ok("默认选中连接页签", 'tab "连接" [selected' in snap or 'tab "连接"' in snap)
    c.shot("settings-connection")

with rec.case("G-16", "设置-连接页签与受限 Key 签发", "P1", "G") as c:
    if 'heading "设置"' not in b.snap():
        goto_console(b, "agents?settings=1", wait_ms=800)
    snap = b.snap()
    c.contains("显示当前项目 ID", 'textbox "当前项目 ID"', snap)
    c.contains("API Key 字段", 'textbox "API Key"', snap)
    c.contains("受限 Key 表单", "签发受限 Key", snap)
    r = b.ref(r'button "签发受限 Key"')
    issued = bool(r) and b.click_ref(r)[0]
    time.sleep(1.0)
    snap2 = b.snap()
    # secret field appears / toast
    read2 = b.read()
    c.ok("触发签发受限 Key", issued, snap2[-600:])
    c.ok("签发有结果反馈", any(k in snap2 + read2 for k in ["sb_live_", "已签发", "复制", "受限"]), snap2[-500:])
    c.shot("settings-scoped-key")
    # reset
    rr = b.ref(r'button "重置"')
    if rr: b.click_ref(rr)
    time.sleep(0.5)
    c.ok("重置按钮可点击无异常", b.errors() == "", b.errors())

with rec.case("G-17", "设置-存储页签展示与只读锁定", "P2", "G") as c:
    goto_console(b, "agents?settings=1", wait_ms=900)
    b.click_tab("存储"); time.sleep(0.4)
    snap = b.snap()
    c.contains("数据库存储下拉", 'combobox "数据库存储"', snap)
    c.contains("文件存储下拉", 'combobox "文件存储"', snap)
    c.contains("数据目录字段", 'textbox "数据目录"', snap)
    c.contains("缓存目录字段", 'textbox "缓存目录"', snap)
    c.contains("对象存储位置", 'textbox "对象存储位置"', snap)
    c.ok("保存按钮禁用（无改动）", bool(re.search(r'button "保存" \[disabled', snap)))
    b.press("Escape")

with rec.case("G-18", "设置-备份页签：备份/列表/下载/恢复/删除", "P1", "G") as c:
    goto_console(b, "agents?settings=1", wait_ms=900)
    b.click_tab("备份"); time.sleep(0.6)
    snap = b.snap()
    txt = b.read()
    c.contains("备份页签包含立即备份", "立即备份", snap)
    c.contains("备份表头", "创建时间", snap)
    retry = "重试" in snap or "重试" in txt
    notfound = "Not Found" in snap or "Not Found" in txt or "not_found" in txt
    if notfound or retry:
        c.block("备份列表加载", "当前配置 backup.enabled=false，GET /v1/projects/:id/backups 返回 404；UI 呈现 Not Found/重试 错误态（环境限制 + 降级文案体验问题）")
        c.obs("备份禁用时 UI 降级", "配置关闭时 API 404，界面直接显示 Not Found + 重试，而非『备份未启用』说明")
    else:
        c.log("备份列表加载正常")
        r = b.ref(r'button "立即备份"')
        if r:
            b.click_ref(r); time.sleep(1.5)
            snap2 = b.snap(); txt2 = b.read()
            c.ok("立即备份有成功反馈或出现记录行", any(k in snap2 + txt2 for k in ["备份", "成功"]) and "Not Found" not in snap2, (snap2 + txt2)[-600:])
        else:
            c.fail("点击立即备份", "button not found")
    c.shot("settings-backup")
    b.press("Escape")

with rec.case("G-19", "账号菜单展开与菜单项", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=800); setup(b)
    b.snap(); r = b.ref(r'button "账号菜单"')
    c.ok("账号菜单按钮存在", bool(r) and b.click_ref(r)[0])
    time.sleep(0.4)
    snap = b.snap()
    txt = b.read()
    c.contains("显示用户名", "simplebase2026", txt + snap)
    c.contains("显示角色", "超管", txt + snap)
    c.contains("修改密码入口", 'button "修改密码"', snap)
    c.contains("重放引导入口", 'button "重新查看引导"', snap)
    c.contains("页面引导开关", 'switch "显示页面引导"', snap)
    c.contains("退出登录入口", 'button "退出登录"', snap)
    # close popover by clicking account menu button if still open
    b.snap()
    line = [l for l in b.last_snap.splitlines() if 'button "账号菜单"' in l]
    if line and 'expanded=true' in line[0]:
        m = re.search(r"ref=(e\d+)\]", line[0])
        if m: b.click_ref("@" + m.group(1))
    time.sleep(0.3)

with rec.case("G-20", "修改密码流程（测试用户）", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=800); setup(b)
    c.ok("管理员退出登录", logout_ui(b))
    # login bcli_pw (try both passwords in case previous run changed it)
    logged = False
    for pw in ["BcliUser!2026", "BcliPw!2026"]:
        b.fill_label("用户名", "bcli_pw"); b.fill_label("密码", pw); b.click_button("登录"); time.sleep(1.5)
        if "登录 SimpleBase" not in b.read():
            logged = True
            c.obs("测试用户当前口令", pw)
            break
    setup(b)
    c.ok("测试用户登录成功", logged)
    c.ok("打开改密弹窗", open_change_password(b))
    snap = b.snap()
    c.contains("改密弹窗字段", "当前密码", snap)
    c.contains("新密码字段", "新密码", snap)
    c.contains("确认新密码字段", "确认新密码", snap)
    # 1) wrong current password
    txt = submit_change_password(b, "wrong-pass", "BcliPw!2026", "BcliPw!2026")
    c.ok("错误当前密码有错误反馈", any(k in txt for k in ["old password incorrect", "登录失败", "错误", "当前密码"]), txt[-400:])
    kicked = "登录状态已过期" in txt or "登录 SimpleBase" in txt
    if kicked:
        c.fail("错误当前密码不应导致整站登出", "提交错误当前密码后返回 401，被全局拦截为『登录状态已过期』并弹出登录框（old password incorrect）")
        c.shot("wrong-old-password-kicked")
        b.fill_label("用户名", "bcli_pw"); b.fill_label("密码", "BcliUser!2026"); b.click_button("登录"); time.sleep(1.5)
        setup(b)
    else:
        c.ok("错误当前密码后仍保持登录态", bool(b.eval_value("Boolean(localStorage.getItem('sb_access_token'))")) and dialog_open(b), "token=%s dialog=%s" % (b.eval_value("Boolean(localStorage.getItem('sb_access_token'))"), dialog_open(b)))
        c.ok("错误当前密码后停留在改密弹窗", "当前密码" in b.snap() or "当前密码" in txt, (b.snap()[-300:] if b.last_snap else txt[-300:]))
        c.log("错误当前密码保持在改密上下文")
    # 2) mismatch confirmation
    c.ok("重新打开改密弹窗", open_change_password(b))
    txt = submit_change_password(b, "BcliUser!2026", "BcliPw!2026", "Different!2026")
    in_modal = "当前密码" in b.snap() or "当前密码" in txt
    mismatch_blocked = in_modal and ("不一致" in txt or "match" in txt.lower() or "确认修改" in b.snap())
    c.ok("两次新密码不一致被拦截", mismatch_blocked, txt[-400:])
    if not in_modal:
        open_change_password(b)
        submit_change_password(b, "BcliUser!2026", "BcliPw!2026", "Different!2026")
        in_modal = "当前密码" in b.snap()
    c.ok("不一致后仍停留改密弹窗", in_modal, b.snap()[-400:])
    # 3) success change to BcliPw!2026
    txt = submit_change_password(b, "BcliUser!2026", "BcliPw!2026", "BcliPw!2026")
    changed = "修改密码" not in txt or "成功" in txt
    c.ok("正确改密成功提示或弹窗关闭", changed, txt[-400:])
    a = Api(); ok_new, _ = a.login("bcli_pw", "BcliPw!2026")
    c.ok("API 验证新密码可登录", ok_new)
    c.shot("password-changed")
    # logout and UI login with new password
    logout_ui(b)
    b.fill_label("用户名", "bcli_pw"); b.fill_label("密码", "BcliPw!2026"); b.click_button("登录"); time.sleep(1.5)
    c.ok("新密码 UI 登录成功", "登录 SimpleBase" not in b.read())
    setup(b)
    # 4) change back to BcliUser!2026 for fixture consistency
    if open_change_password(b):
        submit_change_password(b, "BcliPw!2026", "BcliUser!2026", "BcliUser!2026")
        a2 = Api(); ok_back, _ = a2.login("bcli_pw", "BcliUser!2026")
        c.ok("改回原测试口令成功", ok_back)
    logout_ui(b)
    b.fill_label("用户名", "simplebase2026"); b.fill_label("密码", "simplebase2026"); b.click_button("登录"); time.sleep(1.5)
    setup(b)
    c.ok("恢复管理员登录用于后续用例", "登录 SimpleBase" not in b.read())

with rec.case("G-21", "控制台首次引导显示/关闭/已读持久", "P1", "G") as c:
    b.goto("/console/agents", wait_ms=800); setup(b)
    b.eval_value("localStorage.removeItem('sb_tour_v1'); 'ok'")
    b.reload(wait_ms=1000)
    snap = b.snap()
    has_tour = "下一步" in snap or "关闭引导" in snap
    c.ok("清除已读后重新出现引导", has_tour, snap[-400:])
    if has_tour:
        rr = b.ref(r'button "下一步"')
        if rr: b.click_ref(rr); time.sleep(0.35)
        c.ok("点击下一步后引导仍在", "下一步" in b.snap() or "完成" in b.snap())
        b.press("Escape"); time.sleep(0.4)
        c.ok("Esc 关闭引导", "下一步" not in b.snap() and "关闭引导" not in b.snap())
        ls = b.eval_value("localStorage.getItem('sb_tour_v1') || ''")
        c.ok("已读状态写入 localStorage", "console" in str(ls), str(ls))
        b.reload(wait_ms=800)
        c.ok("刷新后不再出现控制台引导", "下一步" not in b.snap())
    c.shot("console-tour")
    setup(b); b.reload(wait_ms=600)

with rec.case("G-22", "页面级引导与账号菜单重放", "P2", "G") as c:
    b.goto("/console/agents", wait_ms=800); setup(b)
    # run page tour reset: console seen, pages empty, autoPage true
    b.eval_value("localStorage.setItem('sb_tour_v1', JSON.stringify({console:{version:999,seenAt:1,mode:'completed'},pages:{},autoPage:true})); 'ok'")
    b.goto("/console/gofunctions", wait_ms=1100)
    snap = b.snap()
    appeared = "下一步" in snap or "关闭引导" in snap
    c.ok("进入云函数页自动出现页面引导", appeared, snap[-400:])
    if appeared:
        b.press("Escape"); time.sleep(0.4)
        ls = b.eval_value("localStorage.getItem('sb_tour_v1') || ''")
        c.ok("页面引导已读写入 localStorage", "gofunctions" in str(ls), str(ls))
    # replay from account menu
    setup(b)
    b.eval_value("localStorage.setItem('sb_tour_v1', JSON.stringify({console:{version:999,seenAt:1,mode:'completed'},pages:{},autoPage:false})); 'ok'")
    b.goto("/console/gofunctions", wait_ms=900)
    b.snap(); r = b.ref(r'button "重新查看引导"|button "本页引导"')
    if not r:
        b.snap(); am = b.ref(r'button "账号菜单"')
        if am: b.click_ref(am); time.sleep(0.3); r = b.ref(r'button "重新查看引导"')
    if r:
        b.click_ref(r); time.sleep(0.8)
        snap = b.snap()
        c.ok("重放引导出现", "下一步" in snap or "关闭引导" in snap, snap[-400:])
        b.press("Escape"); time.sleep(0.3)
    else:
        c.fail("找到重放引导入口", b.snap()[-400:])
    setup(b)

with rec.case("G-23", "旧路由兼容重定向", "P1", "G") as c:
    setup(b)
    routes = [
        ("/console", "/console/agents"),
        ("/databases", "/console/databases"),
        ("/key-value", "/console/key-value"),
        ("/s3", "/console/s3"),
        ("/gofunctions", "/console/gofunctions"),
        ("/cron-jobs", "/console/cron-jobs"),
        ("/sandboxes", "/console/sandboxes"),
        ("/agents", "/console/agents"),
        ("/logs", "/console/logs"),
        ("/users", "/console/users"),
        ("/models", "/console/agents?tab=models"),
        ("/approvals", "/console/agents?tab=approvals"),
        ("/traces", "/console/agents?tab=traces"),
        ("/sql", "/console/databases"),
        ("/data", "/console/data"),
        ("/llm", "/console/agents"),
        ("/runs", "/console/agent-runs"),
        ("/console/runs", "/console/agent-runs"),
        ("/settings?settings=models", "/console/agents?tab=models"),
    ]
    for src, target in routes:
        b.goto(src, wait_ms=700)
        time.sleep(0.3)
        u = b.url().strip()
        c.ok("重定向 %s" % src, target in u, "url=" + u)
        body_len = len(b.read().strip())
        c.ok("重定向 %s 页面正常渲染" % src, body_len > 20, "url=%s body_len=%s" % (u, body_len))
    # /settings opens the settings modal (query may be stripped after opening)
    b.goto("/settings", wait_ms=900)
    time.sleep(0.4)
    u = b.url().strip()
    modal = 'heading "设置"' in b.snap()
    c.ok("重定向 /settings 打开设置弹窗", "/console/agents" in u and modal, "url=%s modal=%s" % (u, modal))
    c.shot("redirect-last")

with rec.case("G-24", "前进后退与刷新历史行为", "P2", "G") as c:
    b.goto("/console/dashboard", wait_ms=800)
    b.goto("/console/databases", wait_ms=800)
    b.run(["back"]); time.sleep(0.7)
    c.ok("后退回到监控大盘", "/console/dashboard" in b.url(), b.url())
    b.run(["forward"]); time.sleep(0.7)
    c.ok("前进回到数据管理", "/console/databases" in b.url(), b.url())
    b.reload(wait_ms=900)
    c.ok("刷新后路由保持", "/console/databases" in b.url() and "数据管理" in b.read(), b.url())

with rec.case("G-25", "375px 核心控制台路由无横向溢出", "P1", "G") as c:
    setup(b)
    b.set_viewport(375, 812)
    routes = ["agents", "agent-runs", "dashboard", "databases", "data", "key-value", "s3", "gofunctions", "function-triggers", "cron-jobs", "sandboxes", "api-preview", "logs", "users"]
    for r in routes:
        b.goto("/console/" + r, wait_ms=900)
        info = b.eval_value("JSON.stringify({sw: document.documentElement.scrollWidth, iw: window.innerWidth, overflow: document.documentElement.scrollWidth > window.innerWidth + 1})")
        try: info = json.loads(info) if isinstance(info, str) else info
        except Exception: info = {}
        c.ok("375px 无横向溢出: " + r, isinstance(info, dict) and not info.get("overflow"), str(info))
    c.shot("mobile-375")
    b.set_viewport(1280, 800)

def _mobile_dialogs():
    return b.eval_value("[...document.querySelectorAll('[role=dialog],[role=alertdialog]')].filter(e => e.getBoundingClientRect().width > 0 && e.getBoundingClientRect().height > 0).length")

with rec.case("G-26", "375px 导航抽屉点击后关闭", "P2", "G") as c:
    b.set_viewport(375, 812)
    b.goto("/console/dashboard", wait_ms=900)
    setup(b)
    ok_open, _, err_open = b.click_button("打开导航")
    if not ok_open:
        b.snap()
        rs = b.refs(r'button "Toggle Sidebar"|button "打开导航"')
        if rs:
            ok_open = b.click_ref(rs[0])[0]
    c.ok("打开移动导航抽屉", ok_open and bool(wait_until(lambda: _mobile_dialogs() >= 1, timeout=4, interval=0.2)), err_open[:200])
    snap = b.snap(["-i", "-c", "--visible"])
    r = b.ref(r'link "数据管理"')
    c.ok("抽屉中可见导航链接", bool(r), snap[-500:])
    if r:
        b.click_ref(r); time.sleep(0.8)
        c.ok("点击菜单后导航生效", "/console/databases" in b.url(), b.url())
        closed = wait_until(lambda: _mobile_dialogs() == 0, timeout=4, interval=0.2)
        c.ok("点击菜单后抽屉自动关闭", bool(closed), "visible_dialogs=%s" % _mobile_dialogs())
        snap2 = b.snap(["-i", "-c", "--visible"])
        c.ok("关闭后导航链接不再可见", 'link "数据管理"' not in snap2, snap2[:400])
        # 再次打开抽屉并点击当前选中项，抽屉同样应关闭
        ok_reopen, _, _ = b.click_button("打开导航")
        if not ok_reopen:
            b.snap()
            rs = b.refs(r'button "Toggle Sidebar"|button "打开导航"')
            if rs:
                ok_reopen = b.click_ref(rs[0])[0]
        c.ok("再次打开移动导航抽屉", ok_reopen and bool(wait_until(lambda: _mobile_dialogs() >= 1, timeout=4, interval=0.2)))
        snap3 = b.snap(["-i", "-c", "--visible"])
        r2 = b.ref(r'link "数据管理"')
        if r2:
            b.click_ref(r2); time.sleep(0.7)
        c.ok("点击当前选中菜单后抽屉关闭", bool(wait_until(lambda: _mobile_dialogs() == 0, timeout=4, interval=0.2)), "visible_dialogs=%s" % _mobile_dialogs())
        c.ok("仍停留在数据管理路由", "/console/databases" in b.url(), b.url())
    c.shot("mobile-drawer")
    b.set_viewport(1280, 800)

with rec.case("G-27", "未知路由兜底表现", "P2", "G") as c:
    b.goto("/console/does-not-exist", wait_ms=900)
    txt = b.read()
    errs = b.errors()
    c.obs("未知路由渲染结果", "url=%s text=%s errors=%s" % (b.url(), txt[:200].replace("\n", " "), errs[:200]))
    c.ok("无未捕获页面错误", errs == "", errs)
    b.goto("/console/agents", wait_ms=800)

with rec.case("G-28", "未登录 API Key 通道入口存在", "P2", "G") as c:
    goto_console(b, "agents?settings=1", wait_ms=800)
    snap = b.snap()
    c.contains("设置中提供 API Key 输入", 'textbox "API Key"', snap)
    c.obs("API Key 通道", "仅验证设置中 API Key 输入与保存入口存在；未破坏当前会话")

print("GLOBAL DONE")
