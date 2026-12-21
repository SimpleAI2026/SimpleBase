#!/usr/bin/env python3
import os, sys, json, re, collections, datetime
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from bcli import load_fixtures, Api

RUN_DIR = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "report", "run-20261220-2232")
SRC = os.path.join(RUN_DIR, "results.jsonl")

last = {}
for line in open(SRC, encoding="utf-8"):
    d = json.loads(line)
    last[d["id"]] = d
items = [last[k] for k in sorted(last.keys())]
with open(os.path.join(RUN_DIR, "results.final.jsonl"), "w", encoding="utf-8") as f:
    for d in items:
        f.write(json.dumps(d, ensure_ascii=False) + "\n")
with open(os.path.join(RUN_DIR, "results.final.json"), "w", encoding="utf-8") as f:
    json.dump(items, f, ensure_ascii=False, indent=1)

# ---------- observations.md ----------
def esc(s):
    return (s or "").replace("\n", " ").replace("|", "\\|").strip()

obs_rows = []
for d in items:
    for s in d["steps"]:
        if s["status"] == "observation":
            detail = s.get("detail") or ""
            if len(detail) > 700:
                detail = detail[:700] + "…"
            obs_rows.append((d["id"], s["name"], esc(detail)))

obs_md = []
obs_md.append("# 观察项 / 设计差异 / 环境说明（observations）")
obs_md.append("")
obs_md.append("> 来源：去重后的 %d 条最终结果（`report/run-20261220-2232/results.final.jsonl`）中的 `observation` 步骤，共 %d 条。" % (len(items), len(obs_rows)))
obs_md.append(">")
obs_md.append("> **阅读说明**：部分 observation 文本继承自主回归脚本（`cases/*.py`）的旧描述，能力相关结论请以本轮实测为准：")
obs_md.append("> - `S3-04` / `S3-07` 中「browser-cli clipboard read/write 不可用 / NotAllowedError」为旧 fallback 文案；主脚本仍用 `pbpaste` 验证。新版 CLI 的 `clipboard read/write` 带用户手势与权限授予，已在本轮 `API-03` / `API-07` 中实测读取到完整剪贴板内容。")
obs_md.append("> - `LG-04` / `DW-06` 中「browser-cli 未提供下载事件/文件产物断言接口」为旧文案；新版已提供 `download` / `wait --download`（返回 path/filename/size），但主脚本未改造为使用该能力。")
obs_md.append("> - `CR-03` 的括注「需 blur/change 或 JS 输入事件」为旧脚本备注；本轮实测 `fill_sel` 后保存按钮已为 `disabled=False`，无需额外事件派发即可驱动模型。")
obs_md.append("> - `E2E-05` 中的截图路径为旧批次硬编码，本轮截图位于 `report/run-20261220-2232/screenshots/`；`E2E-06` 的数字是运行中快照，最终数据以 `leftover-data.md` 为准。")
obs_md.append("> - `A-19` 四态未构造、`A-17` 环境未启用 MCP 等环境限制见 `summary.md` / `defects.md`。")
obs_md.append("")
obs_md.append("| 用例 | 观察项 | 详情 |")
obs_md.append("|---|---|---|")
for cid, name, detail in obs_rows:
    obs_md.append("| %s | %s | %s |" % (cid, esc(name), detail))
obs_md.append("")
open(os.path.join(RUN_DIR, "observations.md"), "w", encoding="utf-8").write("\n".join(obs_md))

# ---------- screenshots-index.md ----------
shot_dir = os.path.join(RUN_DIR, "screenshots")
shots = sorted([f for f in os.listdir(shot_dir) if f.lower().endswith(".png")])
ids_by_len = sorted(last.keys(), key=len, reverse=True)
grouped = collections.defaultdict(list)
for f in shots:
    cid = "未归类"
    if f.startswith("e2e05-"):
        cid = "E2E-05"
    else:
        for i in ids_by_len:
            if f.startswith(i + "-"):
                cid = i
                break
    grouped[cid].append(f)

def shot_sort_key(cid):
    m = re.match(r"([A-Za-z]+)-(\d+)", cid)
    if m:
        return (m.group(1), int(m.group(2)))
    return (cid, 0)

