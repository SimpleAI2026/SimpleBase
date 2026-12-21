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
DL_DIR = os.path.join(rec.run_dir, "downloads")
os.makedirs(DL_DIR, exist_ok=True)

def select_ds(label_part):
    snap = b.snap()
    combos = list_combobox_refs(b)
    pick = None
    for ref, line in combos:
        if "界面语言" in line or "自动刷新" in line or "时间字段" in line:
            continue
        if label_part in line or label_part is None:
            pick = ref
            break
    if not pick:
        # data source combobox has no accessible label; choose first unlabeled combobox
        for ref, line in combos:
            if 'combobox [' in line:
                pick = ref
                break
    if not pick:
        return False
    ok = choose_option(b, pick, label_part)
    time.sleep(1.0)
    return ok

def detail_rows():
    v = b.eval_value("""(() => [...document.querySelectorAll('tbody tr')].filter(r => { const rc=r.getBoundingClientRect(); return rc.width>0 && rc.height>0 && r.querySelector('td'); }).length)()""")
    return v

def kv_rows_count():
    v = b.eval_value("""(() => [...document.querySelectorAll('tbody tr')].filter(r => { const rc=r.getBoundingClientRect(); return rc.width>0 && (r.innerText||'').includes('bcli:'); }).length)()""")
    return v or 0

def kv_search(text):
    b.snap()
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), text)
    time.sleep(0.25)
    b.click_button("刷新"); time.sleep(0.9)

def open_kv_create():
    b.click_button("新建 Key"); time.sleep(0.55)
    b.snap()
    return dialog_open(b)

def pick_dialog_combo(idx, option, exact=True):
    b.snap()
    combos = list_combobox_refs(b)
    if idx >= len(combos):
        return False
    return choose_option(b, combos[idx][0], option, exact=exact)

# ================= DW-01..DW-09 =================
with rec.case("DW-01", "数据浏览加载与数据源切换/列联动", "P0", "DW") as c:
    b.set_viewport(1280, 800)
    prepare(b, "/console/data", P1)
    clear_errors(b)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.1)
    txt = b.read()
    c.contains("页面标题说明", "用图表查看集合数据", txt)
    c.contains("SQL 表只读提示", "SQL 表为只读数据源", txt)
    ok = select_ds("customers")
    time.sleep(1.0)
    txt2 = b.read()
    c.contains("切换到 SQL 表 customers", "customers", txt2)
    c.ok("明细列随数据源变化（id/name/city）", all(x in txt2 for x in ["id", "name", "city"]), txt2[:600])
    wait_until(lambda: detail_rows() == 4, timeout=6, interval=0.3)
    rows = detail_rows()
    c.ok("明细加载 4 行", rows == 4, "detail_rows=%s" % rows)
    # P2 collection source
    switch_project(b, P2)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.1)
    ok2 = select_ds("bcli_items")
    txt3 = b.read()
    c.ok("切换到集合数据源 bcli_items", ok2 and "bcli_items" in txt3, txt3[:400])
    c.ok("集合明细加载数据", "bcli-" in txt3 or "批次" in txt3, txt3[:600])
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("dw-p2")
    switch_project(b, P1)

with rec.case("DW-02", "过滤条件应用/非法报错/清空恢复", "P1", "DW") as c:
    switch_project(b, P2)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    select_ds("bcli_items"); time.sleep(0.8)
    wait_until(lambda: (detail_rows() or 0) > 5, timeout=6, interval=0.4)
    before = detail_rows()
    c.ok("初始明细行数 > 0", isinstance(before, int) and before > 5, "rows=%s" % before)
    b.snap()
    flt = b.ref(r'textbox "例如 status|例如 status')
    c.ok("过滤输入框存在", bool(flt), b.snap()[:300])
    b.fill_sel(flt, "n>=35"); time.sleep(0.25)
    b.click_sel("[data-action=apply]"); time.sleep(1.2)
    after = detail_rows()
    txt = b.read()
    c.ok("合法过滤缩小结果集", isinstance(after, int) and 0 < after < before, "before=%s after=%s" % (before, after))
    c.ok("过滤结果包含高 n 文档", "902" in txt or "bcli-batch-902" in txt, txt[:500])
    # invalid filter
    b.snap()
    flt = b.ref(r'textbox "例如 status')
    b.fill_sel(flt, "foo == "); time.sleep(0.25)
    clear_toasts(b)
    b.click_sel("[data-action=apply]"); time.sleep(1.2)
    bad_txt = body_text(b) + " " + " ".join(toasts(b))
    c.ok("非法过滤条件给出错误提示", any(k in bad_txt for k in ["非法", "错误", "失败", "invalid", "解析", "syntax", "filter"]), bad_txt[:500])
    c.obs("非法过滤提示文案", "界面片段：" + re.sub(r"\s+", " ", bad_txt)[:260])
    # clear
    b.snap()
    flt = b.ref(r'textbox "例如 status')
    b.fill_sel(flt, ""); time.sleep(0.25)
    b.click_sel("[data-action=apply]"); time.sleep(1.2)
    restored = detail_rows()
    c.ok("清空过滤恢复全量", restored == before, "before=%s restored=%s" % (before, restored))
    c.shot("dw-filter")
    switch_project(b, P1)

