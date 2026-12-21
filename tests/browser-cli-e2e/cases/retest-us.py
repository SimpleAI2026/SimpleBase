#!/usr/bin/env python3
import os, sys, re, time, json
from urllib.parse import urlparse
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
from common import switch_project, logout_ui, login_ui

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
P = b.base
ADMIN = fx["admin_user"]; ADMIN_PW = fx["admin_pass"]
US = fx["us"]
ADM_USER = US["admin_user"]; ADM_PW = US["admin_pw"]; ADM_PROJ = US["admin_project"]

def current_username():
    tok = b.eval_value("localStorage.getItem('sb_access_token')||''")
    if not tok:
        return None
    st, me = Api().get("/v1/auth/me", token=tok)
    return me.get("username") if st == 200 and isinstance(me, dict) else None

def do_logout():
    if dialog_open(b):
        b.press("Escape"); time.sleep(0.25)
    ok = logout_ui(b)
    time.sleep(0.5)
    return ok

def do_login(user, pw):
    txt = b.read()
    if "登录 SimpleBase" not in txt:
        b.goto("/console/agents", wait_ms=800)
        time.sleep(0.4)
    ok = login_ui(b, user, pw)
    time.sleep(1.6)
    try:
        b.wait_fn("document.readyState === 'complete'", 8000)
    except Exception:
        pass
    time.sleep(0.5)
    u = current_username()
    if u == user:
        setup(b)
    return u == user, u

def ensure_super(route="/console/users"):
    b.set_viewport(1280, 800)
    b.goto(route, wait_ms=1000)
    u = current_username()
    if u != ADMIN:
        if u:
            do_logout()
        do_login(ADMIN, ADMIN_PW)
    setup(b)
    if b.eval_value("localStorage.getItem('sb_project_id')||''") != P1:
        switch_project(b, P1)
    b.goto(route, wait_ms=1100)
    wait_until(lambda: "登录 SimpleBase" not in body_text(b), timeout=6, interval=0.3)
    return current_username()

def tabs_info():
    v = b.eval_json("[...document.querySelectorAll('[role=tab]')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    return v if isinstance(v, list) else []

def nav_has_users():
    return bool(b.eval_value("""[...document.querySelectorAll('nav a, a[href*="users"], nav button')].some(x => (x.innerText||'').includes('用户管理'))"""))

def platform_rows():
    v = b.eval_json(r"""[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\s+/g,' ').trim())""")
    return v if isinstance(v, list) else []

def wait_platform_rows(cond=None, timeout=12):
    wait_until(lambda: bool(platform_rows()), timeout=timeout, interval=0.3)
    def _good():
        rs = platform_rows()
        return cond(rs) if cond else bool(rs)
    wait_until(_good, timeout=timeout, interval=0.3)
    return platform_rows()

def click_expr(expr, wait=0.5):
    pt = b.eval_value("(() => { const el = (%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); if (r.width <= 0 || r.height <= 0) return null; const x = Math.min(Math.max(r.left + r.width/2, 1), window.innerWidth - 1); const y = Math.min(Math.max(r.top + r.height/2, 1), window.innerHeight - 1); window.scrollTo(0, document.documentElement.scrollTop); return {x:x, y:y}; })()" % expr)
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

def dialog_btn_state(label):
    return b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); return x ? x.disabled : null; })()" % json.dumps(label))

def dialog_click(label, wait=0.45):
    return click_expr("(() => { const d=" + DIALOG_JS + "; if (!d) return null; return [...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); })()" % json.dumps(label), wait)

def user_total():
    st, body = api.get("/v1/users?limit=100")
    return body.get("total") if st == 200 and isinstance(body, dict) else None