shot_md = []
shot_md.append("# 截图与证据归档清单")
shot_md.append("")
shot_md.append("- 目录：`report/run-20261220-2232/screenshots/`（%d 张 PNG）" % len(shots))
shot_md.append("- 运行日志：`report/run-20261220-2232/*.log`（主回归 13 个脚本 + 重测脚本日志）")
shot_md.append("- 说明：`e2e05-*` 为 E2E-05 桌面/移动巡检基线截图，归入 E2E-05；同名用例的重测截图以最新文件覆盖或追加。")
shot_md.append("")
shot_md.append("## 按用例分组")
shot_md.append("")
shot_md.append("| 用例/前缀 | 数量 | 文件 |")
shot_md.append("|---|---:|---|")
for cid in sorted(grouped.keys(), key=shot_sort_key):
    fs = grouped[cid]
    names = ", ".join(x[:-4] for x in fs)
    shot_md.append("| %s | %d | %s |" % (cid, len(fs), names))
shot_md.append("")
open(os.path.join(RUN_DIR, "screenshots-index.md"), "w", encoding="utf-8").write("\n".join(shot_md))

# ---------- leftover-data.md ----------
fx = load_fixtures()
api = Api(base="http://127.0.0.1:8080")
api.token = fx.get("admin_token")
if api.get("/v1/auth/me")[0] != 200:
    api.login(fx["admin_user"], fx["admin_pass"])
FKEY = fx["projects"]["bclie2e1"]["full_key"]

def get(path, token=None, headers=None):
    st, body = api.get(path, token=token, headers=headers)
    return st, body

def norm_list(body, *keys):
    if isinstance(body, list):
        return body
    if isinstance(body, dict):
        for k in keys:
            v = body.get(k)
            if isinstance(v, list):
                return v
    return []

st, pb = get("/v1/projects")
projects = pb.get("projects") if isinstance(pb, dict) else []
st, ub = get("/v1/users?limit=100")
users = ub.get("users") if isinstance(ub, dict) else []

proj_info = {}
for p in projects:
    pid = p["id"]
    if pid == "sb-admin":
        continue
    info = {}
    st, b = get("/v1/projects/%s/databases" % pid); dbs = norm_list(b, "databases"); info["dbs"] = dbs
    st, b = get("/v1/projects/%s/gofunctions" % pid); info["fns"] = norm_list(b, "functions")
    st, b = get("/v1/projects/%s/function-triggers" % pid); info["trigs"] = norm_list(b, "items", "triggers")
    st, b = get("/v1/projects/%s/cron-jobs" % pid); info["crons"] = norm_list(b, "jobs")
    st, b = get("/v1/projects/%s/s3/objects" % pid); info["s3"] = norm_list(b, "objects", "items")
    st, b = get("/v1/projects/%s/api-keys" % pid); info["keys"] = norm_list(b, "keys")
    st, b = get("/v1/projects/%s/agent-threads?limit=100" % pid); info["threads"] = norm_list(b, "threads")
    st, b = get("/v1/projects/%s/agent-tags" % pid); info["tags"] = norm_list(b, "tags", "items")
    # collections for collection DBs
    cols = {}
    for db in info["dbs"]:
        if db.get("data_model") == "collection":
            st2, b2 = get("/v1/projects/%s/databases/%s/data/collections" % (pid, db["id"]), token=FKEY if pid == "bclie2e1" else None)
            cols[db["name"]] = norm_list(b2, "items", "collections")
    info["collections"] = cols
    # kv scan
    kv = []
    try:
        stk, bk = api.post("/v1/projects/%s/kv" % pid, {"type": "cmd", "argvs": ["SCAN", "0", "COUNT", "500"]}, token=FKEY if pid == "bclie2e1" else None)
        if stk == 200 and isinstance(bk, list) and len(bk) >= 2 and isinstance(bk[1], list):
            kv = bk[1]
    except Exception:
        pass
    info["kv"] = kv
    proj_info[pid] = info

