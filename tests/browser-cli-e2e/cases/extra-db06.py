#!/usr/bin/env python3
import os, sys, re, time, json
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import Browser, Recorder, Api, load_fixtures, wait_until
from ui import *

rec = Recorder(); b = rec.browser; api = api_with_token(rec); fx = load_fixtures()
P2 = "bclie2e2"; P2_ID = fx["projects"]["bclie2e2"]["db_id"]

with rec.case("DB-06", "集合库列表/展开/文档列表与分页", "P1", "DB") as c:
    clear_errors(b)
    prepare(b, "/console/databases", P2)
    b.goto("/console/databases", wait_ms=1000); time.sleep(0.5)
    snap = b.snap(); txt = b.read()
    c.contains("集合库行", "bcli_docs", txt)
    c.contains("集合库类型", "集合", txt)
    c.ok("集合库不显示新建表", "新建表" not in txt)
    b.click_button("查看数据 bcli_docs 的数据"); time.sleep(0.9)
    b.wait_text("bcli_items", 6000)
    txt2 = b.read()
    for k in ["集合文档", "bcli_items", "bcli_notes", "未注册", "编辑 Schema"]:
        c.contains("集合面板 " + k, k, txt2)
    st_c, cols_c = api.get("/v1/projects/%s/databases/%s/data/collections" % (P2, P2_ID))
    info = next((x for x in cols_c.get("items", []) if x.get("name") == "bcli_items"), {})
    fc, dc = info.get("field_count"), info.get("document_count")
    cells = b.eval_json("""(() => { const vis = el => { const r=el.getBoundingClientRect(); return r.width>0 && r.height>0; }; const row=[...document.querySelectorAll('tr')].filter(vis).find(r => { const tds=[...r.querySelectorAll('td')]; return tds.length>2 && tds[0].innerText.trim()==='bcli_items'; }); return row ? [...row.querySelectorAll('td')].map(td=>td.innerText.trim()) : null; })()""")
    c.ok("bcli_items 字段数与文档数与 API 一致", isinstance(cells, list) and len(cells) >= 3 and cells[1] == str(fc) and cells[2] == str(dc), "api=(%s,%s) ui=%s" % (fc, dc, cells))
    row_click(b, "bcli_items", "查看数据"); time.sleep(0.9)
    c.eq("文档弹窗标题", "bcli_items 的文档", dialog_title(b))
    dt = dialog_text(b)
    c.ok("文档列表加载（多行）", "批次" in dt, dt[:300])
    c.obs("文档总数展示", "弹窗文本尾部：" + dt[-160:])
    pager = b.eval_value("""(() => { const d=document.querySelector('[role=dialog]'); if(!d) return null; const bs=[...d.querySelectorAll('button')].map(x=>(x.innerText||'').trim()); return bs.filter(t => t.includes('上一页')||t.includes('下一页')|| /^[0-9]+$/.test(t)); })()""")
    c.obs("文档分页控件", "分页按钮=" + str(pager))
    clear_toasts(b)
    b.click_button("刷新"); time.sleep(0.8)
    c.ok("刷新文档列表后仍有数据", "批次" in dialog_text(b))
    b.press("Escape"); time.sleep(0.3)
    c.ok("无新增页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("db-collections")
print("DB06 DONE", flush=True)
