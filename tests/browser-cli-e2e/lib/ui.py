#!/usr/bin/env python3
"""Higher-level UI helpers shared by browser-cli E2E module cases."""
import json, os, re, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from common import (
    mark_tours_done, tour_reset, login_ui, ensure_logged_in, setup, switch_project,
    goto_console, page_has, open_account_menu, close_account_menu, logout_ui,
    open_change_password, submit_change_password,
)

P1, P2, P3 = "bclie2e1", "bclie2e2", "bclie2e3"

def api_with_token(rec):
    fx = load_fixtures()
    api = rec.api
    api.token = fx.get("admin_token")
    st, _ = api.get("/v1/auth/me")
    if st != 200:
        ok, body = api.login(fx["admin_user"], fx["admin_pass"])
        if ok:
            pass
    return api

def prepare(b, route="/console/agents", project=P1, viewport=(1280, 800)):
    b.set_viewport(*viewport)
    ensure_logged_in(b, route)
    setup(b)
    if project:
        cur = b.eval_value("localStorage.getItem('sb_project_id') || ''")
        if cur != project:
            switch_project(b, project)
    return b

def ensure_home_logged_out(b):
    b.goto("/", wait_ms=600)
    b.eval_value("localStorage.clear()")
    b.goto("/", wait_ms=900)

def ref_line(b, pattern, flags=re.I):
    rx = re.compile(pattern, flags)
    for line in b.last_snap.splitlines():
        if rx.search(line):
            return line
    return None

def ref_of_line(line):
    m = re.search(r"ref=(e\d+)\]", line or "")
    return "@" + m.group(1) if m else None

DIALOG_JS = "(() => { const ds=[...document.querySelectorAll('[role=dialog],[role=alertdialog]')].filter(d => { const r=d.getBoundingClientRect(); return r.width > 0 && r.height > 0; }); return ds.length ? ds[ds.length-1] : null; })()"

def dialog_open(b):
    return bool(b.eval_value("Boolean(" + DIALOG_JS + ")"))

def dialog_title(b):
    v = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return ''; const h=d.querySelector('h1,h2,[role=heading]'); return h?h.innerText.trim():''; })()")
    return v or ""

def dialog_text(b):
    v = b.eval_value("(() => { const d=" + DIALOG_JS + "; return d?d.innerText:''; })()")
    return v or ""

def open_dialog(b, button_name):
    ok, out, err = b.click_button(button_name)
    time.sleep(0.45)
    return ok and dialog_open(b), err

def cancel_dialog(b):
    if not dialog_open(b):
        return True
    ok, _, _ = b.click_button("取消")
    if not ok or dialog_open(b):
        b.press("Escape")
        time.sleep(0.25)
    return not dialog_open(b)

def dialog_ok(b, name=None):
    label = name or "确定"
    if dialog_click(b, label, wait=0.4, timeout=2):
        return True
    ok, _, _ = b.click_button(label)
    time.sleep(0.4)
    return ok

def list_combobox_refs(b):
    lines = [l for l in b.last_snap.splitlines() if re.search(r"\bcombobox\b", l)]
    out = []
    for l in lines:
        r = ref_of_line(l)
        if r:
            out.append((r, l.strip()))
    return out

CSS_PATH_JS = """(el) => {
  if (!el) return '';
  if (el.id) return '#' + CSS.escape(el.id);
  const parts = [];
  while (el && el.nodeType === 1 && el.tagName.toLowerCase() !== 'body') {
    const tag = el.tagName.toLowerCase();
    if (el.id) { parts.unshift('#' + CSS.escape(el.id)); break; }
    let i = 1, sib = el;
    while ((sib = sib.previousElementSibling)) { if (sib.tagName === el.tagName) i++; }
    parts.unshift(tag + ':nth-of-type(' + i + ')');
    el = el.parentElement;
  }
  return parts.join(' > ');
}"""

def choose_option(b, opener, option_text, exact=False, timeout=4):
    """Select an option via browser-cli choose (native select / ARIA combobox / custom widget)."""
    if callable(opener):
        # 兼容遗留重测脚本中把「JS 点击展开」包成 callable 的写法；主回归脚本已迁移为选择器/引用。
        return _choose_option_legacy(b, opener, option_text, exact=exact, timeout=timeout)
    if not opener:
        return False
    ok, out, err = b.choose(opener, option_text, exact=exact, timeout_ms=max(500, int(timeout * 1000)))
    if ok:
        time.sleep(0.35)
        return True
    low = (err or "").lower()
    if "option_not_found" in low or "choose_not_confirmed" in low or "element_disabled" in low:
        try:
            b.press("Escape")
            time.sleep(0.15)
        except Exception:
            pass
    return False