# sandboxes
st, sbx = get("/e2b/v2/sandboxes", headers={"X-API-Key": FKEY, "X-SimpleBase-Project": "bclie2e1"})
sandboxes = sbx if isinstance(sbx, list) else []

L = []
now = datetime.datetime.now().strftime("%Y-%m-%d %H:%M")
L.append("# 遗留测试数据清单（未清理）")
L.append("")
L.append("- 批次：`run-20261220-2232`；测试日期：2026-12-20；清单生成时间：%s（本地时间）" % now)
L.append("- 策略：按已确认测试策略**不清理** `bcli_` / `bcli:` 前缀测试数据与 E2E 新项目，保留作为回归/缺陷证据。")
L.append("- 状态还原：LLM 设置已还原基线（`default_provider=""`、`default_model=""`、`base_url=""`、`has_api_key=false`、`max_tokens=1024`、`temperature=0.7`）；界面语言简体中文；主题浅色；当前项目 `bclie2e1`；超管已登录；自定义 MCP 为空（仅内置 simplebase）；备份未启用（`backup.enabled=false`）。")
L.append("- 本清单由测试结束时实时 API 查询生成；`E2E-06` 中的遗留数字是运行中快照，以本文件为准。")
L.append("")
L.append("## 1. 平台用户（共 %d 个，含 1 个内置超管）" % len(users))
L.append("")
L.append("| 用户名 | 角色 | 状态 | 用户 ID | 说明 |")
L.append("|---|---|---|---|---|")
notes = {
    "simplebase2026": "内置超管（口令未改）",
    "bcli_adm_78424": "US-01 测试用项目管理员",
    "bcli_usr_78424": "US-01/US-06 测试用普通用户/管理员（按脚本实际角色）",
    "bcli_user": "G/US 普通用户（个人项目自动创建）",
    "bcli_pw": "G-20 改密流程测试用户（已改回原口令）",
    "bcli_disabled": "G 用例禁用用户",
}
for u in sorted(users, key=lambda x: x.get("username", "")):
    L.append("| `%s` | %s | %s | %s | %s |" % (u.get("username"), u.get("role"), u.get("status"), u.get("id"), notes.get(u.get("username"), "")))
L.append("")
L.append("## 2. 项目总览（共 %d 个，含系统 `sb-admin`）" % len(projects))
L.append("")
L.append("| 项目 ID | 项目名 | 来源/说明 | 测试遗留资源摘要 |")
L.append("|---|---|---|---|")
prov = {
    "sb-admin": "系统管理项目",
    "bclie2e1": "E2E 主项目（seed.py 创建）",
    "bclie2e2": "E2E 集合项目（seed.py 创建）",
    "bclie2e3": "E2E 空项目（seed.py 创建）",
    "e2e80370": "E2E-01 重测通过新建项目",
    "bcliui02": "G-10 新建项目用例创建",
    "9ubzvsyr": "H-07 Starter 样例流程创建（bcli_starter_h07）",
    "5tsatty2": "初始/演示项目（仿 JD 购物商城，测试开始前已存在）",
    "ba078424": "US-01 管理员项目用例创建",
    "flf6pab3": "超管个人项目 myspace（初始自动创建）",
    "0p3aj0oc": "myspace 个人项目（G-11 等用户切换/登录场景产生）",
    "unudlso9": "myspace 个人项目（测试用户登录自动创建）",
    "p7b0ny6v": "myspace 个人项目（bcli_adm_78424 自动创建）",
    "26942ii2": "myspace 个人项目（测试用户登录自动创建）",
}
for p in sorted(projects, key=lambda x: x["id"]):
    pid = p["id"]
    if pid == "sb-admin":
        L.append("| `sb-admin` | admin | 系统管理项目 | — |")
        continue
    info = proj_info.get(pid, {})
    parts = []
    if info.get("dbs"):
        parts.append("DB: " + ", ".join(d.get("name", "") for d in info["dbs"]))
    if info.get("fns"):
        parts.append("云函数: " + ", ".join(f.get("name", "") for f in info["fns"]))
    if info.get("trigs"):
        parts.append("触发器: %d" % len(info["trigs"]))
    if info.get("crons"):
        parts.append("cron: %d" % len(info["crons"]))
    if info.get("s3"):
        parts.append("S3: %d" % len(info["s3"]))
    if info.get("keys"):
        parts.append("API Key: %d" % len(info["keys"]))
    if info.get("threads"):
        parts.append("会话: %d" % len(info["threads"]))
    if info.get("kv"):
        parts.append("KV: %d" % len(info["kv"]))
    if not parts:
        parts.append("无业务测试资源（默认 agents/tags 除外）")
    L.append("| `%s` | %s | %s | %s |" % (pid, p.get("name", ""), prov.get(pid, ""), "; ".join(parts)))