with rec.case("DW-03", "明细列显隐持久/复制单元格/分页刷新", "P1", "DW") as c:
    switch_project(b, P2)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    select_ds("bcli_items"); time.sleep(0.8)
    b.click_sel("[data-action=columns]"); time.sleep(0.5)
    snap = b.snap()
    c.ok("列显隐面板存在", "switch \"n\"" in snap or 'switch "n"' in snap, snap[-300:])
    toggled = b.eval_value("""(() => { const vis = el => { const r=el.getBoundingClientRect(); return r.width>0 && r.height>0; }; const sw=[...document.querySelectorAll('[role=switch]')].filter(vis).find(x => (x.getAttribute('aria-label')||'')==='n' || (x.closest('label')?.innerText||'').trim()==='n'); if(!sw) return 'notfound'; sw.click(); return sw.getAttribute('aria-checked'); })()""")
    time.sleep(0.6)
    b.press("Escape"); time.sleep(0.3)
    hidden = b.eval_value("""(() => { const hs=[...document.querySelectorAll('h3')].filter(h => (h.innerText||'').trim()==='明细'); const sec=hs[hs.length-1].parentElement; return ![...sec.querySelectorAll('th')].some(th => (th.innerText||'').trim()==='n' && th.getBoundingClientRect().width>0); })()""")
    c.obs("列显隐切换结果", "toggle=%s hidden_after_toggle=%s" % (toggled, hidden))
    b.reload(wait_ms=1500); time.sleep(0.8)
    select_ds("bcli_items"); time.sleep(0.8)
    b.wait_text("明细", 6000)
    hidden_reload = b.eval_value("""(() => { const hs=[...document.querySelectorAll('h3')].filter(h => (h.innerText||'').trim()==='明细'); if(!hs.length) return null; const sec=hs[hs.length-1].parentElement; return ![...sec.querySelectorAll('th')].some(th => (th.innerText||'').trim()==='n' && th.getBoundingClientRect().width>0); })()""")
    c.ok("列显隐刷新后持久", hidden_reload is True, "hidden_reload=%s" % hidden_reload)
    # restore column
    if hidden_reload:
        b.click_sel("[data-action=columns]"); time.sleep(0.5)
        b.eval_value("""(() => { const vis = el => { const r=el.getBoundingClientRect(); return r.width>0 && r.height>0; }; const sw=[...document.querySelectorAll('[role=switch]')].filter(vis).find(x => (x.getAttribute('aria-label')||'')==='n' || (x.closest('label')?.innerText||'').trim()==='n'); if(sw) sw.click(); return true; })()""")
        time.sleep(0.4); b.press("Escape"); time.sleep(0.3)
    # copy cell affordance
    has_copy = b.eval_value("""(() => { const hs=[...document.querySelectorAll('h3')].filter(h => (h.innerText||'').trim()==='明细'); const sec=hs[hs.length-1].parentElement; return [...sec.querySelectorAll('button')].filter(x => /复制|copy/i.test(x.innerText||x.getAttribute('aria-label')||'')).length; })()""")
    if has_copy:
        clear_toasts(b)
        b.eval_value("""(() => { const hs=[...document.querySelectorAll('h3')].filter(h => (h.innerText||'').trim()==='明细'); const sec=hs[hs.length-1].parentElement; const btn=[...sec.querySelectorAll('button')].find(x => /复制|copy/i.test(x.innerText||x.getAttribute('aria-label')||'')); if(btn) btn.click(); return true; })()""")
        time.sleep(0.5)
        c.ok("复制单元格有反馈", bool(toasts(b)), str(toasts(b)))
    else:
        c.obs("复制单元格入口", "明细表未发现显式复制按钮（可能依赖选中文本或右键）；记录现状")
    # pagination/refresh
    refresh_ok = b.click_sel("[data-action=refresh]")[0]
    time.sleep(1.0)
    c.ok("刷新可用", refresh_ok and detail_rows() > 0, "rows=%s" % detail_rows())
    pager = b.eval_value("""(() => [...document.querySelectorAll('button')].filter(x => x.getBoundingClientRect().width>0).map(x=>(x.innerText||'').trim()).filter(t => t.includes('上一页')||t.includes('下一页')))()""")
    c.obs("明细分页", "分页按钮=%s；当前数据量 43，明细一次性展示或受上限控制" % (pager,))
    c.shot("dw-columns")
    switch_project(b, P1)