# ================= US-01 retest =================
with rec.case("US-01", "页签级权限：超管/项目管理员/普通用户与越权检查（重测）", "P0", "US") as c:
    ensure_super("/console/users")
    c.ok("超管侧栏可见用户管理", nav_has_users())
    b.click_tab("平台账号"); time.sleep(0.5)
    tabs = tabs_info()
    c.eq("超管可见三个页签", ["平台账号", "终端用户", "OAuth2 登录"], tabs)
    c.ok("超管可见新建用户按钮", bool(b.eval_value("[...document.querySelectorAll('button')].some(x=>(x.innerText||'').trim()==='新建用户')")))
    # 项目管理员
    if current_username():
        do_logout()
    ok, got = do_login(ADM_USER, ADM_PW)
    c.ok("管理员账号登录成功", ok and got == ADM_USER, "current=%s" % got)
    b.goto("/console/users", wait_ms=1000); time.sleep(0.5)
    if b.eval_value("localStorage.getItem('sb_project_id')||''") != ADM_PROJ:
        switch_project(b, ADM_PROJ)
    b.goto("/console/users", wait_ms=1100); time.sleep(0.6)
    c.eq("项目管理员访问 /console/users 不被重定向", "/console/users", urlparse(b.url()).path)
    c.ok("项目管理员侧栏可见用户管理", nav_has_users())
    tabs_adm = tabs_info()
    c.ok("项目管理员仅见终端用户/OAuth2 页签", tabs_adm == ["终端用户", "OAuth2 登录"], str(tabs_adm))
    c.ok("项目管理员无平台账号页签", "平台账号" not in body_text(b))
    c.ok("项目管理员无新建用户按钮", not bool(b.eval_value("[...document.querySelectorAll('button')].some(x=>(x.innerText||'').trim()==='新建用户')")))
    # 普通用户
    if current_username():
        do_logout()
    ok, got = do_login("bcli_user", "BcliUser!2026")
    c.ok("普通用户登录成功", ok and got == "bcli_user", "current=%s" % got)
    b.goto("/console/users", wait_ms=1100); time.sleep(0.7)
    tabs_user = tabs_info()
    c.ok("普通用户无平台账号页签", "平台账号" not in tabs_user, str(tabs_user))
    c.ok("普通用户无新建用户按钮", not bool(b.eval_value("[...document.querySelectorAll('button')].some(x=>(x.innerText||'').trim()==='新建用户')")))
    c.obs("普通用户入口可见性", "普通用户 bcli_user 为其个人项目 owner（canManageProject=true）：侧栏入口可见=%s，/console/users 路径=%s，页签=%s；仅见终端用户/OAuth2。与需求『普通用户无入口且直达被拒』表述有差异，供人工确认是否属项目 owner 设计" % (nav_has_users(), urlparse(b.url()).path, tabs_user))
    tok = b.eval_value("localStorage.getItem('sb_access_token')||''")
    c.ok("取得普通用户 token", bool(tok))
    au = Api()
    au.token = tok
    st1, b1 = au.get("/v1/users?limit=10")
    c.eq("普通用户调用平台用户列表被拒(403)", 403, st1)
    st2, b2 = au.post("/v1/users", {"username": "bcli_should_fail_retest", "password": "BcliFail!2026", "role": "user"})
    c.eq("普通用户创建用户被拒(403)", 403, st2)
    st3, b3 = au.get("/v1/projects/bclie2e1/end-users")
    c.ok("普通用户访问非本人项目终端用户被拒(403/404)", st3 in (403, 404) and not (isinstance(b3, dict) and b3.get("items")), "status=%s body=%s" % (st3, str(b3)[:220]))
    c.obs("非本人项目接口拒绝语义", "返回 HTTP %s（database_not_found，隐藏项目存在性）；已拒绝越权且无数据泄漏，但与显式 403 语义不同，供人工确认" % st3)
    ensure_super("/console/users")
    c.ok("恢复超管登录", current_username() == ADMIN)

# ================= US-06 retest =================
with rec.case("US-06", "新建用户表单校验：必填/非法用户名/重复/取消无脏数据（重测）", "P1", "US") as c:
    ensure_super("/console/users")
    b.click_tab("平台账号"); time.sleep(0.5)
    wait_platform_rows()
    total0 = user_total()
    c.ok("记录当前用户总数", isinstance(total0, int), str(total0))
    # 证据：上一轮非法用户名 bad name! 已被创建
    stb, bb = api.get("/v1/users?limit=100")
    bad_users = [u for u in (bb.get("users") or []) if u.get("username") == "bad name!"]
    c.ok("非法用户名字符校验（空格/感叹号应被拒绝）", not bad_users,
         ("已实际创建用户 %r (id=%s, role=%s, status=%s)，前端 canSubmit 仅校验非空、后端未校验用户名字符；属站点缺陷" % (
             bad_users[0]["username"], bad_users[0]["id"], bad_users[0]["role"], bad_users[0]["status"])) if bad_users else "未发现非法用户名用户")
    # 打开新建弹窗
    b.goto("/console/users", wait_ms=900); time.sleep(0.4)
    b.click_tab("平台账号"); time.sleep(0.4)
    b.click_button("新建用户"); time.sleep(0.6)
    c.ok("打开新建用户弹窗", dialog_open(b))
    c.eq("空表单按钮禁用", True, dialog_btn_state("创建"))
    # 短密码禁用
    b.fill_sel("#uf-username", "bcli_short_retest")
    c.ok("选择角色 普通用户", choose_option(b, "#uf-role", "普通用户", exact=True))
    b.fill_sel("#uf-password", "123")
    time.sleep(0.3)
    c.eq("密码不足 8 位时创建按钮禁用", True, dialog_btn_state("创建"))
    b.fill_sel("#uf-password", "BcliValid!2026")
    time.sleep(0.3)
    c.eq("补齐必填后创建按钮可用", False, dialog_btn_state("创建"))
    # 重复用户名
    b.fill_sel("#uf-username", "bcli_user")
    time.sleep(0.2)
    clear_toasts(b)
    dialog_click("创建")
    time.sleep(1.2)
    dup_txt = dialog_text(b)
    has_err = any(k in dup_txt.lower() for k in ["exist", "taken", "conflict", "already", "重复", "已存在", "失败", "错误"])
    c.ok("重复用户名被拒绝并显示错误", dialog_open(b) and has_err, dup_txt[:400])
    c.eq("重复用户名后无脏数据", total0, user_total())
    c.shot("duplicate")
    # 取消
    okc, _, _ = b.click_button("取消")
    time.sleep(0.5)
    if dialog_open(b):
        b.press("Escape"); time.sleep(0.3)
    c.ok("取消关闭弹窗", not dialog_open(b), "okc=%s" % okc)
    c.eq("取消后用户总数不变", total0, user_total())