L.append("")

# 3.1 bclie2e1 detail
info1 = proj_info.get("bclie2e1", {})
L.append("## 3. 重点遗留资源明细")
L.append("")
L.append("### 3.1 bclie2e1（BCLI E2E 主项目）")
L.append("")
db1 = info1["dbs"][0] if info1.get("dbs") else {}
L.append("- **SQL 数据库**：`%s`（id `%s`，data_model=%s）" % (db1.get("name"), db1.get("id"), db1.get("data_model")))
st, sch = get("/v1/projects/bclie2e1/databases/%s/schema" % db1.get("id"))
tables = [t.get("name") for t in (sch.get("tables") if isinstance(sch, dict) else [])]
L.append("  - 表（%d）：%s" % (len(tables), ", ".join("`%s`" % t for t in tables)))
L.append("- **云函数**：%s" % ", ".join("%s（active v%s / latest v%s）" % (f.get("name"), f.get("active_version"), f.get("latest_version")) for f in info1.get("fns", [])))
L.append("- **触发器（%d）**：" % len(info1.get("trigs", [])))
for t in info1.get("trigs", []):
    L.append("  - `%s` kind=%s target=`%s` filter=`%s` func=`%s.%s` enabled=%s" % (t.get("id"), t.get("kind"), t.get("target") or "-", t.get("filter") or "-", t.get("func_file"), t.get("func_export"), str(t.get("enabled")).lower()))
L.append("- **定时任务（%d）**：" % len(info1.get("crons", [])))
for j in info1.get("crons", []):
    desc = ("：" + j.get("description")) if j.get("description") else ""
    L.append("  - `%s`（%s，enabled=%s）%s" % (j.get("name"), j.get("schedule_kind"), str(j.get("enabled")).lower(), desc))
s3objs = info1.get("s3", [])
L.append("- **S3 对象（%d）**：" % len(s3objs))
for o in s3objs:
    L.append("  - `%s`（%s bytes）" % (o.get("key"), o.get("size")))
kv1 = info1.get("kv", [])
L.append("- **KV（%d 个 key，SCAN 0 全量）**：%s" % (len(kv1), ", ".join("`%s`" % k for k in kv1)))
L.append("  - 备注：`bcli:renin:80514` → `bcli:renout:80514` 已在 KV-06 重测中删除；`bcli:renout:80406` 为重测首次尝试遗留（按策略保留）。")
L.append("- **自定义 MCP**：接口 `servers=[]`，仅内置 `simplebase`（A-17 增删改已清理干净）。")
tags = [t.get("name") for t in info1.get("tags", []) if str(t.get("id", "")).count("-") >= 4]
L.append("- **智能体标签（自定义）**：%s" % (", ".join("`%s`" % t for t in tags) or "无"))
L.append("- **会话（%d）**：" % len(info1.get("threads", [])))
for th in info1.get("threads", []):
    L.append("  - `%s` 标题「%s」tag=`%s`" % (th.get("id"), th.get("title"), th.get("tag_id")))
st, runsb = get("/v1/projects/bclie2e1/agent-runs?limit=50"); runs = norm_list(runsb, "runs")
st, tracesb = get("/v1/projects/bclie2e1/llm/trace-groups?limit=100"); traces = norm_list(tracesb, "groups")
L.append("- **Agent Runs / LLM Trace**：runs=%d，trace groups=%d（A-07/A-08/A-18 测试产生）" % (len(runs), (tracesb.get("total") if isinstance(tracesb, dict) and tracesb.get("total") is not None else len(traces))))
L.append("- **API Key（%d）**：" % len(info1.get("keys", [])))
for k in info1.get("keys", []):
    L.append("  - `%s`（%s，created_at=%s）" % (k.get("id"), ", ".join(k.get("permissions") or []), k.get("created_at")))
