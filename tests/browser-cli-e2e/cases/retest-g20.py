#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec)

with rec.case("G-20", "修改密码流程（测试用户）", "P1", "G") as c:
    b.set_viewport(1280, 800)
    b.goto("/console/agents", wait_ms=800); setup(b)
    c.ok("管理员退出登录", logout_ui(b))
    # ensure test user password is the base one
    a0 = Api(); ok0, _ = a0.login("bcli_pw", "BcliUser!2026")
    if not ok0:
        a1 = Api(); ok1, _ = a1.login("bcli_pw", "BcliPw!2026")
        if ok1:
            r = a1.put("/v1/auth/password", {"old_password": "BcliPw!2026", "new_password": "BcliUser!2026"})
            c.obs("测试用户口令复位", "从 BcliPw!2026 重置为 BcliUser!2026: %s" % str(r)[:120])
    logged = False
    for pw in ["BcliUser!2026", "BcliPw!2026"]:
        b.fill_label("用户名", "bcli_pw"); b.fill_label("密码", pw); b.click_button("登录"); time.sleep(1.6)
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
    c.ok("错误当前密码有错误反馈", any(k in txt for k in ["old password incorrect", "登录失败", "错误", "当前密码"]), txt[-300:])
    kicked = "登录状态已过期" in txt or "登录 SimpleBase" in txt
    if kicked:
        c.fail("错误当前密码不应导致整站登出", "提交错误当前密码后返回 401，被全局拦截为『登录状态已过期』并弹出登录框（old password incorrect）")
        c.shot("wrong-old-password-kicked")
        b.fill_label("用户名", "bcli_pw"); b.fill_label("密码", "BcliUser!2026"); b.click_button("登录"); time.sleep(1.6)
        setup(b)
    else:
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
    c.ok("不一致后仍停留改密弹窗", in_modal, b.snap()[-300:])
    # 3) success change to BcliPw!2026
    txt = submit_change_password(b, "BcliUser!2026", "BcliPw!2026", "BcliPw!2026")
    changed = "修改密码" not in txt or "成功" in txt
    c.ok("正确改密成功提示或弹窗关闭", changed, txt[-300:])
    time.sleep(0.8)
    a = Api(); ok_new, _ = a.login("bcli_pw", "BcliPw!2026")
    c.ok("API 验证新密码可登录", ok_new)
    c.shot("password-changed")
    # after success, app shows login modal; login with new password
    b.fill_label("用户名", "bcli_pw"); b.fill_label("密码", "BcliPw!2026"); b.click_button("登录"); time.sleep(1.6)
    c.ok("新密码 UI 登录成功", "登录 SimpleBase" not in b.read(), b.read()[:200])
    setup(b)
    # 4) change back
    if open_change_password(b):
        submit_change_password(b, "BcliPw!2026", "BcliUser!2026", "BcliUser!2026")
        time.sleep(0.8)
        a2 = Api(); ok_back, _ = a2.login("bcli_pw", "BcliUser!2026")
        c.ok("改回原测试口令成功", ok_back)
    # restore admin login
    if "登录 SimpleBase" in b.read():
        b.fill_label("用户名", "simplebase2026"); b.fill_label("密码", "simplebase2026"); b.click_button("登录"); time.sleep(1.6)
    else:
        logout_ui(b)
        b.fill_label("用户名", "simplebase2026"); b.fill_label("密码", "simplebase2026"); b.click_button("登录"); time.sleep(1.6)
    setup(b)
    c.ok("恢复管理员登录用于后续用例", "登录 SimpleBase" not in b.read(), b.read()[:200])