# ================= US-07 retest =================
with rec.case("US-07", "终端用户与 OAuth2 面板加载/复制回调/保存设置（重测）", "P1", "US") as c:
    ensure_super("/console/users")
    ok_eu, _, _ = b.click_tab("终端用户")
    time.sleep(0.8)
    etxt = body_text(b)
    c.ok("切换到终端用户页签", ok_eu and "终端用户" in etxt)
    c.contains("终端用户面板说明", "当前项目的终端用户与 OAuth 身份关联", etxt)
    hs = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("终端用户表头四列", ["标识 / 显示名", "状态", "创建时间", "OAuth 身份"], hs if isinstance(hs, list) else hs)
    c.contains("终端用户空态", "当前项目暂无终端用户", body_text(b))
    c.obs("终端用户增删/解绑", "当前项目无终端用户记录，解除关联入口与弹窗无法在真实数据上验证（源码仅提供列表/解除关联，无新增编辑）")
    # OAuth2
    ok_o, _, _ = b.click_tab("OAuth2 登录")
    time.sleep(0.9)
    otxt = body_text(b)
    c.ok("切换到 OAuth2 页签", ok_o and "Provider 回调地址" in otxt, otxt[:200])
    c.contains("展示回调地址说明", "请将当前项目的完整回调 URL 登记到 provider 控制台", otxt)
    st_o, cfg = api.get("/v1/projects/%s/end-users/oauth2/providers" % P1)
    cb_expected = cfg.get("callback_url") if isinstance(cfg, dict) else ""
    cb_val = b.eval_value("(() => { const el=[...document.querySelectorAll('input[readonly]')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); return el ? el.value : null; })()")
    c.eq("回调地址输入框与后端一致", cb_expected, cb_val)
    clear_toasts(b)
    ok_cb = click_expr("([...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).find(x=>(x.innerText||'').trim()==='复制'))", 0.7)
    nt = toasts(b)
    c.ok("点击复制回调地址有反馈", ok_cb and any(("回调地址已复制" in t or "复制回调地址失败" in t) for t in nt), "toasts=" + str(nt))
    if any("复制回调地址失败" in t for t in nt):
        c.obs("剪贴板权限", "真实点击复制按钮触发 clipboard 失败提示：%s（headless 剪贴板权限限制）" % nt)
    else:
        c.ok("复制回调地址成功 toast", any("回调地址已复制" in t for t in nt), str(nt))
    c.contains("展示内置 Google provider", "Google", otxt)
    c.contains("展示 Client ID/Secret 字段", "Client ID", otxt)
    c.contains("展示回跳与注册设置", "回跳与注册设置", otxt)
    # 保存未修改的设置
    clear_toasts(b)
    ok_save = click_expr("([...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).filter(x=>(x.innerText||'').trim()==='保存').slice(-1)[0])", 0.8)
    got = wait_until(lambda: any("OAuth2 配置已保存" in t for t in toasts(b)), timeout=8, interval=0.3)
    c.ok("保存 OAuth2 设置成功 toast", bool(ok_save and got), str(toasts(b)))
    time.sleep(0.5)
    st_o2, cfg2 = api.get("/v1/projects/%s/end-users/oauth2/providers" % P1)
    c.ok("保存后配置未被破坏", st_o2 == 200 and cfg2.get("auto_signup") == cfg.get("auto_signup") and cfg2.get("return_origins") == cfg.get("return_origins"), str(cfg2)[:250])
    c.shot("oauth2")
    # 刷新后重新进入 OAuth2 页签可读
    b.reload(wait_ms=1200); time.sleep(0.8)
    b.click_tab("OAuth2 登录"); time.sleep(0.9)
    rtxt = body_text(b)
    rval = b.eval_value("(() => { const el=[...document.querySelectorAll('input[readonly]')].find(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0;}); return el ? el.value : null; })()")
    c.contains("刷新后 OAuth2 面板仍展示", "Provider 回调地址", rtxt)
    c.eq("刷新后回调地址仍与后端一致", cb_expected, rval)
    c.obs("OAuth2 provider 增删", "环境仅内置 Google 一个 provider，面板仅支持编辑/保存与开关，无新增/删除入口")