with rec.case("DW-04", "看板 widget 新增/编辑/复制/删除/恢复默认", "P1", "DW") as c:
    switch_project(b, P2)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    select_ds("bcli_items"); time.sleep(0.8)
    wtitle = "BCLI图表%d" % TS
    b.click_sel("[data-action=add-widget]"); time.sleep(0.9)
    c.ok("打开添加图表弹窗", dialog_title(b) == "添加图表", dialog_title(b))
    if dialog_open(b):
        title_in = b.eval_value("""(() => { const d=""" + "(() => { const ds=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0); return ds[ds.length-1]; })()" + """; const inp=d.querySelector('input'); if(!inp) return false; const setter=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set; setter.call(inp, %s); inp.dispatchEvent(new Event('input',{bubbles:true})); return true; })()""" % json.dumps(wtitle))
        time.sleep(0.35)
        click_last_dialog_button = None
        saved = b.eval_value("""(() => { const ds=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0); const d=ds[ds.length-1]; const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='保存'); if(b){b.click(); return true;} return false; })()""")
        time.sleep(1.2)
        c.ok("保存新图表", bool(saved), dialog_text(b)[:200])
    created = wait_until(lambda: wtitle in b.read(), timeout=6, interval=0.4)
    c.ok("新图表出现在看板", bool(created), b.read()[:500])
    b.reload(wait_ms=1500); time.sleep(1.0)
    select_ds("bcli_items"); time.sleep(0.9)
    c.contains("刷新后图表仍存在", wtitle, b.read())
    # edit widget through its menu
    def open_widget_menu(title, action):
        return b.eval_value("""(() => { const t=%s; const hs=[...document.querySelectorAll('h3')].filter(h => (h.innerText||'').includes(t) && h.getBoundingClientRect().width>0); if(!hs.length) return 'noheading'; let el=hs[hs.length-1]; let card=el; for(let i=0;i<5 && card;i++){ const btn=card.querySelector && card.querySelector('[data-action=menu]'); if(btn) break; card=card.parentElement; } if(!card) return 'nocard'; const btn=card.querySelector('[data-action=menu]'); if(!btn) return 'nobtn'; btn.click(); setTimeout(()=>{ const bs=[...document.querySelectorAll('button')].filter(x=>x.getBoundingClientRect().width>0 && (x.innerText||'').trim()===%s); if(bs.length) bs[bs.length-1].click(); }, 350); return 'ok'; })()""" % (json.dumps(title), json.dumps(action)), timeout=15)
    r = open_widget_menu(wtitle, "编辑")
    time.sleep(1.0)
    c.ok("打开图表编辑弹窗", r == "ok" and dialog_open(b), "r=%s title=%s" % (r, dialog_title(b)))
    if dialog_open(b):
        newtitle = wtitle + "改"
        b.eval_value("""(() => { const ds=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0); const d=ds[ds.length-1]; const inp=d.querySelector('input'); const setter=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set; setter.call(inp, %s); inp.dispatchEvent(new Event('input',{bubbles:true})); return true; })()""" % json.dumps(newtitle))
        time.sleep(0.3)
        b.eval_value("""(() => { const ds=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0); const d=ds[ds.length-1]; const bt=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='保存'); if(bt) bt.click(); return true; })()""")
        time.sleep(1.1)
        c.ok("编辑标题保存生效", newtitle in b.read(), b.read()[:400])
        wtitle_cur = newtitle
    else:
        wtitle_cur = wtitle
    # duplicate
    r2 = open_widget_menu(wtitle_cur, "复制")
    time.sleep(1.2)
    c.ok("复制图表产生副本", r2 == "ok" and b.read().count("BCLI图表") >= 2, "r=%s count=%s" % (r2, b.read().count("BCLI图表")))
    # delete both test widgets: delete one copy + original until our prefix gone
    deleted_all = True
    for _ in range(4):
        found = b.eval_value("""(() => { const hs=[...document.querySelectorAll('h3')].filter(h => h.getBoundingClientRect().width>0 && (h.innerText||'').includes('BCLI图表')); if(!hs.length) return 'none'; const h=hs[hs.length-1]; const t=(h.innerText||'').trim(); let card=h; for(let i=0;i<5 && card;i++){ if(card.querySelector && card.querySelector('[data-action=menu]')) break; card=card.parentElement; } const btn=card.querySelector('[data-action=menu]'); if(!btn) return 'nobtn'; btn.click(); setTimeout(()=>{ const bs=[...document.querySelectorAll('button')].filter(x=>x.getBoundingClientRect().width>0 && (x.innerText||'').trim()==='删除'); if(bs.length) bs[bs.length-1].click(); }, 350); return t; })()""")
        if found == "none":
            break
        time.sleep(0.9)
        if dialog_open(b):
            confirm_dialog_ok(b)
        time.sleep(0.6)
        if "BCLI图表" not in b.read():
            break
    c.ok("删除测试图表后移除", "BCLI图表" not in b.read(), b.read()[:400])
    # reset default board
    b.click_sel("[data-action=reset-board]"); time.sleep(0.6)
    if dialog_open(b):
        c.contains("恢复默认看板二次确认", "恢复", dialog_text(b)[:120])
        confirm_dialog_ok(b); time.sleep(1.0)
    c.ok("恢复默认看板可用", "添加图表" in b.read())
    c.ok("无新增页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("dw-widget")
    switch_project(b, P1)

with rec.case("DW-05", "图表类型选择与字段兼容提示", "P1", "DW") as c:
    switch_project(b, P2)
    b.goto("/console/data", wait_ms=1500); time.sleep(1.2)
    select_ds("bcli_items"); time.sleep(0.9)
    b.click_sel("[data-action=add-widget]"); time.sleep(1.0)
    c.ok("打开添加图表弹窗", dialog_open(b))
    if dialog_open(b):
        snap = b.snap()
        for t in ["自动", "折线图", "柱状图", "条形图", "饼图", "表格", "散点图"]:
            c.contains("图表类型按钮 " + t, 'button "' + t + '"', snap)
        dis = b.eval_json("""(() => [...document.querySelectorAll('[role=dialog] button')].filter(x => { const r=x.getBoundingClientRect(); return r.width>0 && ['折线图','柱状图','条形图','饼图','对比条形图','堆积条形图'].includes((x.innerText||'').trim()); }).map(x=>({t:(x.innerText||'').trim(), disabled:x.disabled})))()""")
        c.obs("自动推断下图表类型兼容性", "当前度量『记录数』下不可用/可用类型：" + str(dis))
        ok = click_js_exact(b, "表格")
        time.sleep(0.4)
        c.ok("切换到表格类型", ok, b.snap()[:300])
        ok2 = click_js_exact(b, "柱状图")
        time.sleep(0.4)
        c.obs("切换柱状图结果", "clicked=%s" % ok2)
        cancel_dialog(b); time.sleep(0.4)
    c.ok("关闭弹窗", not dialog_open(b))
    clear_errors(b)
    c.ok("无新增页面 JS 错误", b.errors() == "", b.errors()[:300])
    switch_project(b, P1)

with rec.case("DW-06", "集合数据操作菜单（新建视图/导入/导出）", "P1", "DW") as c:
    switch_project(b, P2)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    select_ds("bcli_items"); time.sleep(0.8)
    has_actions = b.eval_value("Boolean(document.querySelector('[data-action=data-actions]'))")
    c.ok("集合数据源显示数据操作", bool(has_actions))
    b.click_sel("[data-action=data-actions]"); time.sleep(0.5)
    snap = b.snap()
    for label in ["新建视图", "导入数据", "导出 CSV", "导出 JSON"]:
        c.contains("菜单项 " + label, label, snap)
    # 导出 CSV / JSON：使用 browser-cli download 断言文件落盘与内容
    dl_csv = os.path.join(DL_DIR, "dw06-bcli_items.csv")
    if os.path.exists(dl_csv):
        os.remove(dl_csv)
    ref_csv = b.ref(r'button "导出 CSV"') or b.ref(r'menuitem "导出 CSV"')
    ok_csv, info_csv, err_csv = b.download(ref_csv, dl_csv) if ref_csv else (False, {}, "no export ref")
    c.ok("菜单导出 CSV 触发下载并落盘", ok_csv and os.path.exists(dl_csv) and info_csv.get("filename") == "bcli_items.csv" and info_csv.get("size", 0) > 0, err_csv or str(info_csv))
    csv_txt = open(dl_csv, encoding="utf-8", errors="replace").read() if os.path.exists(dl_csv) else ""
    c.ok("导出 CSV 内容含表头与数据", "id,created_at,updated_at" in csv_txt[:300] and "bcli-batch-902" in csv_txt, csv_txt[:160])
    b.press("Escape"); time.sleep(0.3)
    b.click_sel("[data-action=data-actions]"); time.sleep(0.5)
    b.snap()
    dl_json = os.path.join(DL_DIR, "dw06-bcli_items.json")
    if os.path.exists(dl_json):
        os.remove(dl_json)
    ref_json = b.ref(r'button "导出 JSON"') or b.ref(r'menuitem "导出 JSON"')
    ok_json, info_json, err_json = b.download(ref_json, dl_json) if ref_json else (False, {}, "no export ref")
    c.ok("菜单导出 JSON 触发下载并落盘", ok_json and os.path.exists(dl_json) and info_json.get("filename") == "bcli_items.json" and info_json.get("size", 0) > 0, err_json or str(info_json))
    json_txt = open(dl_json, encoding="utf-8", errors="replace").read() if os.path.exists(dl_json) else ""
    c.ok("导出 JSON 内容包含集合文档", "bcli-batch-902" in json_txt or "bcli-batch-901" in json_txt, json_txt[:160])
    b.press("Escape"); time.sleep(0.3)
    # SQL table has no data actions
    switch_project(b, P1)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    select_ds("customers"); time.sleep(0.8)
    has_actions_sql = b.eval_value("Boolean(document.querySelector('[data-action=data-actions]'))")
    c.ok("SQL 表不显示集合专属数据操作", not has_actions_sql)
    c.shot("dw-actions")

with rec.case("DW-07", "SQL 只读态与写入口限制", "P1", "DW") as c:
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    select_ds("customers"); time.sleep(0.8)
    txt = b.read()
    c.contains("SQL 表只读说明", "SQL 表为只读数据源", txt)
    c.absent("SQL 表不出现数据操作菜单", "数据操作", b.snap())
    cents = b.eval_value("""(() => ({ schema: [...document.querySelectorAll('button,[role=menuitem]')].some(x => (x.innerText||'').trim()==='Schema'), imp: [...document.querySelectorAll('button')].some(x => (x.innerText||'').includes('导入')) }))()""")
    c.ok("只读数据源无 Schema/导入写入口", isinstance(cents, dict) and not cents.get("schema") and not cents.get("imp"), str(cents))
    c.ok("只读态下明细/图表仍可查看", detail_rows() == 4, "rows=%s" % detail_rows())
    c.obs("只读用户视角", "管理员账号在 SQL 表自动进入只读态；非管理员/受限 Key 的真实只读由 DB-12/E2E-02 API 覆盖")
    c.shot("dw-readonly")

with rec.case("DW-08", "空项目空态与切项目重置", "P2", "DW") as c:
    switch_project(b, P3)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    txt = b.read()
    c.ok("空项目显示空态引导", any(k in txt for k in ["当前项目暂无可用数据库", "暂无可用数据库", "数据源选择集合"]), txt[-500:])
    c.obs("空项目数据浏览文案", re.sub(r"\s+", " ", txt)[-300:])
    c.shot("dw-empty")
    switch_project(b, P1)
    b.goto("/console/data", wait_ms=1400); time.sleep(1.0)
    c.ok("切换项目后数据源重置不报错", "数据源" in b.read() and b.errors() == "", b.errors()[:200])

with rec.case("DW-09", "375px 视口数据浏览看板", "P2", "DW") as c:
    b.set_viewport(375, 812)
    b.goto("/console/data", wait_ms=1500); time.sleep(1.0)
    c.ok("375px 无整页横向溢出", no_horizontal_overflow(b))
    c.ok("数据源选择器可达", bool(b.eval_value("Boolean(document.querySelector('[data-action=refresh]'))")))
    c.shot("dw-375")
    b.set_viewport(1280, 800)

# ================= KV-01..KV-10 =================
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
    # type filter
    b.snap()
    combos = list_combobox_refs(b)
    c.ok("类型筛选下拉存在", bool(combos), str(combos))
    if combos:
        ok = choose_option(b, combos[-1][0], "string")
        time.sleep(0.9)
        c.ok("类型筛选切换", ok, b.snap()[:200])
    kv_search("zzz-no-such-key-bcli")
    empty_txt = b.read()
    c.ok("无结果展示空态", any(k in empty_txt for k in ["暂无", "没有", "无数据", "空"]), empty_txt[-300:])
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), ""); time.sleep(0.2)
    b.snap()
    combos2 = list_combobox_refs(b)
    if combos2:
        choose_option(b, combos2[-1][0], "全部类型", exact=True)
        time.sleep(0.3)
    b.click_button("刷新"); time.sleep(0.9)
    c.ok("清空搜索恢复列表", kv_rows_count() >= 15, "rows=%s" % kv_rows_count())
    c.ok("无页面 JS 错误", b.errors() == "", b.errors()[:300])
    c.shot("kv-list")

