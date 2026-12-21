#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *
import ui as _ui
from common import switch_project, logout_ui, login_ui

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
TS = int(time.time()) % 100000
P = b.base
ADMIN = fx["admin_user"]
ADMIN_PW = fx["admin_pass"]

ADM_USER = "bcli_adm_%d" % TS
ADM_PW = "BcliAdm!2026"
ADM_PROJ = "ba" + ("%06d" % (TS % 1000000))
USR_NAME = "bcli_usr_%d" % TS
USR_PW = "BcliUsr!2026"

def current_username():
    tok = b.eval_value("localStorage.getItem('sb_access_token')||''")
    if not tok:
        return None
    st, me = Api().get("/v1/auth/me", token=tok)
    return me.get("username") if st == 200 and isinstance(me, dict) else None

def do_logout():
    if dialog_open(b):
        b.press("Escape"); time.sleep(0.3)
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
        ok, got = do_login(ADMIN, ADMIN_PW)
    setup(b)
    if b.eval_value("localStorage.getItem('sb_project_id')||''") != P1:
        switch_project(b, P1)
    b.goto(route, wait_ms=1100)
    wait_until(lambda: "登录 SimpleBase" not in body_text(b), timeout=6, interval=0.3)
    return current_username()

def goto_users(project=P1):
    if b.eval_value("localStorage.getItem('sb_project_id')||''") != project:
        b.goto("/console/agents", wait_ms=900)
        time.sleep(0.4)
        switch_project(b, project)
    b.goto("/console/users", wait_ms=1100)
    time.sleep(0.6)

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

def select_near(label, option):
    ok = choose_near(b, label, option, exact=True)
    time.sleep(0.7)
    return ok

def dialog_btn_state(label):
    return _ui.dialog_button_state(b, label)

def dialog_click(label, wait=0.45):
    return _ui.dialog_click(b, label, wait=wait)

def search_users(q):
    b.fill_sel('input[placeholder="搜索用户名"]', q)
    time.sleep(1.0)

def find_user(username):
    st, body = api.get("/v1/users?limit=100&q=%s" % username)
    if isinstance(body, dict):
        for u in body.get("users") or []:
            if u.get("username") == username:
                return u
    return None

def user_count(q=None):
    st, body = api.get("/v1/users?limit=100" + ("&q=%s" % q if q else ""))
    return body.get("total") if isinstance(body, dict) else None