def _choose_option_legacy(b, opener, option_text, exact=False, timeout=4):
    """Legacy snapshot-click fallback for callable openers kept in one-off retest scripts."""
    if callable(opener):
        opener()
    elif isinstance(opener, str) and opener.startswith("@"):
        ok, _, err = b.click_ref(opener)
        if not ok:
            return False
    else:
        ok, _, err = b.click_sel(opener)
        if not ok:
            return False
    time.sleep(0.35)
    end = time.time() + timeout
    while time.time() < end:
        snap = b.snap()
        for line in snap.splitlines():
            m = re.search(r'- option "(.*?)"(?: \[(.*?)\])?.*ref=(e\d+)\]', line)
            if not m:
                continue
            label, attrs, ref = m.group(1), m.group(2) or "", m.group(3)
            if "disabled" in attrs:
                continue
            if (label == option_text) or (not exact and option_text in label):
                ok, _, _ = b.click_ref("@" + ref)
                time.sleep(0.35)
                return ok
        time.sleep(0.25)
    b.press("Escape")
    time.sleep(0.2)
    return False

def selector_near_label(b, label):
    """Resolve the visible combobox next to an exact label text into a unique CSS selector."""
    js = """(() => {
      const label = %s;
      const cands = [...document.querySelectorAll('span,label,div')].filter(x => (x.innerText||'').trim() === label);
      for (const cand of cands) {
        const f = cand.parentElement;
        if (!f) continue;
        const cb = f.querySelector('[role=combobox]');
        if (!cb) continue;
        const r = cb.getBoundingClientRect();
        if (r.width <= 0 || r.height <= 0) continue;
        return (%s)(cb);
      }
      return null;
    })()""" % (json.dumps(label), CSS_PATH_JS)
    return b.eval_value(js)

def choose_near(b, label, option_text, exact=True, timeout=4):
    """Choose an option on the combobox adjacent to a visible label using browser-cli choose."""
    sel = selector_near_label(b, label)
    if not sel:
        return False
    return choose_option(b, sel, option_text, exact=exact, timeout=timeout)

def selector_in_row_containing(b, row_text, inner_text):
    """Return a unique CSS selector for a span containing inner_text inside a table row."""
    js = """(() => {
      const rows = [...document.querySelectorAll('tbody tr')].filter(r => { const q=r.getBoundingClientRect(); return q.width>0 && q.height>0; });
      const r = rows.find(r => (r.innerText||'').includes(%s));
      if (!r) return '';
      const el = [...r.querySelectorAll('span')].find(x => (x.innerText||'').includes(%s));
      if (!el) return '';
      return (%s)(el);
    })()""" % (json.dumps(row_text), json.dumps(inner_text), CSS_PATH_JS)
    return b.eval_value(js) or ""

def dialog_snapshot(b):
    return b.snap_dialog()

def _dialog_button_line(snap, label):
    rx = re.compile(r'button\s+"' + re.escape(label) + r'"')
    for line in snap.splitlines():
        if rx.search(line):
            return line
    return None

def _line_disabled(line):
    m = re.search(r'\[([^\]]*)\]', line or "")
    return bool(m and "disabled" in m.group(1))

def dialog_button_state(b, label):
    """Disabled state of a button in the topmost modal dialog via snapshot --scope dialog."""
    snap = dialog_snapshot(b)
    if snap:
        line = _dialog_button_line(snap, label)
        if line:
            return _line_disabled(line)
        return None
    return b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); return x ? x.disabled : null; })()" % json.dumps(label))

def dialog_click(b, label, wait=0.45, timeout=4):
    """Click a button inside the topmost modal dialog via snapshot --scope dialog + click @ref."""
    deadline = time.time() + max(0.4, timeout)
    while True:
        snap = dialog_snapshot(b)
        if snap:
            line = _dialog_button_line(snap, label)
            if line and not _line_disabled(line):
                m = re.search(r"ref=(e\d+)", line)
                if m:
                    ok, _, _ = b.click_ref("@" + m.group(1))
                    if ok:
                        rest = max(0.0, wait - 0.25)
                        if rest:
                            time.sleep(rest)
                        return True
        if time.time() >= deadline:
            break
        time.sleep(0.12)
    # 兼容非模态/暂未进入快照的弹窗：沿用旧 JS 点击作为兜底（仍要求按钮可用）。
    js = ("(() => { const ds=[...document.querySelectorAll('[role=dialog],[role=alertdialog]')].filter(d=>{const r=d.getBoundingClientRect(); return r.width>0 && r.height>0;}); "
          "const d=ds[ds.length-1]; if(!d) return false; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s && !b.disabled); if(!x) return false; x.click(); return true; })()" % json.dumps(label))
    ok = bool(b.eval_value(js))
    time.sleep(wait)
    return ok

