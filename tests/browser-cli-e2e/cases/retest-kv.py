#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, save_fixtures, wait_until
from ui import *

rec = Recorder()
b = rec.browser
api = api_with_token(rec)
fx = load_fixtures()
TS = int(time.time()) % 100000
k1 = fx["projects"][P1]["full_key"]

def kv_rows_count():
    v = b.eval_value("""(() => [...document.querySelectorAll('tbody tr')].filter(r => { const rc=r.getBoundingClientRect(); return rc.width>0 && (r.innerText||'').includes('bcli:'); }).length)()""")
    return v or 0

def kv_search(text):
    b.snap()
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), text)
    time.sleep(0.25)
    b.click_button("刷新"); time.sleep(0.9)

with rec.case("KV-01", "KV 列表/通配搜索/类型筛选/空态/刷新", "P0", "KV") as c:
    b.set_viewport(1280, 800)
    prepare(b, "/console/key-value", P1)
    clear_errors(b)
    b.goto("/console/key-value", wait_ms=1400); time.sleep(1.0)
    txt = b.read()
    c.contains("页面说明", "Redis 语义", txt)
    for col in ["Key", "类型", "长度", "TTL", "操作"]:
        c.contains("表头 " + col, col, b.snap())
    total = kv_rows_count()
    c.ok("列表加载 bcli:* 数据", total >= 17, "rows=%s" % total)
    c.contains("列表包含 string/hash/list/set/zset", "bcli:zset:1", txt)
    kv_search("bcli:str:*")
    filtered = kv_rows_count()
    c.ok("通配搜索 bcli:str:* 生效", 0 < filtered <= 6, "rows=%s" % filtered)
    b.snap()
    combos = list_combobox_refs(b)
    c.ok("类型筛选下拉存在", bool(combos), str(combos))
    if combos:
        ok = choose_option(b, combos[-1][0], "string", exact=True)
        time.sleep(0.9)
        c.ok("类型筛选切换", ok, b.snap()[:200])
    kv_search("zzz-no-such-key-bcli")
    empty_txt = b.read()
    c.ok("无结果展示空态", any(k in empty_txt for k in ["暂无", "没有", "无数据", "空"]), empty_txt[-300:])
    b.snap()
    combos2 = list_combobox_refs(b)
    if combos2:
        ok_all = choose_option(b, combos2[-1][0], "全部类型", exact=True)
        time.sleep(0.4)
        c.ok("恢复全部类型筛选", ok_all, b.snap()[:200])
    b.snap()
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), ""); time.sleep(0.3)
    b.click_button("刷新"); time.sleep(1.0)
    rows_back = kv_rows_count()
    c.ok("清空搜索恢复列表", rows_back >= 15, "rows=%s" % rows_back)
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("kv-list")

with rec.case("KV-05", "TTL 设置/自定义秒数/清除", "P1", "KV") as c:
    kttl = "bcli:ttl:r%d" % TS
    b.goto("/console/key-value", wait_ms=1300); time.sleep(0.9)
    b.click_button("新建 Key"); time.sleep(0.6); b.snap()
    c.ok("打开新建 Key 弹窗", dialog_open(b), dialog_title(b))
    b.fill_sel(b.ref(r'textbox "Key 名称"'), kttl); time.sleep(0.2)
    b.fill_sel(b.ref(r'textbox "值"'), "ttlval"); time.sleep(0.2)
    clear_toasts(b)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const x=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); if(x){x.click(); return true;} return false; })()""")
    time.sleep(1.2)
    c.ok("创建测试 key", kttl in b.read(), b.read()[:200])
    kv_search(kttl)
    ok = row_click(b, kttl, "TTL"); time.sleep(0.7)
    c.ok("打开 TTL 弹窗", ok and "设置过期时间" in dialog_title(b), dialog_title(b))
    b.snap()
    combos = list_combobox_refs(b)
    okm = choose_option(b, combos[-1][0] if combos else None, "自定义秒数", exact=True) if combos else False
    c.ok("切换为自定义秒数", okm, b.snap()[:300])
    b.snap()
    num = b.ref(r'spinbutton|textbox')
    if num:
        b.fill_sel(num, "120"); time.sleep(0.2)
    clear_toasts(b)
    ok, _, err = b.click_button("保存")
    time.sleep(1.2)
    c.ok("保存 TTL", ok and wait_dialog_closed(b, 4), err or b.snap()[:200])
    txt = b.read()
    c.ok("列表 TTL 列已更新", re.search(re.escape(kttl) + r"[\s\S]{0,160}?\d+\s*[smh] 后过期", txt) is not None, txt[:500])
    st, body = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["TTL", kttl]}, token=k1)
    c.ok("API 验证 TTL > 0", st == 200 and isinstance(body, (int, float)) and 0 < body <= 120, "status=%s body=%s" % (st, str(body)[:100]))
    # clear TTL
    ok = row_click(b, kttl, "TTL"); time.sleep(0.7)
    b.snap()
    combos = list_combobox_refs(b)
    okp = choose_option(b, combos[-1][0] if combos else None, "永久", exact=True) if combos else False
    c.ok("切换为永久", okp, b.snap()[:200])
    clear_toasts(b)
    b.click_button("保存"); time.sleep(1.1)
    st2, body2 = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["TTL", kttl]}, token=k1)
    c.ok("清除 TTL 恢复永久（TTL=-1）", st2 == 200 and body2 == -1, "status=%s body=%s" % (st2, str(body2)[:100]))
    c.shot("kv-ttl")

with rec.case("KV-06", "重命名与删除 Key", "P1", "KV") as c:
    old = "bcli:renold:r%d" % TS
    new = "bcli:ren:r%d" % TS
    rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["SET", old, "v"]}, token=k1)
    b.goto("/console/key-value", wait_ms=1300); time.sleep(0.9)
    kv_search(old)
    ok = row_click(b, old, "重命名"); time.sleep(0.7)
    c.ok("打开重命名弹窗", ok and "重命名 Key" in dialog_title(b), dialog_title(b))
    b.snap()
    inp = b.ref(r'textbox "新名称"') or b.ref(r'textbox')
    if inp:
        b.fill_sel(inp, new); time.sleep(0.25)
    c.eq("弹窗输入框值已更新", new, b.eval_value("document.querySelector('#kv-rename')?.value || ''"))
    clear_toasts(b)
    okb, _, err = b.click_button("确定")
    time.sleep(1.2)
    c.ok("提交重命名", okb, err)
    c.ok("重命名有成功反馈", bool(wait_until(lambda: any("已重命名" in t for t in toasts(b)), timeout=4)), str(toasts(b)))
    b.snap()
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), ""); time.sleep(0.25)
    b.click_button("刷新"); time.sleep(0.9)
    txt = b.read()
    c.ok("重命名后列表显示新名称", new in txt and old not in txt, "toasts=%s text=%s" % (toasts(b), txt[:400]))
    okd = row_click(b, new, "删除"); time.sleep(0.5)
    c.ok("删除入口触发二次确认", okd and dialog_open(b), b.snap()[-200:])
    okc = confirm_dialog_ok(b)
    c.ok("确认删除", okc)
    gone = wait_until(lambda: new not in b.read(), timeout=6, interval=0.4)
    c.ok("删除后列表移除", bool(gone), b.read()[:400])
    st, body = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["EXISTS", new]}, token=k1)
    c.ok("API 验证 key 已删除（EXISTS=0）", st == 200 and body == 0, "status=%s body=%s" % (st, str(body)))
    c.shot("kv-delete")