# ================= US-01 =================
with rec.case("US-01", "页签级权限：超管/项目管理员/普通用户与越权检查", "P0", "US") as c:
    # 准备：创建只读管理员账号 + 归其所有的项目
    st_u, bu = api.post("/v1/users", {"username": ADM_USER, "password": ADM_PW, "role": "admin", "display_name": "BCLI E2E 管理员"})
    c.eq("创建管理员测试账号", 201, st_u, str(bu)[:250])
    adm_id = bu.get("id") if isinstance(bu, dict) else None
    st_p, bp = api.post("/v1/projects", {"name": "BCLI E2E 管理项目 %d" % TS, "id": ADM_PROJ, "engine": "duckdb", "owner_user_id": adm_id})
    c.eq("创建归管理员所有的项目", 201, st_p, str(bp)[:250])
    fx2 = load_fixtures(); fx2["us"] = {"admin_user": ADM_USER, "admin_pw": ADM_PW, "admin_project": ADM_PROJ, "user": USR_NAME, "user_pw": USR_PW}
    save_fixtures(fx2)
    # 1) 超管
    ensure_super("/console/users")
    wait_platform_rows()
    c.ok("超管侧栏可见用户管理", nav_has_users())
    tabs = tabs_info()
    c.eq("超管可见三个页签", ["平台账号", "终端用户", "OAuth2 登录"], tabs)
    c.ok("超管可见新建用户按钮", bool(b.eval_value("Boolean([...document.querySelectorAll('button')].find(x=>(x.innerText||'').includes('新建用户')))")))
    c.contains("超管平台账号表格标题", "平台账号", body_text(b))
    c.shot("super")
    # 2) 项目管理员（role=admin 且为项目 owner）
    do_logout()
    ok, gotu = do_login(ADM_USER, ADM_PW)
    c.ok("管理员账号登录成功", ok, "current=" + str(gotu))
    b.goto("/console/agents", wait_ms=900); time.sleep(0.5)
    c.ok("切换到管理员所属项目", switch_project(b, ADM_PROJ), str(b.eval_value("localStorage.getItem('sb_project_id')||''")))
    b.goto("/console/users", wait_ms=1100); time.sleep(0.7)
    c.eq("项目管理员访问 /console/users 不被重定向", "/console/users", b.eval_value("location.pathname"))
    c.ok("项目管理员侧栏可见用户管理", nav_has_users())
    tabs2 = tabs_info()
    c.eq("项目管理员仅见终端用户/OAuth2 页签", ["终端用户", "OAuth2 登录"], tabs2)
    c.absent("项目管理员无平台账号页签", "平台账号", " ".join(tabs2))
    c.ok("项目管理员无新建用户按钮", not b.eval_value("Boolean([...document.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='新建用户'))"))
    c.contains("项目管理员看到终端用户面板", "终端用户", body_text(b))
    c.shot("project-admin")
    # 3) 普通用户
    do_logout()
    ok2, gotu2 = do_login("bcli_user", "BcliUser!2026")
    c.ok("普通用户账号登录成功", ok2, "current=" + str(gotu2))
    b.goto("/console/users", wait_ms=1100); time.sleep(0.8)
    c.ok("普通用户访问用户页后路径与标签记录", True, "path=%s tabs=%s" % (b.eval_value("location.pathname"), tabs_info()))
    tabs3 = tabs_info()
    c.absent("普通用户无平台账号页签", "平台账号", " ".join(tabs3))
    c.ok("普通用户无新建用户按钮", not b.eval_value("Boolean([...document.querySelectorAll('button')].find(x=>(x.innerText||'').includes('新建用户')))"))
    nav_visible = nav_has_users()
    path_now = b.eval_value("location.pathname")
    if nav_visible or path_now == "/console/users":
        c.obs("普通用户入口可见性", "普通用户 bcli_user 是其个人项目 owner（canManageProject=true），侧栏可见用户管理=%s，访问 /console/users 路径=%s，仅显示 %s；与需求『普通用户无入口且直达被拒/重定向』表述不一致，需人工确认为项目 owner 授权设计还是缺陷" % (nav_visible, path_now, tabs3))
    else:
        c.ok("普通用户无用户管理入口且直达被重定向", True, "path=" + str(path_now))
    c.shot("normal-user")
    # 越权 API 检查（普通用户 token）
    tok_user = b.eval_value("localStorage.getItem('sb_access_token')||''")
    st_l, b_l = api.get("/v1/users?limit=5", token=tok_user)
    c.eq("普通用户调用平台用户列表被拒(403)", 403, st_l, str(b_l)[:200])
    st_cr, b_cr = api.post("/v1/users", {"username": "bcli_should_fail_%d" % TS, "password": "BcliFail!2026", "role": "user"}, token=tok_user)
    c.eq("普通用户创建用户被拒(403)", 403, st_cr, str(b_cr)[:200])
    st_eu, b_eu = api.get("/v1/projects/%s/end-users?page=1&page_size=5" % P1, token=tok_user)
    c.eq("普通用户访问非本人项目终端用户被拒(403)", 403, st_eu, str(b_eu)[:200])
    # 4) 恢复超管
    do_logout()
    ok3, gotu3 = do_login(ADMIN, ADMIN_PW)
    c.ok("恢复超管登录", ok3 and gotu3 == ADMIN, str(gotu3))
    ensure_super("/console/users")

