#!/usr/bin/env python3
"""Seed idempotent test data for browser-cli E2E on the running SimpleBase dev instance."""
import json, os, sys, time, uuid, datetime
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "lib"))
from bcli import Api, load_fixtures, save_fixtures, wait_until, STATE_DIR

ADMIN_USER = os.environ.get("BCLI_ADMIN_USER", "simplebase2026")
ADMIN_PASS = os.environ.get("BCLI_ADMIN_PASS", "simplebase2026")
P1, P2, P3 = "bclie2e1", "bclie2e2", "bclie2e3"
FULL_PERMS = ["database:read", "database:write", "database:admin", "project:admin", "llm:invoke"]
READONLY_PERMS = ["database:read"]

FUNC_V1 = '''package main

// MathInput 数学函数入参。
type MathInput struct {
	A int `json:"a"`
	B int `json:"b"`
}

// MathResult 数学函数返回。
type MathResult struct {
	Sum int `json:"sum"`
}

// Add 两数相加。
func Add(in MathInput) MathResult { return MathResult{Sum: in.A + in.B} }
'''
FUNC_V2 = '''package main

// MathInput 数学函数入参。
type MathInput struct {
	A int `json:"a"`
	B int `json:"b"`
}

// MathResult 数学函数返回。
type MathResult struct {
	Sum int `json:"sum"`
	Dif int `json:"dif"`
}

// Add 两数相加（v2：带注释版本）。
func Add(in MathInput) MathResult { return MathResult{Sum: in.A + in.B} }

// Sub 两数相减。
func Sub(in MathInput) MathResult { return MathResult{Dif: in.A - in.B} }
'''