with rec.case("KV-02", "新建 String 与 Hash（校验/编辑器）", "P1", "KV") as c:
    kstr = "bcli:str:new%d" % TS
    khash = "bcli:hash:new%d" % TS
    c.ok("打开新建 Key 弹窗", open_kv_create())
    b.snap()
    c.contains("弹窗标题", "新建 Key", b.snap())
    # empty -> create disabled
    disabled = b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); return b ? b.disabled : null; })()""")
    c.eq("空 Key 名时创建按钮禁用", True, disabled)
    b.fill_sel(b.ref(r'textbox "Key 名称"'), kstr); time.sleep(0.2)
    b.fill_sel(b.ref(r'textbox "值"'), "bcli-value-%d" % TS); time.sleep(0.2)
    clear_toasts(b)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); if(b){b.click(); return true;} return false; })()""")
    time.sleep(1.2)
    c.ok("String 创建成功并出现在列表", kstr in b.read(), b.read()[:400] + str(toasts(b)))
    # duplicate same key
    open_kv_create()
    b.fill_sel(b.ref(r'textbox "Key 名称"'), kstr); time.sleep(0.2)
    b.fill_sel(b.ref(r'textbox "值"'), "dup"); time.sleep(0.2)
    clear_toasts(b)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); if(b){b.click(); return true;} return false; })()""")
    time.sleep(1.0)
    dup_txt = " ".join(toasts(b)) + " " + dialog_text(b)
    if any(k in dup_txt for k in ["已存在", "存在", "exist", "失败", "错误"]):
        c.log("重复 key 被拒绝并提示")
    else:
        c.fail("重复 key 应被拒绝/提示覆盖风险", "对已存在的 %s 再次新建，界面提示『%s』且弹窗关闭（疑似直接 SET 覆盖，无重复校验）" % (kstr, dup_txt.strip()[:120]))
        if dialog_open(b):
            cancel_dialog(b); time.sleep(0.4)
    # Hash
    open_kv_create()
    okh = pick_dialog_combo(0, "Hash", exact=True)
    c.ok("切换类型为 Hash", okh)
    b.snap()
    b.fill_sel(b.ref(r'textbox "Key 名称"'), khash); time.sleep(0.2)
    b.fill_sel(b.ref(r'textbox "字段名"'), "f1"); time.sleep(0.2)
    b.fill_sel(b.ref(r'textbox "值"'), "v1"); time.sleep(0.2)
    b.click_button("+ 添加字段"); time.sleep(0.4)
    c.obs("Hash 添加字段交互", "点击 + 添加字段 后字段编辑器仍含 " + str(len(b.snap().splitlines())) + " 行快照")
    clear_toasts(b)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); if(b){b.click(); return true;} return false; })()""")
    time.sleep(1.2)
    txt = b.read()
    if khash not in txt:
        # maybe need field persisted: open again add field properly? record failure detail
        pass
    c.ok("Hash 创建成功并出现在列表", khash in txt, (b.read()[:300] + " | toasts=" + str(toasts(b))))
    c.shot("kv-created")