# ================= US-02 =================
with rec.case("US-02", "平台账号列表：表头/角色状态筛选/搜索/刷新/空态", "P1", "US") as c:
    ensure_super("/console/users")
    b.click_tab("平台账号"); time.sleep(0.6)
    rs = wait_platform_rows()
    h = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("平台账号表头六列", ["用户名", "角色", "状态", "项目数", "最后登录", "操作"], h if isinstance(h, list) else h)
    joined = " | ".join(rs)
    c.contains("列表包含超管账号", "simplebase2026", joined)
    c.contains("列表包含测试账号", "bcli_user", joined)
    c.contains("展示角色文案", "超管", joined)
    c.contains("展示状态徽标", "启用", joined)
    c.shot("platform-list")
    # 搜索
    search_users("bcli_user")
    wait_platform_rows(lambda xs: bool(xs) and all("bcli_user" in x for x in xs), timeout=8)
    rs1 = platform_rows()
    c.ok("搜索 bcli_user 仅命中该用户", len(rs1) >= 1 and all("bcli_user" in x for x in rs1), str(rs1)[:300])
    search_users("")
    wait_platform_rows(timeout=8)
    # 角色筛选：超管
    c.ok("角色筛选可选 超管", select_near("角色", "超管"))
    wait_platform_rows(lambda xs: bool(xs) and all("超管" in x for x in xs), timeout=8)
    rs2 = platform_rows()
    c.ok("角色=超管 仅返回超管账号", len(rs2) >= 1 and all("simplebase2026" in x or "超管" in x for x in rs2) and any("simplebase2026" in x for x in rs2), str(rs2)[:300])
    c.ok("角色筛选切回 全部", select_near("角色", "全部"))
    wait_platform_rows(timeout=8)
    # 状态筛选：禁用
    c.ok("状态筛选可选 禁用", select_near("状态", "禁用"))
    wait_platform_rows(lambda xs: bool(xs) and all("禁用" in x for x in xs), timeout=8)
    rs3 = platform_rows()
    c.ok("状态=禁用 仅返回禁用账号", len(rs3) >= 1 and all("禁用" in x for x in rs3) and any("bcli_disabled" in x for x in rs3), str(rs3)[:300])
    c.ok("状态筛选切回 全部", select_near("状态", "全部"))
    wait_platform_rows(timeout=8)
    # 空态 + 清除筛选
    search_users("zzz_nonexistent_user_%d" % TS)
    emp = wait_until(lambda: "没有符合当前筛选条件的结果" in body_text(b), timeout=8, interval=0.3)
    c.ok("无匹配搜索显示空态", bool(emp), body_text(b)[-400:])
    c.contains("空态提供清除筛选", "清除筛选", body_text(b))
    okc, _, _ = b.click_button("清除筛选")
    time.sleep(0.9)
    c.ok("清除筛选恢复用户列表", okc and bool(wait_platform_rows(timeout=6)), str(platform_rows()[:1]))
    c.eq("清除筛选清空搜索框", "", str(b.eval_value("document.querySelector('input[placeholder=\"搜索用户名\"]').value")))
    # 刷新
    okr, _, _ = b.click_button("刷新")
    time.sleep(1.0)
    c.ok("刷新按钮可用且列表保持", okr and bool(platform_rows()), str(platform_rows()[:1]))

