#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec)
TS = int(time.time()) % 100000
SB_NAME = "bcli-sb3-%d" % TS

def rows():
    v = b.eval_json("[...document.querySelectorAll('tbody tr')].filter(r=>{const q=r.getBoundingClientRect();return q.width>0&&q.height>0;}).map(r=>(r.innerText||'').replace(/\\s+/g,' ').trim())")
    return v if isinstance(v, list) else []

def dialog_click(label, wait=0.45):
    pt = b.eval_value("(() => { const d=" + DIALOG_JS + "; if(!d) return null; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()===%s); if(!x||x.disabled) return null; const r=x.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height/2}; })()" % json.dumps(label))
    if not isinstance(pt, dict):
        return False
    rc, _, _ = b.run(["click", "--at", str(int(round(pt["x"]))), str(int(round(pt["y"])))])
    time.sleep(wait)
    return rc == 0

with rec.case("SB-02", "新建沙盒：名称/模板下拉/存活时间校验与创建（模板选择复核）", "P1", "SB") as c:
    prepare(b, "/console/sandboxes", P1)
    b.goto("/console/sandboxes", wait_ms=1200)
    wait_until(lambda: any("bcli-sandbox" in r or "bcli-sb" in r for r in rows()), timeout=8, interval=0.3)
    b.click_button("新建沙盒"); time.sleep(0.7)
    c.ok("打开新建云沙盒弹窗", dialog_open(b) and dialog_title(b) == "新建云沙盒", dialog_title(b))
    c.eq("存活时间默认 300", "300", str(b.eval_value("(document.querySelector('#sb-create-timeout')?.value ?? '')")))
    default_txt = str(b.eval_value("(document.querySelector('#sb-create-image')?.innerText||'').trim()"))
    c.obs("模板默认显示值", default_txt)
    okhost = choose_option(b, "#sb-create-image", "host", exact=False)
    time.sleep(0.5)
    after_txt = str(b.eval_value("(document.querySelector('#sb-create-image')?.innerText||'').trim()"))
    c.ok("模板下拉可选择 host 并显示", bool(okhost) and "host" in after_txt, "okhost=%s text=%s" % (okhost, after_txt))
    # validations
    b.fill_sel("#sb-create-name", "Bad_Name"); time.sleep(0.35)
    c.contains("非法名称错误提示", "仅限小写字母、数字与连字符，最长 63 位", dialog_text(b))
    c.eq("非法名称时确定按钮禁用", True, b.eval_value("(() => { const d=" + DIALOG_JS + "; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()==='确定'); return x?!!x.disabled:null; })()"))
    b.fill_sel("#sb-create-name", SB_NAME)
    b.fill_sel("#sb-create-timeout", "0"); time.sleep(0.4)
    c.contains("超时 0 校验提示", "请输入 1 到 1800 之间的整数", dialog_text(b))
    c.eq("超时 0 时确定按钮禁用", True, b.eval_value("(() => { const d=" + DIALOG_JS + "; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()==='确定'); return x?!!x.disabled:null; })()"))
    b.fill_sel("#sb-create-timeout", "600"); time.sleep(0.4)
    c.eq("超时合法时确定按钮可用", False, b.eval_value("(() => { const d=" + DIALOG_JS + "; const x=[...d.querySelectorAll('button')].find(b=>(b.innerText||'').trim()==='确定'); return x?!!x.disabled:null; })()"))
    clear_toasts(b)
    okc = dialog_click("确定", 0.4)
    c.ok("点击确定提交创建", okc)
    got = wait_until(lambda: any("云沙盒已创建" in t for t in toasts(b)), timeout=25, interval=0.35)
    c.ok("创建成功 toast", bool(got), "toasts=" + str(toasts(b)))
    c.ok("创建后弹窗关闭", wait_dialog_closed(b, 8))
    wait_until(lambda: any(SB_NAME in r for r in rows()), timeout=20, interval=0.4)
    time.sleep(0.5)
    row = next((r for r in rows() if SB_NAME in r), "")
    c.ok("新沙盒出现在列表且状态 running", bool(row) and "running" in row, row[:300])
    st_sb, items = api.get("/e2b/v2/sandboxes", headers={"X-SimpleBase-Project": P1})
    hit = next((it for it in (items if isinstance(items, list) else []) if (it.get("metadata") or {}).get("name") == SB_NAME), None)
    c.ok("后端沙盒 templateID 为所选 host", bool(hit) and hit.get("templateID") == "host", str(hit)[:260])
    c.obs("新沙盒行内容", row[:300])
    if not default_txt:
        c.obs("默认模板初始显示为空", "capabilities.default_template=base 不在 images=['host'] 选项中，初始下拉不显示已选值（提交仍用 base→host）；建议默认取 default_image 或加入 base 选项")
    c.shot("sb02-template")
    fx2 = load_fixtures(); fx2["sandbox3"] = {"name": SB_NAME}; save_fixtures(fx2)

print("DONE retest-sb02", SB_NAME)