L.append("- **云沙盒（%d，全部 paused）**：" % len(sandboxes))
for s in sandboxes:
    md = s.get("metadata") or {}
    L.append("  - `%s`（id `%s`，state=%s，templateID=%s，alias=%s，来源=%s）" % (md.get("name"), s.get("sandboxID"), s.get("state"), s.get("templateID"), s.get("alias"), (s.get("x_simplebase") or {}).get("source")))
L.append("- **备份**：未启用（backup.enabled=false），无遗留备份。")
L.append("")

# 3.2 bclie2e2
info2 = proj_info.get("bclie2e2", {})
db2 = info2["dbs"][0] if info2.get("dbs") else {}
L.append("### 3.2 bclie2e2（BCLI E2E 集合项目）")
L.append("")
L.append("- 集合数据库 `%s`（id `%s`，data_model=%s）" % (db2.get("name"), db2.get("id"), db2.get("data_model")))
cols = info2.get("collections", {}).get(db2.get("name"), [])
for c in cols:
    L.append("  - 集合 `%s`：文档 %s 条，schema_mode=%s，已注册=%s" % (c.get("name"), c.get("document_count"), c.get("schema_mode"), c.get("registered")))
L.append("- API Key（1）：`%s`（%s）" % (info2["keys"][0].get("id"), ", ".join(info2["keys"][0].get("permissions") or [])) if info2.get("keys") else "- API Key：无")
L.append("")

# 3.3 bclie2e3
info3 = proj_info.get("bclie2e3", {})
L.append("### 3.3 bclie2e3（BCLI E2E 空项目）")
L.append("")
if info3.get("keys"):
    k = info3["keys"][0]
    L.append("- 无业务资源；API Key（1）：`%s`（%s）" % (k.get("id"), ", ".join(k.get("permissions") or [])))
else:
    L.append("- 无业务资源；API Key：无")
L.append("")

# 3.4 e2e
infoE = proj_info.get("e2e80370", {})
L.append("### 3.4 E2E-01 新项目 `e2e80370`（BCLI E2E 链路 80370）")
L.append("")
dbE = infoE["dbs"][0] if infoE.get("dbs") else {}
L.append("- SQL 数据库 `%s`（id `%s`，sql）；表 `bcli_e2e_items`；数据行：[[1, 'e2e-one'], [2, 'e2e-two']]" % (dbE.get("name"), dbE.get("id")))
L.append("- 云函数：%s" % ", ".join("%s（v%s）" % (f.get("name"), f.get("active_version")) for f in infoE.get("fns", [])))
for t in infoE.get("trigs", []):
    L.append("- 触发器 `%s`：kind=%s target=`%s` filter=`%s` func=`%s.%s` enabled=%s" % (t.get("id"), t.get("kind"), t.get("target"), t.get("filter"), t.get("func_file"), t.get("func_export"), str(t.get("enabled")).lower()))
L.append("- 定时任务：%s" % ", ".join("`%s`（%s）" % (j.get("name"), j.get("schedule_kind")) for j in infoE.get("crons", [])))
L.append("- S3：%s" % ", ".join("`%s`（%s bytes）" % (o.get("key"), o.get("size")) for o in infoE.get("s3", [])))
L.append("- KV：%s" % ", ".join("`%s`" % k for k in infoE.get("kv", [])))
for k in infoE.get("keys", []):
    L.append("- API Key（1）：`%s`（%s）" % (k.get("id"), ", ".join(k.get("permissions") or [])))
L.append("")