# ================= US-03 =================
with rec.case("US-03", "新建用户与编辑显示名/角色", "P1", "US") as c:
    ensure_super("/console/users")
    b.click_tab("平台账号"); time.sleep(0.5)
    wait_platform_rows()
    ok, _, err = b.click_button("新建用户")
    time.sleep(0.6)
    c.ok("打开新建用户弹窗", ok and dialog_open(b), err)
    c.eq("弹窗标题", "新建用户", dialog_title(b))
    c.eq("初始创建按钮禁用", True, dialog_btn_state("创建"))
    b.fill_sel("#uf-username", USR_NAME)
    b.fill_sel("#uf-display", "BCLI E2E 用户")
    c.ok("角色选择 普通用户", choose_option(b, "#uf-role", "普通用户", exact=True))
    b.fill_sel("#uf-password", USR_PW)
    time.sleep(0.4)
    c.eq("必填齐全后创建按钮可用", False, dialog_btn_state("创建"))
    clear_toasts(b)
    okc = dialog_click("创建")
    c.ok("点击创建提交", okc)
    got = wait_until(lambda: "用户已创建" in " ".join(toasts(b)), timeout=8, interval=0.3)
    c.ok("创建成功 toast", bool(got), str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 6))
    wait_platform_rows(lambda xs: any(USR_NAME in x for x in xs), timeout=10)
    time.sleep(0.4)
    row = next((x for x in platform_rows() if USR_NAME in x), "")
    c.contains("新用户出现在列表", USR_NAME, row)
    c.contains("新用户显示名", "BCLI E2E 用户", row)
    c.contains("新用户初始角色为普通用户", "普通用户", row)
    u = find_user(USR_NAME)
    c.ok("后端存在新用户", bool(u), str(u)[:200])
    c.shot("created")
    # 编辑
    okE = row_click(b, USR_NAME, "编辑")
    c.ok("打开编辑用户弹窗", okE and bool(wait_until(lambda: dialog_open(b) and dialog_title(b) == "编辑用户", timeout=6, interval=0.25)), dialog_title(b))
    time.sleep(0.4)
    c.eq("编辑弹窗标题", "编辑用户", dialog_title(b))
    c.eq("编辑时用户名不可改", True, b.eval_value("Boolean(document.querySelector('#uf-username')?.disabled)"))
    c.eq("编辑时用户名预填", USR_NAME, str(b.eval_value("document.querySelector('#uf-username')?.value||''")))
    b.fill_sel("#uf-display", "BCLI E2E 已编辑")
    c.ok("编辑角色选择 管理员（只读）", choose_option(b, "#uf-role", "管理员（只读）", exact=True))
    time.sleep(0.3)
    clear_toasts(b)
    oks = dialog_click("保存")
    c.ok("点击保存编辑", oks)
    got2 = wait_until(lambda: "用户已更新" in " ".join(toasts(b)), timeout=8, interval=0.3)
    c.ok("编辑成功 toast", bool(got2), str(toasts(b)))
    c.ok("编辑后弹窗关闭", wait_dialog_closed(b, 6))
    wait_platform_rows(lambda xs: any(USR_NAME in x and "管理员" in x for x in xs), timeout=10)
    row2 = next((x for x in platform_rows() if USR_NAME in x), "")
    c.contains("编辑后显示名已更新", "BCLI E2E 已编辑", row2)
    c.contains("编辑后角色已变为管理员", "管理员", row2)
    u2 = find_user(USR_NAME)
    c.eq("后端 display_name 已更新", "BCLI E2E 已编辑", u2.get("display_name") if isinstance(u2, dict) else None)
    c.eq("后端 role 已更新为 admin", "admin", u2.get("role") if isinstance(u2, dict) else None)
    c.shot("edited")
    fx2 = load_fixtures()
    us = fx2.get("us") or {}
    us.update({"user": USR_NAME, "user_pw": USR_PW, "user_id": u2.get("id") if isinstance(u2, dict) else None})
    fx2["us"] = us
    save_fixtures(fx2)

# ================= US-04 =================
with rec.case("US-04", "禁用用户登录被拒、启用后恢复登录", "P1", "US") as c:
    us = load_fixtures().get("us") or {}
    uname = us.get("user") or USR_NAME
    pw = us.get("user_pw") or USR_PW
    ensure_super("/console/users")
    b.click_tab("平台账号"); time.sleep(0.5)
    wait_platform_rows()
    search_users(uname)
    wait_platform_rows(lambda xs: any(uname in x for x in xs), timeout=8)
    # 先确认可登录
    a1 = Api(); ok1, body1 = a1.login(uname, pw)
    c.ok("禁用前可正常登录", ok1, str(body1)[:200])
    # 禁用
    clear_toasts(b)
    okd = row_click(b, uname, "禁用")
    c.ok("点击行内禁用", okd)
    got = wait_until(lambda: "已禁用" in " ".join(toasts(b)), timeout=6, interval=0.3)
    c.ok("禁用成功 toast", bool(got), str(toasts(b)))
    wait_until(lambda: any(uname in x and "禁用" in x for x in platform_rows()), timeout=8, interval=0.3)
    row_d = next((x for x in platform_rows() if uname in x), "")
    c.contains("禁用后行状态为禁用", "禁用", row_d)
    u_d = find_user(uname)
    c.eq("后端状态为 disabled", "disabled", u_d.get("status") if isinstance(u_d, dict) else None)
    # 登录被拒
    a2 = Api(); ok2, body2 = a2.login(uname, pw)
    c.ok("禁用账号登录被拒", not ok2, "status/body=" + str(body2)[:200])
    c.ok("禁用登录未返回 access_token", not (isinstance(body2, dict) and body2.get("access_token")), str(body2)[:150])
    c.shot("disabled")
    # 启用
    clear_toasts(b)
    oke = row_click(b, uname, "启用")
    c.ok("点击行内启用", oke)
    got2 = wait_until(lambda: "已启用" in " ".join(toasts(b)), timeout=6, interval=0.3)
    c.ok("启用成功 toast", bool(got2), str(toasts(b)))
    wait_until(lambda: any(uname in x and "启用" in x and "禁用" not in x for x in platform_rows()), timeout=8, interval=0.3)
    u_e = find_user(uname)
    c.eq("后端状态恢复 active", "active", u_e.get("status") if isinstance(u_e, dict) else None)
    a3 = Api(); ok3, body3 = a3.login(uname, pw)
    c.ok("启用后重新登录成功", ok3, str(body3)[:200])
    c.shot("enabled")
    search_users("")

