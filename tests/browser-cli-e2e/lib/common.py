#!/usr/bin/env python3
import os, re, sys, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__))))
from bcli import Browser, Recorder, Api, load_fixtures, wait_until

TOUR_SEEN = '{"console":{"version":999,"seenAt":1,"mode":"completed"},"pages":{"databases":{"version":999,"seenAt":1,"mode":"completed"},"data-browser":{"version":999,"seenAt":1,"mode":"completed"},"gofunctions":{"version":999,"seenAt":1,"mode":"completed"},"sandboxes":{"version":999,"seenAt":1,"mode":"completed"},"s3":{"version":999,"seenAt":1,"mode":"completed"},"cron-jobs":{"version":999,"seenAt":1,"mode":"completed"},"function-triggers":{"version":999,"seenAt":1,"mode":"completed"},"key-value":{"version":999,"seenAt":1,"mode":"completed"}},"autoPage":false}'

def mark_tours_done(b):
    b.eval_value("localStorage.setItem('sb_tour_v1', %s); 'ok'" % json.dumps(TOUR_SEEN))

def tour_reset(b):
    b.eval_value("localStorage.removeItem('sb_tour_v1'); 'ok'")

def login_ui(b, user=None, pw=None):
    fx = load_fixtures() if user is None else None
    user = user or (fx.get("admin_user") if fx else "simplebase2026")
    pw = pw or (fx.get("admin_pass") if fx else "simplebase2026")
    txt = b.read()
    if "登录 SimpleBase" not in txt and "用户名" not in txt:
        return True
    b.fill_label("用户名", user)
    b.fill_label("密码", pw)
    b.click_button("登录")
    time.sleep(1.5)
    # forced password change flow if present
    txt = b.read()
    if "修改密码" in txt or "新密码" in txt or "当前密码" in txt:
        # expected handled explicitly in global test
        return False
    return "登录 SimpleBase" not in b.read()

def ensure_logged_in(b, route="/console/agents"):
    b.goto(route, wait_ms=900)
    txt = b.read()
    if "登录 SimpleBase" in txt:
        login_ui(b)
        b.wait_fn("document.readyState === 'complete'", 5000)
        time.sleep(0.8)
    if not b.eval_value("Boolean(localStorage.getItem('sb_access_token'))"):
        login_ui(b)
    return "登录 SimpleBase" not in b.read()

def setup(b):
    """Mark tours seen (for non-tour tests). Call after ensuring a same-origin page loaded."""
    if not b.eval_value("location.origin"):
        b.goto("/", wait_ms=500)
    mark_tours_done(b)

def switch_project(b, pid):
    if b.eval_value("localStorage.getItem('sb_project_id') || ''") == pid:
        return True
    for attempt in range(3):
        b.press("Escape")
        time.sleep(0.25)
        b.snap()
        r = b.ref(r'button "切换项目')
        if not r:
            b.goto("/console/agents", wait_ms=900)
            time.sleep(0.4)
            b.snap()
            r = b.ref(r'button "切换项目')
        if not r:
            time.sleep(0.4)
            continue
        b.click_ref(r)
        time.sleep(0.6)
        chosen = None
        end = time.time() + 5
        while time.time() < end:
            snap = b.snap()
            for line in snap.splitlines():
                if "option" in line and pid in line:
                    m = re.search(r"\[ref=(e\d+)\]", line)
                    if m:
                        chosen = "@" + m.group(1)
                        break
            if chosen:
                break
            time.sleep(0.3)
        if chosen:
            b.click_ref(chosen)
            end = time.time() + 5
            while time.time() < end:
                if b.eval_value("localStorage.getItem('sb_project_id') || ''") == pid:
                    time.sleep(0.7)
                    return True
                time.sleep(0.25)
        time.sleep(0.5)
    return b.eval_value("localStorage.getItem('sb_project_id') || ''") == pid

def goto_console(b, route, wait_ms=950):
    b.goto("/console/" + route.lstrip("/"), wait_ms=wait_ms)
    return b.read()

def page_has(b, text):
    return text in b.read()

def try_click(b, label, role="button"):
    ok, out, err = b.click_button(label)
    return ok

def click_text_js(b, text):
    expr = "(() => { const els=[...document.querySelectorAll('button,a,[role=button],[role=tab],[role=option],label,span,div')]; const el=els.find(e => (e.innerText||'').trim()===" + json.dumps(text) + "); if(el){el.click(); return true;} return false; })()"
    return b.eval_value(expr)

def snapshot_has(b, needle):
    return needle in b.snap()

def close_any_dialog(b):
    b.press("Escape")
    time.sleep(0.25)


def open_account_menu(b):
    b.snap()
    line = next((l for l in b.last_snap.splitlines() if 'button "账号菜单"' in l), None)
    if not line:
        return False
    if 'expanded=true' in line:
        return True
    m = re.search(r"ref=(e\d+)\]", line)
    if not m:
        return False
    return b.click_ref("@" + m.group(1))[0]

def close_account_menu(b):
    b.snap()
    line = next((l for l in b.last_snap.splitlines() if 'button "账号菜单"' in l), None)
    if line and 'expanded=true' in line:
        m = re.search(r"ref=(e\d+)\]", line)
        if m:
            b.click_ref("@" + m.group(1))
            time.sleep(0.3)

def logout_ui(b):
    b.snap()
    if not open_account_menu(b):
        return False
    time.sleep(0.35)
    ok, out, err = b.click_button("退出登录")
    time.sleep(1.0)
    for _ in range(8):
        if "登录 SimpleBase" in b.read():
            return True
        time.sleep(0.3)
    return False

def open_change_password(b):
    b.goto("/console/agents", wait_ms=700)
    if not open_account_menu(b):
        return False
    time.sleep(0.3)
    ok, out, err = b.click_button("修改密码")
    time.sleep(0.5)
    return ok and "当前密码" in b.snap()

def submit_change_password(b, old, new, confirm):
    b.fill_label("当前密码", old)
    b.fill_label("新密码", new)
    b.fill_label("确认新密码", confirm)
    time.sleep(0.25)
    b.click_button("确认修改")
    time.sleep(1.2)
    return b.read()