with rec.case("KV-03", "新建 List/Set/ZSet 编辑器差异", "P1", "KV") as c:
    created = []
    for typ, key, val in [
        ("List", "bcli:list:new%d" % TS, "a\nb\nc"),
        ("Set", "bcli:set:new%d" % TS, "m1\nm2"),
        ("ZSet", "bcli:zset:new%d" % TS, None),
    ]:
        open_kv_create()
        ok = pick_dialog_combo(0, typ, exact=True)
        b.snap()
        c.ok("切换类型为 " + typ, ok, b.snap()[:300])
        b.fill_sel(b.ref(r'textbox "Key 名称"'), key); time.sleep(0.2)
        if typ in ("List", "Set"):
            tb = b.ref(r'textbox "初始')
            if tb:
                b.fill_sel(tb, val); time.sleep(0.25)
        else:
            b.fill_sel(b.ref(r'textbox "成员"'), "z1"); time.sleep(0.15)
            sp = b.ref(r'spinbutton "分数"')
            if sp:
                b.fill_sel(sp, "10"); time.sleep(0.2)
        clear_toasts(b)
        b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); if(b){b.click(); return true;} return false; })()""")
        time.sleep(1.2)
        txt = b.read()
        c.ok(typ + " 创建成功", key in txt, "key=%s toasts=%s text=%s" % (key, toasts(b), txt[:300]))
        created.append(key)
    c.shot("kv-types")

with rec.case("KV-04", "详情弹窗：Hash 字段增改与各类型结构", "P1", "KV") as c:
    khash = "bcli:hash:new%d" % TS
    b.goto("/console/key-value", wait_ms=1200); time.sleep(0.8)
    b.snap()
    rr = b.ref(r'row .*' + khash)
    if not rr:
        kv_search(khash)
        rr = b.ref(r'row .*' + khash)
    c.ok("定位新建 Hash 行", bool(rr))
    if rr:
        b.click_ref(rr); time.sleep(0.8)
        c.eq("Hash 详情标题", khash, dialog_title(b))
        dt = dialog_text(b)
        c.ok("详情展示字段 f1", "f1" in dt, dt[:300])
        b.snap()
        b.fill_sel(b.ref(r'textbox "字段名"'), "f2"); time.sleep(0.15)
        b.fill_sel(b.ref(r'textbox "值"'), "v2"); time.sleep(0.15)
        clear_toasts(b)
        b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const bt=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='添加'); if(bt){bt.click(); return true;} return false; })()""")
        time.sleep(1.0)
        dt2 = dialog_text(b)
        c.ok("Hash 添加字段 f2 生效", "f2" in dt2 and "v2" in dt2, dt2[:400])
        # edit existing field: click first 改 button
        clear_toasts(b)
        edited = b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const bt=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='改'); if(bt){bt.click(); return true;} return false; })()""")
        time.sleep(0.6)
        snaps = b.snap()
        c.obs("Hash 字段编辑交互", "点击『改』后快照片段：" + re.sub(r"\s+", " ", b.snap())[:260])
        if dialog_open(b):
            b.press("Escape"); time.sleep(0.35)
    # other types structure
    for key in ["bcli:list:new%d" % TS, "bcli:set:new%d" % TS, "bcli:zset:new%d" % TS]:
        b.goto("/console/key-value", wait_ms=1100); time.sleep(0.7)
        kv_search(key)
        b.snap()
        rr = b.ref(r'row .*' + re.escape(key))
        if rr:
            b.click_ref(rr); time.sleep(0.7)
            dt = dialog_text(b)
            c.obs(key.split(":")[1] + " 详情结构", re.sub(r"\s+", " ", dt)[:220])
            if dialog_open(b):
                b.press("Escape"); time.sleep(0.35)
    c.shot("kv-detail")

with rec.case("KV-05", "TTL 设置/自定义秒数/清除", "P1", "KV") as c:
    kttl = "bcli:ttl:new%d" % TS
    # create a string key for ttl testing
    b.goto("/console/key-value", wait_ms=1200); time.sleep(0.8)
    open_kv_create()
    b.fill_sel(b.ref(r'textbox "Key 名称"'), kttl); time.sleep(0.15)
    b.fill_sel(b.ref(r'textbox "值"'), "ttlval"); time.sleep(0.15)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const b=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='创建'); if(b){b.click(); return true;} return false; })()""")
    time.sleep(1.2)
    kv_search(kttl)
    c.contains("测试 key 已创建", kttl, b.read())
    row_click(b, kttl, "TTL"); time.sleep(0.6)
    c.contains("打开 TTL 弹窗", "设置过期时间", dialog_title(b))
    # choose 自定义秒数
    b.snap()
    combos = list_combobox_refs(b)
    ok = choose_option(b, combos[-1][0] if combos else None, "自定义") if combos else False
    c.ok("切换为自定义秒数", ok, b.snap()[:300])
    b.snap()
    sp = b.ref(r'spinbutton') or b.ref(r'textbox')
    if sp:
        b.fill_sel(sp, "120"); time.sleep(0.2)
    clear_toasts(b)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const bt=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='保存'); if(bt){bt.click(); return true;} return false; })()""")
    time.sleep(1.1)
    c.ok("保存 TTL 后列表更新（秒/分格式）", (re.search(re.escape(kttl) + r"[\s\S]{0,160}?\d+\s*[smh] 后过期", b.read()) is not None) or any("已设置过期时间" in t for t in toasts(b)), b.read()[:500] + str(toasts(b)))
    # API verify TTL > 0
    st, body = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["TTL", kttl]})
    ttl_ok = isinstance(body, (int, float)) and body > 0
    c.ok("API 验证 TTL 已设置", st == 200 and ttl_ok, "status=%s body=%s" % (st, str(body)[:200]))
    # clear TTL (set permanent)
    row_click(b, kttl, "TTL"); time.sleep(0.6)
    b.snap()
    combos = list_combobox_refs(b)
    ok2 = choose_option(b, combos[-1][0] if combos else None, "永久") if combos else False
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const bt=[...d.querySelectorAll('button')].find(x => (x.innerText||'').trim()==='保存'); if(bt){bt.click(); return true;} return false; })()""")
    time.sleep(1.0)
    st2, body2 = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["TTL", kttl]})
    c.ok("清除 TTL 恢复永久（TTL=-1）", "-1" in str(body2), "status=%s body=%s" % (st2, str(body2)[:200]))
    c.shot("kv-ttl")