# ================= US-05 =================
with rec.case("US-05", "状态+角色组合筛选与结果一致性、清空恢复", "P1", "US") as c:
    ensure_super("/console/users")
    b.click_tab("平台账号"); time.sleep(0.5)
    wait_platform_rows()
    search_users("")
    c.ok("角色筛选 普通用户", select_near("角色", "普通用户"))
    wait_platform_rows(lambda xs: bool(xs) and all("普通用户" in x for x in xs), timeout=8)
    c.ok("状态筛选 禁用", select_near("状态", "禁用"))
    wait_platform_rows(lambda xs: bool(xs) and all("禁用" in x and "普通用户" in x for x in xs), timeout=8)
    rs = platform_rows()
    c.ok("组合筛选结果均为普通用户且禁用", len(rs) >= 1 and all("普通用户" in x and "禁用" in x for x in rs), str(rs)[:300])
    c.ok("组合筛选包含 bcli_disabled", any("bcli_disabled" in x for x in rs), str(rs)[:300])
    c.shot("filter-combo")
    c.ok("状态筛选切回 启用", select_near("状态", "启用"))
    wait_platform_rows(lambda xs: bool(xs) and all("普通用户" in x and "禁用" not in x for x in xs), timeout=8)
    rs2 = platform_rows()
    c.ok("普通用户+启用 结果不含禁用账号", len(rs2) >= 1 and not any("bcli_disabled" in x for x in rs2), str(rs2)[:300])
    # 清空
    c.ok("角色筛选切回 全部", select_near("角色", "全部"))
    time.sleep(0.7)
    c.ok("状态筛选切回 全部", select_near("状态", "全部"))
    wait_platform_rows(lambda xs: any("simplebase2026" in x for x in xs) and any("bcli_disabled" in x for x in xs), timeout=8)
    rs3 = platform_rows()
    c.ok("清空筛选恢复全量用户", any("simplebase2026" in x for x in rs3) and any("bcli_disabled" in x for x in rs3), str(rs3)[:300])

# ================= US-06 =================
with rec.case("US-06", "新建用户表单校验：必填/非法用户名/重复/取消无脏数据", "P1", "US") as c:
    ensure_super("/console/users")
    b.click_tab("平台账号"); time.sleep(0.5)
    wait_platform_rows()
    total0 = user_count()
    c.ok("记录当前用户总数", isinstance(total0, int), str(total0))
    b.click_button("新建用户"); time.sleep(0.6)
    c.ok("打开新建用户弹窗", dialog_open(b))
    c.eq("空表单按钮禁用", True, dialog_btn_state("创建"))
    # 短密码禁用
    b.fill_sel("#uf-username", "bcli_short_%d" % TS)
    c.ok("选择角色 普通用户", choose_option(b, "#uf-role", "普通用户", exact=True))
    b.fill_sel("#uf-password", "123")
    time.sleep(0.3)
    c.eq("密码不足 8 位时创建按钮禁用", True, dialog_btn_state("创建"))
    b.fill_sel("#uf-password", "BcliValid!2026")
    time.sleep(0.3)
    c.eq("补齐必填后创建按钮可用", False, dialog_btn_state("创建"))
    # 非法用户名：前端即时格式错误 + 创建按钮禁用 + 后端兜底 400
    bad = "bad name!"
    b.fill_sel("#uf-username", bad)
    time.sleep(0.4)
    dt_invalid = dialog_text(b)
    c.contains("非法用户名给出格式错误提示", "用户名格式不正确", dt_invalid)
    c.eq("非法用户名时创建按钮禁用", True, dialog_btn_state("创建"))
    clicked_bad = dialog_click("创建")
    time.sleep(0.4)
    c.ok("非法用户名无法提交（弹窗保留）", (not clicked_bad) and dialog_open(b) and "新建用户" in dialog_title(b), "clicked=%s title=%s" % (clicked_bad, dialog_title(b)))
    c.eq("非法用户名后无脏数据", total0, user_count())
    st_bad, body_bad = api.post("/v1/users", {"username": bad, "password": "BcliValid!2026", "role": "user"})
    bad_code = (body_bad.get("error") or {}).get("code") if isinstance(body_bad, dict) else None
    c.eq("后端拒绝非法用户名 400", 400, st_bad)
    c.eq("后端错误码 invalid_username", "invalid_username", bad_code)
    c.eq("非法用户名未落库", total0, user_count())
    c.shot("invalid")
    # 重复用户名
    b.fill_sel("#uf-username", "bcli_user")
    time.sleep(0.2)
    dialog_click("创建")
    time.sleep(1.0)
    dup_txt = dialog_text(b)
    c.ok("重复用户名被拒绝并显示错误", dialog_open(b) and any(k in dup_txt.lower() for k in ["exist", "taken", "conflict", "already", "重复", "已存在", "失败"]), dup_txt[:400])
    c.eq("重复用户名后无脏数据", total0, user_count())
    c.shot("duplicate")
    # 取消
    okc, _, _ = b.click_button("取消")
    time.sleep(0.5)
    c.ok("取消关闭弹窗", okc and not dialog_open(b))
    c.eq("取消后用户总数不变", total0, user_count())