def choose_combobox_index(b, idx, option_text, exact=False):
    snap = b.snap()
    combos = list_combobox_refs(b)
    if idx >= len(combos):
        return False
    return choose_option(b, combos[idx][0], option_text, exact=exact)

def select_modal(b, idx, option_text, exact=False):
    """Select on the idx-th combobox inside the currently open dialog (snapshot is modal-scoped)."""
    return choose_combobox_index(b, idx, option_text, exact=exact)

def toasts(b):
    v = b.eval_json("[...document.querySelectorAll('[data-sonner-toast]')].map(e => (e.innerText||'').trim())")
    return v if isinstance(v, list) else []

def wait_toast(b, needle, timeout=5):
    return bool(wait_until(lambda: any(needle in t for t in toasts(b)), timeout=timeout, interval=0.25))

def clear_toasts(b):
    # Never remove Vue-managed toast nodes directly (corrupts Vue's vdom).
    # Dismiss through sonner's own close button and wait briefly for it to unmount.
    b.eval_value("(() => { document.querySelectorAll('[data-sonner-toast] button[data-close-button]').forEach(x => x.click()); return true; })()")
    time.sleep(0.35)
    for _ in range(8):
        if not toasts(b):
            break
        time.sleep(0.2)

def wait_dialog_closed(b, timeout=5):
    return bool(wait_until(lambda: not dialog_open(b), timeout=timeout, interval=0.2))

def wait_dialog_title(b, needle, timeout=5):
    return bool(wait_until(lambda: needle in dialog_title(b) or needle in dialog_text(b), timeout=timeout, interval=0.25))

def row_click(b, row_text, button_text=None):
    """Click a row-scoped button (or the row itself).
    Uses browser-cli find row --button when the button name cannot collide with
    the row text; otherwise/legacy fallback uses the innermost-row JS matcher.
    (find row --button matches control names by substring, so e.g. button "SQL"
    on row "bcli_sql_tmp" would click the "查看数据 bcli_sql_tmp 的数据" button.)"""
    if button_text is not None and button_text.lower() not in row_text.lower():
        ok, _, _ = b.find_row(row_text, button=button_text)
        if ok:
            time.sleep(0.15)
            return True
    btn = json.dumps(button_text) if button_text is not None else "null"
    expr = """(() => {
      const rowText = %s, btnText = %s;
      const vis = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
      const rows = [...document.querySelectorAll('tr, li, [role=row], article')].filter(vis);
      const ownCells = r => [...r.querySelectorAll('td,th')].filter(c => c.closest('tr') === r);
      const rowTextOf = r => r.tagName === 'TR' ? ownCells(r).map(c => (c.innerText || '').trim()).join(' ') : (r.innerText || '');
      const exact = rows.filter(r => ownCells(r).some(c => (c.innerText || '').trim() === rowText));
      const loose = rows.filter(r => rowTextOf(r).includes(rowText)).sort((a,b) => (a.innerText||'').length - (b.innerText||'').length);
      const ordered = [...exact, ...loose];
      const seen = new Set();
      for (const row of ordered) {
        if (seen.has(row)) continue; seen.add(row);
        if (btnText === null) { row.click(); return true; }
        const btns = [...row.querySelectorAll('button')].filter(vis);
        const target = btns.find(x => (x.innerText || '').trim() === btnText) || btns.find(x => (x.innerText || '').trim().includes(btnText));
        if (target && !target.disabled) { target.click(); return true; }
      }
      return false;
    })()""" % (json.dumps(row_text), btn)
    ok = b.eval_value(expr)
    time.sleep(0.4)
    return bool(ok)

def click_js_exact(b, text, selector="button,[role=radio],[role=tab],[role=menuitem],[role=option]"):
    expr = """(() => { const t=%s; const vis = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; }; const els=[...document.querySelectorAll(%s)].filter(vis); const el=els.find(x => (x.innerText||'').trim()===t && !x.disabled); if(el){el.click(); return true;} return false; })()""" % (json.dumps(text), json.dumps(selector))
    r = b.eval_value(expr)
    time.sleep(0.35)
    return bool(r)

def danger_confirm(b, labels=("删除", "确认", "确定")):
    """Click an inline ConfirmAction confirmation button (rendered outside rows) or dialog confirm."""
    time.sleep(0.4)
    if dialog_open(b):
        for l in labels:
            ok, _, _ = b.click_button(l)
            if ok:
                time.sleep(0.5)
                return True
    expr = """(() => { const labels=%s; const btns=[...document.querySelectorAll('button,[role=menuitem]')]; for (const l of labels) { const t=btns.find(x => !x.disabled && (x.innerText||'').trim()===l && !x.closest('tr') && !x.closest('[role=dialog]')); if(t){ t.click(); return l; } } return ''; })()""" % json.dumps(list(labels))
    r = b.eval_value(expr)
    time.sleep(0.6)
    return bool(r)