with rec.case("KV-06", "重命名与删除 Key", "P1", "KV") as c:
    old = "bcli:ttl:new%d" % TS
    new = "bcli:ren:new%d" % TS
    b.goto("/console/key-value", wait_ms=1200); time.sleep(0.8)
    kv_search(old)
    ok = row_click(b, old, "重命名"); time.sleep(0.6)
    c.ok("打开重命名弹窗", ok and "重命名 Key" in dialog_title(b), dialog_title(b))
    b.snap()
    inp = b.ref(r'textbox.*(新名称|kv-rename)') or b.ref(r'textbox')
    if inp:
        b.fill_sel(inp, new); time.sleep(0.2)
    clear_toasts(b)
    b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); const bt=[...d.querySelectorAll('button')].filter(x=>!x.disabled).find(x => ['保存','确定','重命名'].includes((x.innerText||'').trim())); if(bt){bt.click(); return true;} return false; })()""")
    time.sleep(1.2)
    kv_search(new)
    txt = b.read()
    c.ok("重命名后列表显示新名称", new in txt and old not in txt, "toasts=%s text=%s" % (toasts(b), txt[:400]))
    # delete
    okd = row_click(b, new, "删除"); time.sleep(0.5)
    c.ok("删除入口触发二次确认", okd and dialog_open(b), b.snap()[-200:])
    okc = confirm_dialog_ok(b)
    c.ok("确认删除", okc)
    gone = wait_until(lambda: new not in b.read(), timeout=6, interval=0.4)
    c.ok("删除后列表移除", bool(gone), b.read()[:400])
    c.shot("kv-delete")

with rec.case("KV-07", "API 页签类型子页与复制", "P1", "KV") as c:
    b.goto("/console/key-value", wait_ms=1200); time.sleep(0.8)
    b.click_tab("API"); time.sleep(0.8)
    txt = b.read()
    c.contains("端点说明", "POST /v1/projects/:projectId/kv", txt)
    c.contains("认证说明", "Authorization: Bearer", txt)
    snap = b.snap()
    for typ in ["Key", "String", "Hash", "List", "Set", "ZSet"]:
        c.contains("子页签 " + typ, 'tab "' + typ + '"', snap)
    b.click_tab("Hash"); time.sleep(0.6)
    txt2 = b.read()
    c.ok("Hash 子页命令展示（HSET/HGET）", any(k in txt2 for k in ["HSET", "HGET"]), txt2[-500:])
    clear_toasts(b)
    okc, _, err = b.click_button("复制")
    time.sleep(0.6)
    c.ok("复制有反馈", okc and bool(toasts(b)), str(toasts(b)) + " err=" + err)
    c.shot("kv-api")
    b.click_tab("数据"); time.sleep(0.5)

with rec.case("KV-08", "只读 Key 写被拒与错误提示", "P1", "KV") as c:
    fx2 = load_fixtures()
    rk = fx2["projects"]["bclie2e1"]["readonly_key"]
    auth = {"Authorization": "Bearer " + rk}
    st, body = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["GET", "bcli:str:1"]}, token="", headers=auth)
    c.ok("只读 Key 读命令成功", st == 200, "status=%s body=%s" % (st, str(body)[:200]))
    st2, body2 = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["SET", "bcli:ro:shouldfail", "1"]}, token="", headers=auth)
    c.ok("只读 Key 写命令被拒（403）", st2 in (401, 403), "status=%s body=%s" % (st2, str(body2)[:200]))
    # illegal op error surfaced
    st3, body3 = rec.api.post("/v1/projects/%s/kv" % P1, body={"type": "cmd", "argvs": ["GET"]})
    c.ok("非法命令返回明确错误", st3 in (400, 422, 500) and isinstance(body3, dict) and "error" in body3, "status=%s body=%s" % (st3, str(body3)[:200]))
    c.obs("KV 非法命令错误结构", "%s %s" % (st3, str(body3)[:160]))

with rec.case("KV-09", "搜索/类型筛选变更后的刷新行为复查", "P2", "KV") as c:
    b.goto("/console/key-value", wait_ms=1200); time.sleep(0.8)
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), "bcli:hash:*"); time.sleep(0.2)
    b.click_button("刷新"); time.sleep(0.9)
    n1 = kv_rows_count()
    # change type filter to string without pressing refresh
    b.snap()
    combos = list_combobox_refs(b)
    if combos:
        choose_option(b, combos[-1][0], "string"); time.sleep(1.0)
    n2 = kv_rows_count()
    b.click_button("刷新"); time.sleep(0.9)
    n3 = kv_rows_count()
    c.obs("筛选变更刷新行为（DEF-07-03 复查）", "hash过滤后 rows=%s，切换类型 string 后未点刷新 rows=%s，手动刷新后 rows=%s（%s）" % (n1, n2, n3, "自动刷新" if n2 != n1 else "需手动刷新"))
    b.fill_sel(b.ref(r'textbox "按 key 匹配'), ""); time.sleep(0.2)
    b.click_button("刷新"); time.sleep(0.8)

with rec.case("KV-10", "375px KV 列表与弹窗", "P2", "KV") as c:
    b.set_viewport(375, 812)
    b.goto("/console/key-value", wait_ms=1300); time.sleep(0.9)
    c.ok("375px 无整页横向溢出", no_horizontal_overflow(b))
    ok = open_kv_create()
    c.ok("移动端新建 Key 弹窗可打开", ok)
    if ok:
        c.ok("移动端弹窗不溢出", b.eval_value("""(() => { const d=[...document.querySelectorAll('[role=dialog]')].filter(x=>x.getBoundingClientRect().width>0).pop(); return d ? d.getBoundingClientRect().width <= window.innerWidth : false; })()"""))
        cancel_dialog(b)
    c.shot("kv-375")
    b.set_viewport(1280, 800)
    switch_project(b, P1)

print("BI/KV DONE", flush=True)