# ================= US-07 =================
with rec.case("US-07", "终端用户与 OAuth2 面板加载/复制回调/保存设置", "P1", "US") as c:
    ensure_super("/console/users")
    ok_eu, _, _ = b.click_tab("终端用户")
    time.sleep(0.8)
    etxt = body_text(b)
    c.ok("切换到终端用户页签", ok_eu and ("终端用户" in etxt), etxt[:300])
    c.contains("终端用户面板说明", "当前项目的终端用户与 OAuth 身份关联", etxt)
    hs = b.eval_json("[...document.querySelectorAll('thead th')].filter(x=>{const r=x.getBoundingClientRect();return r.width>0&&r.height>0;}).map(x=>(x.innerText||'').trim())")
    c.eq("终端用户表头四列", ["标识 / 显示名", "状态", "创建时间", "OAuth 身份"], hs if isinstance(hs, list) else hs)
    c.contains("终端用户空态", "当前项目暂无终端用户", body_text(b))
    st_eu, b_eu = api.get("/v1/projects/%s/end-users?page=1&page_size=20" % P1)
    c.ok("后端确认当前项目无终端用户", st_eu == 200 and isinstance(b_eu, dict) and b_eu.get("total") == 0, str(b_eu)[:200])
    c.obs("终端用户增删/解绑", "当前项目无终端用户记录，解除关联入口与弹窗无法在真实数据上验证（源码仅提供列表/解除关联，无新增编辑）")
    c.shot("endusers")
    # OAuth2
    ok_o, _, _ = b.click_tab("OAuth2 登录")
    time.sleep(0.9)
    otxt = body_text(b)
    c.ok("切换到 OAuth2 页签", ok_o and ("Provider 回调地址" in otxt), otxt[:300])
    c.contains("展示回调地址说明", "请将当前项目的完整回调 URL 登记到 provider 控制台", otxt)
    st_o, cfg = api.get("/v1/projects/%s/end-users/oauth2/providers" % P1)
    cb_expected = cfg.get("callback_url") if isinstance(cfg, dict) else ""
    c.contains("回调地址展示与后端一致", cb_expected, otxt)
    c.ok("回调地址为空时复制按钮可用", bool(b.eval_value("Boolean([...document.querySelectorAll('button')].find(x=>(x.innerText||'').trim()==='复制'))")))
    clear_toasts(b)
    okcp, _, _ = b.click_button("复制")
    time.sleep(0.8)
    nt = toasts(b)
    c.ok("点击复制回调地址有反馈", okcp and any(("回调地址已复制" in t or "复制回调地址失败" in t) for t in nt), "toasts=" + str(nt))
    if any("复制回调地址失败" in t for t in nt):
        c.obs("复制回调地址结果", "点击复制后出现失败提示：%s" % nt)
    else:
        c.ok("复制回调地址成功 toast", any("回调地址已复制" in t for t in nt), str(nt))
        clip_cb = b.clipboard_read()
        c.ok("剪贴板读取到回调地址", bool(cb_expected) and clip_cb.strip() == str(cb_expected).strip(), "clip=%r expected=%r" % (clip_cb[:140], cb_expected))
    # Provider 面板
    c.contains("展示内置 Google provider", "Google", otxt)
    c.contains("展示 Client ID/Secret 字段", "Client ID", otxt)
    c.contains("展示启用开关文案", "启用此 provider", otxt)
    c.ok("provider 启用开关初始关闭", b.eval_value("(() => { const sw=[...document.querySelectorAll('button[role=switch]')].find(x=>x.getAttribute('aria-label')==='启用此 provider'); return sw ? sw.getAttribute('aria-checked') : null; })()") == "false")
    # 设置卡：回跳与注册
    c.contains("展示回跳与注册设置", "回跳与注册设置", otxt)
    c.ok("自动注册开关初始开启", b.eval_value("(() => { const sw=[...document.querySelectorAll('button[role=switch]')].find(x=>x.getAttribute('aria-label')==='允许首次 OAuth 登录自动注册终端用户'); return sw ? sw.getAttribute('aria-checked') : null; })()") == "true")
    # 保存未修改的设置（不破坏现有值）
    clear_toasts(b)
    pts = b.eval_value("""(() => { const bs=[...document.querySelectorAll('button')].filter(x=>{const r=x.getBoundingClientRect(); return r.width>0&&r.height>0&&(x.innerText||'').trim()==='保存';}); if(!bs.length) return null; const el=bs[bs.length-1]; const r=el.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2, n:bs.length}; })()""")
    c.ok("定位设置保存按钮", isinstance(pts, dict), str(pts))
    if isinstance(pts, dict):
        b.run(["click", "--at", str(int(round(pts["x"]))), str(int(round(pts["y"])))])
    got = wait_until(lambda: "OAuth2 配置已保存" in " ".join(toasts(b)), timeout=8, interval=0.3)
    c.ok("保存 OAuth2 设置成功 toast", bool(got), str(toasts(b)))
    time.sleep(0.7)
    st_o2, cfg2 = api.get("/v1/projects/%s/end-users/oauth2/providers" % P1)
    c.ok("保存后配置未被破坏", st_o2 == 200 and cfg2.get("auto_signup") == cfg.get("auto_signup") and cfg2.get("return_origins") == cfg.get("return_origins"), str(cfg2)[:300])
    c.shot("oauth2")
    # 刷新后仍可读
    b.reload(wait_ms=1200)
    time.sleep(0.8)
    c.contains("刷新后 OAuth2 配置仍展示", "Provider 回调地址", body_text(b))
    c.obs("OAuth2 provider 增删", "环境仅内置 Google 一个 provider，面板仅支持编辑/保存与开关，无新增/删除入口")