def row_switch(b, row_text, enable=True):
    """Click the switch inside the row containing row_text."""
    expr = """(() => {
      const rowText = %s, want = %s;
      const rows = [...document.querySelectorAll('tr, li, [role=row], article')];
      for (const row of rows) {
        if (!(row.innerText || '').includes(rowText)) continue;
        const sw = row.querySelector('[role=switch], button[data-state]');
        if (!sw) continue;
        const on = sw.getAttribute('aria-checked') === 'true' || sw.getAttribute('data-state') === 'checked';
        if (on !== want) { sw.click(); return 'toggled'; }
        return 'already';
      }
      return 'notfound';
    })()""" % (json.dumps(row_text), "true" if enable else "false")
    r = b.eval_value(expr)
    time.sleep(0.5)
    return r

def row_switch_state(b, row_text):
    expr = """(() => {
      const rowText = %s;
      const rows = [...document.querySelectorAll('tr, li, [role=row], article')];
      for (const row of rows) {
        if (!(row.innerText || '').includes(rowText)) continue;
        const sw = row.querySelector('[role=switch], button[data-state]');
        if (!sw) continue;
        return sw.getAttribute('aria-checked') === 'true' || sw.getAttribute('data-state') === 'checked';
      }
      return null;
    })()""" % (json.dumps(row_text))
    return b.eval_value(expr)

def no_horizontal_overflow(b):
    return bool(b.eval_value("document.documentElement.scrollWidth <= window.innerWidth + 1"))

def body_text(b):
    v = b.eval_value("document.body ? document.body.innerText : ''")
    return v or ""

def click_text_js(b, text, exact=True):
    expr = """(() => {
      const t = %s, ex = %s;
      const els = [...document.querySelectorAll('button,a,[role=button],[role=tab],[role=option],li,span,div,label')];
      const hit = els.find(e => { const s=(e.innerText||'').trim(); return ex ? s===t : s.includes(t); });
      if (hit) { hit.click(); return true; }
      return false;
    })()""" % (json.dumps(text), "true" if exact else "false")
    r = b.eval_value(expr)
    time.sleep(0.35)
    return bool(r)

def goto_and_ready(b, route, wait_ms=950):
    b.goto(route, wait_ms=wait_ms)
    try:
        b.wait_fn("document.readyState === 'complete'", 6000)
    except Exception:
        pass
    time.sleep(0.35)
    return b.read()

def switch_locale_via_ui(b, label_contains=None, option_text=None):
    """Use topbar language combobox regardless of current locale."""
    snap = b.snap()
    line = None
    for l in snap.splitlines():
        if 'combobox' in l and ('界面语言' in l or 'language' in l.lower() or 'Interface' in l or '界面' in l):
            line = l
            break
    if not line and label_contains:
        for l in snap.splitlines():
            if 'combobox' in l and label_contains in l:
                line = l
                break
    if not line:
        return False
    before_lang = str(b.eval_value("document.documentElement.lang") or "")
    ok = choose_option(b, ref_of_line(line), option_text)
    if ok:
        return True
    # LocaleSelect 的触发器只渲染「中/EN」徽标，选项全名在 sr-only 中；
    # browser-cli choose 会因触发器文本与选项标签不一致报 choose_not_confirmed，
    # 但选择实际已生效（html lang 已切换），此处用 html lang 复核结果。
    want = {"English": "en", "简体中文": "zh-CN"}.get(option_text or "")
    if want:
        end = time.time() + 2.5
        while time.time() < end:
            lang = str(b.eval_value("document.documentElement.lang") or "")
            if lang != before_lang and (lang == want or (want == "en" and lang.startswith("en"))):
                time.sleep(0.2)
                return True
            time.sleep(0.15)
    return False

def ensure_zh_locale(b):
    """Force UI back to zh-CN using the topbar switcher if needed."""
    lang = b.eval_value("document.documentElement.lang")
    if lang == "zh-CN":
        return True
    return switch_locale_via_ui(b, option_text="简体中文")


def clear_errors(b):
    b.run(["errors", "--clear"])
    time.sleep(0.15)

def clear_console(b):
    b.run(["console", "--clear"])
    time.sleep(0.15)

def confirm_dialog_ok(b):
    ok, _, _ = b.click_button("确定")
    if not ok:
        ok, _, _ = b.click_button("确认")
    time.sleep(0.5)
    return ok