def main():
    api = Api()
    ok, body = api.login(ADMIN_USER, ADMIN_PASS)
    if not ok:
        print("admin login failed:", body, file=sys.stderr); sys.exit(1)
    if isinstance(body, dict) and body.get("must_change_password"):
        print("NOTE: must_change_password=true; follow confirmed change flow in UI or API", file=sys.stderr)
    try:
        fx = load_fixtures()
    except Exception:
        fx = {}
    fx["admin_user"] = ADMIN_USER; fx["admin_pass"] = ADMIN_PASS; fx["admin_token"] = api.token
    fx.setdefault("projects", {})
    log = []

    def ensure_project(pid, name):
        st, b = api.get("/v1/projects")
        ids = []
        if isinstance(b, dict):
            for p in (b.get("projects") or b.get("items") or []):
                ids.append(p.get("id"))
        elif isinstance(b, list):
            ids = [p.get("id") for p in b]
        if pid not in ids:
            st, b = api.post("/v1/projects", {"id": pid, "name": name})
            log.append(("create_project", pid, st, str(b)[:160]))
        else:
            log.append(("project_exists", pid, 200, ""))
        return pid

    for pid, name in [(P1, "BCLI E2E 主项目"), (P2, "BCLI E2E 集合项目"), (P3, "BCLI E2E 空项目")]:
        ensure_project(pid, name)

    def ensure_key(pid, kind, perms):
        fxk = fx["projects"].setdefault(pid, {})
        keyname = kind + "_key"
        if fxk.get(keyname):
            return fxk[keyname]
        st, b = api.post("/v1/projects/%s/api-keys" % pid, {"permissions": perms})
        secret = b.get("secret") if isinstance(b, dict) else None
        if not secret:
            # try admin token via project header / list keys
            st2, b2 = api.get("/v1/projects/%s/api-keys" % pid)
            log.append(("ensure_key_failed", pid, kind, st, str(b)[:160], str(b2)[:200]))
            return None
        fxk[keyname] = secret
        log.append(("issue_key", pid, kind, st, "ok"))
        return secret

    for pid in (P1, P2, P3):
        ensure_key(pid, "full", FULL_PERMS)
    ensure_key(P1, "readonly", READONLY_PERMS)

    k1 = fx["projects"][P1]["full_key"]
    k2 = fx["projects"][P2]["full_key"]
    k3 = fx["projects"][P3]["full_key"]

    def databases(pid, key):
        st, b = api.get("/v1/projects/%s/databases" % pid, token=key)
        if isinstance(b, dict):
            return b.get("databases") or b.get("items") or []
        return b if isinstance(b, list) else []

    def ensure_db(pid, key, name, model):
        dbs = databases(pid, key)
        if dbs:
            return dbs[0].get("id")
        st, b = api.post("/v1/projects/%s/databases" % pid, {"name": name, "data_model": model}, token=key)
        log.append(("create_db", pid, model, st, str(b)[:200]))
        did = b.get("id") if isinstance(b, dict) else None
        if not did:
            def find_db():
                d = databases(pid, key)
                return d[0].get("id") if d else None
            did = wait_until(find_db, timeout=20)
        return did

    db1 = ensure_db(P1, k1, "bcli_main", "sql")
    db2 = ensure_db(P2, k2, "bcli_docs", "collection")
    fx["projects"][P1]["db_id"] = db1
    fx["projects"][P2]["db_id"] = db2

    # SQL DDL & rows
    if db1:
        def execute(sql):
            return api.post("/v1/projects/%s/databases/%s/execute" % (P1, db1), {"sql": sql}, token=k1)
        for stmt in [
            'CREATE TABLE IF NOT EXISTS customers (id INTEGER, name VARCHAR, city VARCHAR, created_at TIMESTAMP)',
            'CREATE TABLE IF NOT EXISTS orders (id INTEGER, customer_id INTEGER, amount DECIMAL(12,2), status VARCHAR, note VARCHAR)',
            'CREATE TABLE IF NOT EXISTS products (id INTEGER, "Name" VARCHAR, price DECIMAL(10,2), stock INTEGER)',
        ]:
            log.append(("ddl", stmt[:32], execute(stmt)[0]))
        st, q = api.post("/v1/projects/%s/databases/%s/query" % (P1, db1), {"sql": "SELECT COUNT(*) AS n FROM customers"}, token=k1)
        n = 0
        try:
            rows = q.get("rows") if isinstance(q, dict) else None
            n = int(rows[0][0]) if rows else 0
        except Exception:
            n = 0
        if n == 0:
            stmts = [
                "INSERT INTO customers VALUES (1,'张伟','北京','2026-01-01 09:00:00')",
                "INSERT INTO customers VALUES (2,'Alice Smith','上海',NULL)",
                "INSERT INTO customers VALUES (3,'李小明',NULL,'2026-02-14 12:30:00')",
                "INSERT INTO customers VALUES (4,'Bob',NULL,NULL)",
                "INSERT INTO products VALUES (1,'iPhone Case',49.9,100)",
                "INSERT INTO products VALUES (2,'USB-C Cable',19.9,NULL)",
                "INSERT INTO orders VALUES (1,1,129.50,'paid','加急')",
                "INSERT INTO orders VALUES (2,2,89.00,'pending',NULL)",
                "INSERT INTO orders VALUES (3,1,230.00,'shipped','备注：二次下单')",
            ]
            for i in range(60):
                cid = (i % 4) + 1
                amt = round(10 + (i * 7 % 990) / 10, 2)
                stt = "paid" if i % 3 == 0 else ("pending" if i % 3 == 1 else "shipped")
                note = "'批量第%d行'" % i if i % 5 == 0 else "NULL"
                stmts.append("INSERT INTO orders VALUES (%d,%d,%.2f,'%s',%s)" % (1000 + i, cid, amt, stt, note))
            for i in range(0, len(stmts), 100):
                chunk = [{"sql": s, "args": []} for s in stmts[i:i+100]]
                st, b = api.post("/v1/projects/%s/databases/%s/batch" % (P1, db1), {"statements": chunk, "transactional": True}, token=k1, raw=json.dumps({"statements": chunk, "transactional": True}).encode())
                # note: request(raw=...) used because body includes list; token kw works
                log.append(("seed_sql_rows", i, st, str(b)[:120]))
        else:
            log.append(("seed_sql_rows", "exists", n))

    # Collection db
    if db2:
        st, b = api.post("/v1/projects/%s/databases/%s/data/collections" % (P2, db2), {"name": "bcli_items"}, token=k2)
        log.append(("create_collection", st, str(b)[:120]))
        st, b = api.get("/v1/projects/%s/databases/%s/data/collections/bcli_items?limit=1&count=1" % (P2, db2), token=k2)
        total = b.get("total") if isinstance(b, dict) else None
        if not total:
            docs = [{"n": i, "label": "批次%d" % i, "even": i % 2 == 0} for i in range(40)]
            docs.insert(0, {"id": "doc-nested", "meta": {"owner": "张三", "tags": ["a", "b"], "nested": {"deep": True}}, "score": 42})
            docs.insert(1, {"id": "doc-empty"})
            for i in range(0, len(docs), 100):
                st, b = api.post("/v1/projects/%s/databases/%s/data/collections/bcli_items/documents/batch" % (P2, db2), {"documents": docs[i:i+100]}, token=k2)
                log.append(("seed_docs", i, st, str(b)[:120]))
        meta = {"name": "bcli_items", "schema_mode": "json", "fields": [
            {"name": "n", "type": "number", "required": False},
            {"name": "label", "type": "text", "required": False},
            {"name": "even", "type": "bool", "required": False},
        ]}
        st, b = api.put("/v1/projects/%s/databases/%s/data/collections/bcli_items/meta" % (P2, db2), meta, token=k2)
        log.append(("collection_meta", st, str(b)[:100]))
        # second collection for UI demo/delete tests if missing
        st, b = api.post("/v1/projects/%s/databases/%s/data/collections" % (P2, db2), {"name": "bcli_notes"}, token=k2)
        log.append(("create_collection2", st, str(b)[:100]))

    # KV data
    kv = "/v1/projects/%s/kv" % P1
    st, b = api.post(kv, {"type": "cmd", "argvs": ["SCAN", "0", "MATCH", "bcli:*"]}, token=k1)
    existing_keys = []
    try:
        if isinstance(b, list) and len(b) > 1:
            existing_keys = b[1]
        elif isinstance(b, dict):
            existing_keys = b.get("keys") or []
    except Exception:
        pass
    if not existing_keys:
        for i in (1, 2, 3):
            for body in [
                {"type": "String", "args": {"key": "bcli:str:%d" % i, "value": "字符串值%d 中文" % i}},
                {"type": "Hash", "args": {"key": "bcli:hash:%d" % i, "fields": {"字段%d" % i: "值%d" % i, "nested": "嵌套"}}},
                {"type": "List", "args": {"key": "bcli:list:%d" % i, "elems": ["左端", "元素%d" % i, "右端"]}},
                {"type": "Set", "args": {"key": "bcli:set:%d" % i, "elems": ["成员甲%d" % i, "成员乙%d" % i, "共享"]}},
                {"type": "ZSet", "args": {"key": "bcli:zset:%d" % i, "items": [{"elem": "apple", "score": 10 * i}, {"elem": "banana%d" % i, "score": 50 * i}]}},
            ]:
                st, b = api.post(kv, body, token=k1)
                log.append(("kv_seed", body["args"]["key"], st))
        for body in [
            {"type": "String", "args": {"key": "bcli:str:ttl", "value": "我会过期"}, "ttl_ms": 3600000},
            {"type": "List", "args": {"key": "bcli:list:fruits", "elems": ["苹果", "香蕉", "橙子"]}},
        ]:
            st, b = api.post(kv, body, token=k1)
            log.append(("kv_seed", body["args"]["key"], st))
    else:
        log.append(("kv_exists", len(existing_keys)))

    # S3 objects
    def upload_obj(keypath, data, ctype="application/octet-stream"):
        boundary = uuid.uuid4().hex
        parts = []
        parts.append(('--%s\r\nContent-Disposition: form-data; name="key"\r\n\r\n%s\r\n' % (boundary, keypath)).encode())
        fn = os.path.basename(keypath)
        parts.append(('--%s\r\nContent-Disposition: form-data; name="file"; filename="%s"\r\nContent-Type: %s\r\n\r\n' % (boundary, fn, ctype)).encode() + (data if isinstance(data, bytes) else data.encode()) + b'\r\n')
        parts.append(('--%s--\r\n' % boundary).encode())
        headers = {"Content-Type": "multipart/form-data; boundary=%s" % boundary, "Authorization": "Bearer " + k1}
        st, b = api.request("POST", "/v1/projects/%s/s3/objects" % P1, raw=b"".join(parts), headers=headers, token=None)
        log.append(("s3_upload", keypath, st, str(b)[:100]))

    for kp, data, ctype in [
        ("reports/2026/11/report-a.csv", "date,revenue\n2026-11-01,1000\n2026-11-02,1200\n", "text/csv"),
        ("reports/2026/11/report-b.csv", "id,kind\n1,order\n", "text/csv"),
        ("docs/README.md", "# BCLI 对象文档\n用于预览测试。\n", "text/markdown"),
        ("images/note.txt", "这是一个文本占位（非图片）。", "text/plain"),
        ("images/empty.bin", b"", "application/octet-stream"),
        ("big/big-2mb.bin", b"x" * (2 * 1024 * 1024), "application/octet-stream"),
    ]:
        upload_obj(kp, data, ctype)

    # Go function
    st, b = api.get("/v1/projects/%s/gofunctions" % P1, token=k1)
    fns = []
    if isinstance(b, dict):
        fns = b.get("functions") or b.get("items") or []
    elif isinstance(b, list):
        fns = b
    names = [f.get("name") for f in fns if isinstance(f, dict)]
    if "bcli_math" not in names:
        st, b = api.post("/v1/projects/%s/gofunctions" % P1, {"name": "bcli_math", "description": "BCLI 数学函数", "source": FUNC_V1}, token=k1)
        log.append(("fn_create", st, str(b)[:120]))
        st, b = api.post("/v1/projects/%s/gofunctions/bcli_math/versions" % P1, {"source": FUNC_V2}, token=k1)
        log.append(("fn_version2", st, str(b)[:120]))
    else:
        log.append(("fn_exists", "bcli_math"))

    # Trigger (disabled record_change)
    st, b = api.get("/v1/projects/%s/function-triggers" % P1, token=k1)
    trgs = (b.get("triggers") if isinstance(b, dict) else b) or []
    if not trgs:
        st, b = api.post("/v1/projects/%s/function-triggers" % P1, {
            "kind": "record_change", "target": "bcli_items", "events": ["create"],
            "func_file": "bcli_math", "func_export": "Add", "export_source": "record_change", "enabled": False}, token=k1)
        log.append(("trigger_create", st, str(b)[:120]))
    else:
        log.append(("trigger_exists", len(trgs)))

    # Cron jobs
    st, b = api.get("/v1/projects/%s/cron-jobs" % P1, token=k1)
    crons = (b.get("cron_jobs") or b.get("crons") or b.get("jobs") or []) if isinstance(b, dict) else (b or [])
    cnames = [c.get("name") for c in crons if isinstance(c, dict)]
    past = (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%SZ")
    for name, body in [
        ("bcli_cron_daily", {"name": "bcli_cron_daily", "schedule_kind": "cron", "cron_expr": "0 3 * * *", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}", "enabled": True}),
        ("bcli_cron_interval", {"name": "bcli_cron_interval", "schedule_kind": "interval", "interval_seconds": 3600, "func_file": "bcli_math", "func_export": "Add", "input_json": "{}", "enabled": True}),
        ("bcli_cron_once_past", {"name": "bcli_cron_once_past", "schedule_kind": "once", "run_at": past, "func_file": "bcli_math", "func_export": "Add", "input_json": "{}", "enabled": True}),
        ("bcli_cron_disabled", {"name": "bcli_cron_disabled", "schedule_kind": "cron", "cron_expr": "0 5 * * *", "func_file": "bcli_math", "func_export": "Add", "input_json": "{}", "enabled": False}),
    ]:
        if name not in cnames:
            st, b = api.post("/v1/projects/%s/cron-jobs" % P1, body, token=k1)
            log.append(("cron_create", name, st, str(b)[:120]))

    # Sandbox best effort
    st, b = api.post("/e2b/sandboxes", {"metadata": {"name": "bcli-sandbox"}, "timeout": 300},
                     headers={"X-API-Key": k1, "X-SimpleBase-Project": P1}, token=None, raw=json.dumps({"metadata": {"name": "bcli-sandbox"}, "timeout": 300}).encode())
    log.append(("sandbox_create", st, str(b)[:160]))

    # Users
    st, b = api.get("/v1/users")
    ulist = (b.get("users") if isinstance(b, dict) else b) or []
    unames = [u.get("username") for u in ulist if isinstance(u, dict)]
    for uname, role, dname, status in [
        ("bcli_user", "user", "BCLI 普通用户", "active"),
        ("bcli_disabled", "user", "BCLI 禁用用户", "disabled"),
        ("bcli_pw", "user", "BCLI 改密用户", "active"),
    ]:
        if uname not in unames:
            st, b = api.post("/v1/users", {"username": uname, "password": "BcliUser!2026", "role": role, "display_name": dname})
            log.append(("user_create", uname, st, str(b)[:120]))
    st, b = api.get("/v1/users")
    ulist = (b.get("users") if isinstance(b, dict) else b) or []
    for u in ulist:
        if isinstance(u, dict) and u.get("username") == "bcli_disabled" and u.get("status") != "disabled":
            st, b = api.patch("/v1/users/%s" % u.get("id"), {"status": "disabled"})
            log.append(("user_disable", st))

    # Refresh admin token for later tests
    fx["admin_token"] = api.token
    p = save_fixtures(fx)
    print(json.dumps({"fixtures": p, "projects": fx["projects"], "db_ids": {"p1": db1, "p2": db2}, "log": log}, ensure_ascii=False, indent=2)[:12000])

if __name__ == "__main__":
    main()