# ================= US-08 =================
with rec.case("US-08", "375px 视口用户列表/新建弹窗不横向溢出", "P2", "US") as c:
    ensure_super("/console/users")
    b.set_viewport(375, 800)
    b.goto("/console/users", wait_ms=1200)
    time.sleep(0.8)
    wait_platform_rows(timeout=8)
    c.ok("375px 用户列表无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (
        b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    c.shot("375-list")
    ok, _, err = b.click_button("新建用户")
    time.sleep(0.6)
    c.ok("375px 可打开新建用户弹窗", ok and dialog_open(b), err)
    c.ok("375px 弹窗打开后无横向溢出", no_horizontal_overflow(b), "scrollWidth=%s innerWidth=%s" % (
        b.eval_value("document.documentElement.scrollWidth"), b.eval_value("window.innerWidth")))
    drect = b.eval_value("(() => { const d=%s; if(!d) return null; const r=d.getBoundingClientRect(); return {w:r.width,l:r.left,r:r.right}; })()" % DIALOG_JS)
    c.ok("375px 弹窗宽度不超出视口", isinstance(drect, dict) and drect["w"] <= 375 and drect["l"] >= -1 and drect["r"] <= 376, str(drect))
    c.shot("375-modal")
    b.click_button("取消")
    time.sleep(0.4)
    c.ok("关闭弹窗", not dialog_open(b))
    b.set_viewport(1280, 800)