# 3.5 other projects
L.append("### 3.5 其他项目")
L.append("")
for pid in ["5tsatty2", "9ubzvsyr", "bcliui02", "ba078424"]:
    p = next((x for x in projects if x["id"] == pid), None)
    if not p: continue
    info = proj_info.get(pid, {})
    bits = []
    if info.get("dbs"):
        for d in info["dbs"]:
            bits.append("DB `%s`" % d.get("name"))
    if info.get("fns"):
        bits.append("云函数 " + ", ".join(f.get("name", "") for f in info["fns"]))
    if info.get("crons"):
        bits.append("cron " + ", ".join("`%s`" % j.get("name") for j in info["crons"]))
    if info.get("s3"):
        bits.append("S3 %d 个" % len(info["s3"]))
    if info.get("threads"):
        bits.append("会话 %d 个" % len(info["threads"]))
    if info.get("kv"):
        bits.append("KV %d" % len(info["kv"]))
    if not bits:
        bits.append("无业务测试资源/API Key")
    L.append("- `%s`（%s，%s）：%s" % (pid, p.get("name"), prov.get(pid, ""), "；".join(bits)))
for p in sorted(projects, key=lambda x: x["id"]):
    pid = p["id"]
    if not p.get("personal"):
        continue
    info = proj_info.get(pid, {})
    extra = []
    if info.get("keys"):
        extra.append("API Key：%s" % ", ".join("`%s`（%s）" % (k.get("id"), ",".join(k.get("permissions") or [])) for k in info["keys"]))
    user_hint = "超管个人项目（初始）" if pid == "flf6pab3" else "个人项目（测试用户登录自动创建或初始）"
    L.append("- `%s`（myspace）：%s；%s" % (pid, user_hint, "；".join(extra) if extra else "无业务资源/API Key"))
L.append("")
L.append("## 4. 本地测试产物与夹具")
L.append("")
L.append("- `tests/browser-cli-e2e/.state/fixtures.json`：项目 Key、数据库、云助手线程/标签（`a_threads.t1/t2`）、沙盒、E2E 项目等夹具（含本地测试 Key，请勿提交）。")
L.append("- `tests/browser-cli-e2e/.state/fixtures.stale-20261220-0930.json`：上一轮夹具备份。")
L.append("- `tests/browser-cli-e2e/.state/tmp/`：测试上传临时文件与脚本临时产物。")
L.append("- `tests/browser-cli-e2e/report/run-20261220-2232/`：本轮报告、`results.jsonl`（含重测追加记录，共 %d 行）、`results.final.jsonl/json`（去重 %d 条）、209 张截图与各脚本日志。" % (sum(1 for _ in open(SRC, encoding="utf-8")), len(items)))
L.append("")
L.append("## 5. 未清理项说明与人工确认建议")
L.append("")
L.append("- 本次**未执行**任何业务数据删除/归档操作；重测过程中仅删除了专用的临时任务（如 CR-08 目标缺失任务、KV-06 临时 Key、A-17 临时自定义 MCP），保留上述 `bcli_`/`bcli:` 资源作为回归证据。")
L.append("- 建议后续人工确认后清理：")
L.append("  1. 沙盒：`bclie2e1` 现有 3 个 paused 沙盒（`bcli-sb3-80086`、`bcli-sb-78232`、`bcli-sandbox`），如需配额可优先删除。")
L.append("  2. 测试用户：`bcli_adm_78424`、`bcli_usr_78424`、`bcli_user`、`bcli_pw`、`bcli_disabled` 及其个人 myspace 项目。")
L.append("  3. 项目：`e2e80370`、`bcliui02`、`ba078424`、`9ubzvsyr`、`5tsatty2` 及 `bclie2e1/2/3`（删除前保留报告与截图证据）。")
L.append("  4. `bclie2e1` 的定时任务/触发器/云函数/S3/KV/标签/会话/API Key 与 `bclie2e2` 集合，清理前确认回归证据已归档。")
L.append("")
open(os.path.join(RUN_DIR, "leftover-data.md"), "w", encoding="utf-8").write("\n".join(L))

print("BUILT", len(items), "obs", len(obs_rows), "shots", len(shots), "groups", len(grouped), "projects", len(projects), "users", len(users))
print("s3", len(info1.get("s3", [])), "kv", len(kv1), "crons", len(info1.get("crons", [])), "sandboxes", len(sandboxes))
