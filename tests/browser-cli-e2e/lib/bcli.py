#!/usr/bin/env python3
"""browser-cli E2E test helpers: Browser wrapper, Recorder, API client."""
import contextlib, json, os, re, signal, subprocess, sys, time, traceback, urllib.request, urllib.error
from datetime import datetime

E2E_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DEFAULT_BIN = "/Volumes/my/github/SimpleTester/skills/browser-cli/scripts/browser-cli-darwin-aarch64"
DEFAULT_BASE = "http://127.0.0.1:5173"
DEFAULT_API = "http://127.0.0.1:8080"
STATE_DIR = os.path.join(E2E_ROOT, ".state")

class Browser:
    def __init__(self, session=None, engine=None, base=None):
        self.bin = os.environ.get("BCLI_BIN", DEFAULT_BIN)
        self.session = session or os.environ.get("BCLI_SESSION", "bcli-e2e-20261220")
        self.engine = engine or os.environ.get("BCLI_ENGINE", "chrome")
        self.base = (base or os.environ.get("BCLI_BASE", DEFAULT_BASE)).rstrip("/")
        self.last_snap = ""
        self.run_dir = os.environ.get("BCLI_RUN_DIR", os.path.join(E2E_ROOT, "report", "tmp"))
        self.shot_dir = os.path.join(self.run_dir, "screenshots")
        os.makedirs(self.shot_dir, exist_ok=True)

    def run(self, args, timeout=30, json_out=False):
        cmd = [self.bin, "--engine", self.engine, "--session", self.session, "--quiet"]
        if json_out:
            cmd.append("--json")
        cmd.extend(str(a) for a in args)
        try:
            p = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
            return p.returncode, p.stdout, p.stderr
        except subprocess.TimeoutExpired as e:
            return 124, (e.stdout or ""), (e.stderr or "") + "\nTIMEOUT"

    def ok(self, args, timeout=25):
        rc, out, err = self.run(args, timeout=timeout)
        return rc == 0, (out or "").strip(), (err or "").strip()

    def open(self, path_or_url, wait_ms=700):
        url = path_or_url if path_or_url.startswith("http") else self.base + path_or_url
        rc, out, err = self.run(["open", url], timeout=30)
        time.sleep(wait_ms / 1000.0)
        return rc == 0

    def goto(self, path, wait_ms=900):
        self.open(path, wait_ms=wait_ms)
        self.wait_fn("document.readyState === 'complete'", 8000)

    def reload(self, wait_ms=800):
        self.run(["reload"])
        time.sleep(wait_ms / 1000.0)

    def url(self):
        rc, out, _ = self.run(["get", "url"])
        return out.strip()

    def snap(self, flags=None, scoped=None):
        args = ["snapshot"]
        if flags is None:
            args += ["-i", "-c"]
        else:
            args += flags
        if scoped:
            args += ["-s", scoped]
        for _ in range(3):
            rc, out, err = self.run(args)
            if rc == 0 and out.strip():
                self.last_snap = out
                return out
            time.sleep(0.3)
        self.last_snap = out if "out" in dir() else ""
        return self.last_snap

    def read(self):
        rc, out, err = self.run(["read"])
        return out if rc == 0 else ""

    def text(self, selector):
        rc, out, _ = self.run(["get", "text", selector])
        return out.strip() if rc == 0 else ""

    def eval_value(self, expr, timeout=15):
        p = subprocess.run(
            [self.bin, "--engine", self.engine, "--session", self.session, "--quiet", "eval", "--stdin"],
            input=expr, capture_output=True, text=True, timeout=timeout)
        raw = (p.stdout or "").strip()
        if not raw:
            return None
        try:
            return json.loads(raw)
        except Exception:
            return raw

    def eval_json(self, expr, timeout=30):
        val = self.eval_value("JSON.stringify(" + expr + ")")
        if val is None:
            return None
        if isinstance(val, str):
            try:
                return json.loads(val)
            except Exception:
                return val
        return val

    def eval_bool(self, expr):
        try:
            return bool(self.eval_value("Boolean(" + expr + ")"))
        except Exception:
            return False

    def wait_text(self, text, timeout_ms=10000):
        rc, _, _ = self.run(["wait", "--text", text, "--timeout", str(timeout_ms)])
        return rc == 0

    def wait_sel(self, sel, state=None, timeout_ms=10000):
        args = ["wait", sel]
        if state:
            args += ["--state", state]
        args += ["--timeout", str(timeout_ms)]
        rc, _, _ = self.run(args)
        return rc == 0

    def wait_gone(self, sel, timeout_ms=10000):
        return self.wait_sel(sel, "hidden", timeout_ms)

    def wait_url(self, glob, timeout_ms=10000):
        rc, _, _ = self.run(["wait", "--url", glob, "--timeout", str(timeout_ms)])
        return rc == 0

    def wait_fn(self, js, timeout_ms=10000):
        rc, _, _ = self.run(["wait", "--fn", js, "--timeout", str(timeout_ms)])
        return rc == 0

    def ref(self, pattern, flags=re.I):
        rx = re.compile(pattern, flags)
        for line in self.last_snap.splitlines():
            if rx.search(line):
                m = re.search(r"ref=(e\d+)\]", line)
                if m:
                    return "@" + m.group(1)
        return None

    def refs(self, pattern, flags=re.I):
        rx = re.compile(pattern, flags)
        out = []
        for line in self.last_snap.splitlines():
            if rx.search(line):
                m = re.search(r"ref=(e\d+)\]", line)
                if m:
                    out.append("@" + m.group(1))
        return out

    def click_ref(self, ref):
        rc, out, err = self.run(["click", ref])
        time.sleep(0.25)
        return rc == 0, out, err

    def click_first(self, pattern, flags=re.I):
        self.snap()
        r = self.ref(pattern, flags)
        if not r:
            return False, "", "no ref matching " + pattern
        return self.click_ref(r)

    def click_sel(self, sel, force=False):
        args = ["click", sel]
        if force:
            args.append("--force")
        rc, out, err = self.run(args)
        time.sleep(0.25)
        return rc == 0, out, err

    def click_button(self, name, exact=False):
        args = ["find", "role", "button", "click", "--name", name]
        if exact:
            args.append("--exact")
        rc, out, err = self.run(args)
        time.sleep(0.3)
        return rc == 0, out, err

    def click_tab(self, name):
        rc, out, err = self.run(["find", "role", "tab", "click", "--name", name])
        time.sleep(0.3)
        return rc == 0, out, err

    def click_text(self, text, exact=False):
        args = ["find", "text", text, "click"]
        if exact:
            args.append("--exact")
        rc, out, err = self.run(args)
        time.sleep(0.3)
        return rc == 0, out, err

    def fill_label(self, label, value):
        rc, out, err = self.run(["find", "label", label, "fill", value])
        time.sleep(0.15)
        return rc == 0, out, err

    def fill_sel(self, sel, value):
        rc, out, err = self.run(["fill", sel, value])
        time.sleep(0.15)
        return rc == 0, out, err

    def type_sel(self, sel, value):
        rc, out, err = self.run(["type", sel, value])
        time.sleep(0.15)
        return rc == 0, out, err

    def press(self, key):
        rc, out, err = self.run(["press", key])
        time.sleep(0.2)
        return rc == 0, out, err

    def select_val(self, sel, value, by=None):
        args = ["select", sel, value]
        if by:
            args += ["--by", by]
        rc, out, err = self.run(args)
        time.sleep(0.25)
        return rc == 0, out, err

    def choose(self, sel, text, exact=False, timeout_ms=None):
        args = ["choose", sel, text]
        if exact:
            args.append("--exact")
        if timeout_ms:
            args.extend(["--timeout", str(timeout_ms)])
        rc, out, err = self.run(args)
        time.sleep(0.25)
        return rc == 0, out, err

    def find_row(self, text, button=None, link=None, timeout_ms=None):
        args = ["find", "row", text]
        if button:
            args += ["--button", button]
        if link:
            args += ["--link", link]
        if timeout_ms:
            args += ["--wait", str(timeout_ms)]
        rc, out, err = self.run(args)
        time.sleep(0.3)
        return rc == 0, out, err

    def clipboard_read(self):
        rc, out, _ = self.run(["clipboard", "read"])
        return out.strip() if rc == 0 else ""

    def check(self, sel):
        return self.run(["check", sel])[0] == 0

    def upload(self, sel, path):
        return self.run(["upload", sel, path])[0] == 0

    def hover(self, sel):
        return self.run(["hover", sel])[0] == 0

    def scroll(self, direction="down", px=500):
        return self.run(["scroll", direction, str(px)])[0] == 0

    def screenshot(self, name, full=False):
        safe = re.sub(r"[^A-Za-z0-9_.-]", "_", name)
        if not safe.endswith(".png"):
            safe += ".png"
        path = os.path.join(self.shot_dir, safe)
        args = ["screenshot"]
        if full:
            args.append("--full")
        args.append(path)
        rc, _, _ = self.run(args, timeout=60)
        return path if rc == 0 and os.path.exists(path) else None

    def console(self):
        rc, out, _ = self.run(["console"])
        return out if rc == 0 else ""

    def errors_json(self, categories=None):
        """Structured page errors from `errors --json`; optionally filter by category."""
        rc, out, _ = self.run(["errors", "--json"])
        if rc != 0:
            return []
        try:
            data = json.loads(out)
            entries = ((data.get("data") or {}).get("errors")) or []
        except Exception:
            return []
        if categories:
            entries = [e for e in entries if e.get("category") in categories]
        return entries

    def network_errors(self):
        return self.errors_json(("network", "resource"))

    def errors(self):
        """Page/console errors (legacy expectation); resource/network failures excluded."""
        entries = self.errors_json()
        lines = []
        for e in entries:
            if (e.get("category") or "") in ("network", "resource"):
                continue
            msg = e.get("message") or e.get("text") or ""
            if msg:
                lines.append(msg)
        return "\n".join(lines).strip()

    def clear_errors(self):
        self.run(["errors", "--clear"])

    def clear_console(self):
        self.run(["console", "--clear"])

    def network_requests(self, clear=False):
        args = ["network", "requests"]
        if clear:
            args.append("--clear")
        rc, out, _ = self.run(args)
        return out if rc == 0 else ""

    def set_viewport(self, w, h):
        rc, out, err = self.run(["set", "viewport", str(w), str(h)])
        time.sleep(0.3)
        return rc == 0, out, err

    def clear_storage(self, kind="local"):
        return self.run(["storage", kind, "clear"])

    def snap_dialog(self):
        """Interactive snapshot scoped to the topmost visible modal dialog."""
        rc, out, _ = self.run(["snapshot", "-i", "-c", "--scope", "dialog"], timeout=15)
        return out if rc == 0 else ""

    def editor_read(self, selector=None, timeout=15):
        args = ["editor", "read"]
        if selector:
            args.append(selector)
        rc, out, err = self.run(args, timeout=timeout)
        return rc == 0, out, err.strip()

    def editor_set(self, selector, text, timeout=30):
        rc, out, err = self.run(["editor", "set", selector, text], timeout=timeout)
        return rc == 0, out.strip(), err.strip()

    def _parse_json_result(self, out, err):
        text = (out or "").strip()
        if text:
            try:
                obj = json.loads(text)
                if isinstance(obj, dict):
                    data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
                    if obj.get("success") is False or obj.get("error"):
                        return data, str(obj.get("error") or err or text)
                    return data, (err or "").strip()
            except Exception:
                pass
        return {}, (err or out or "").strip()

    def download(self, selector, path, timeout=45):
        """Click selector and save the triggered download to path via browser-cli download."""
        rc, out, err = self.run(["download", selector, path], timeout=timeout, json_out=True)
        data, msg = self._parse_json_result(out, err)
        return rc == 0, data, msg

    def wait_download(self, path=None, timeout_ms=30000):
        args = ["wait", "--download"]
        if path:
            args.append(path)
        args.extend(["--timeout", str(timeout_ms)])
        rc, out, err = self.run(args, timeout=timeout_ms / 1000.0 + 10, json_out=True)
        data, msg = self._parse_json_result(out, err)
        return rc == 0, data, msg

    def hover_text(self, sel, text, timeout_ms=3000):
        rc, out, err = self.run(
            ["hover", sel, "--wait-text", text, "--timeout", str(timeout_ms)],
            timeout=max(10, timeout_ms / 1000.0 + 5))
        return rc == 0, out.strip(), err.strip()

    def close(self):
        self.run(["close"])

class Api:
    def __init__(self, base=None):
        self.base = (base or os.environ.get("BCLI_API", DEFAULT_API)).rstrip("/")
        self.token = None

    def request(self, method, path, body=None, token=None, headers=None, raw=None, timeout=60):
        url = path if path.startswith("http") else self.base + path
        h = dict(headers or {})
        data = None
        if raw is not None:
            data = raw
        elif body is not None:
            data = json.dumps(body).encode()
            h.setdefault("Content-Type", "application/json")
        tok = token if token is not None else self.token
        if tok:
            h.setdefault("Authorization", "Bearer " + tok)
        req = urllib.request.Request(url, data=data, headers=h, method=method)
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                txt = r.read().decode("utf-8", "replace")
                try:
                    return r.status, json.loads(txt)
                except Exception:
                    return r.status, txt
        except urllib.error.HTTPError as e:
            txt = e.read().decode("utf-8", "replace")
            try:
                return e.code, json.loads(txt)
            except Exception:
                return e.code, txt
        except Exception as e:
            return 0, str(e)

    def login(self, username="simplebase2026", password="simplebase2026"):
        st, body = self.request("POST", "/v1/auth/login", {"username": username, "password": password}, token="")
        if st == 200 and isinstance(body, dict) and body.get("access_token"):
            self.token = body["access_token"]
            return True, body
        return False, body

    def get(self, path, **kw): return self.request("GET", path, **kw)
    def post(self, path, body=None, **kw): return self.request("POST", path, body=body, **kw)
    def put(self, path, body=None, **kw): return self.request("PUT", path, body=body, **kw)
    def patch(self, path, body=None, **kw): return self.request("PATCH", path, body=body, **kw)
    def delete(self, path, **kw): return self.request("DELETE", path, **kw)

class Case:
    def __init__(self, rec, cid, desc, priority="P1", module=""):
        self.rec = rec; self.id = cid; self.desc = desc; self.priority = priority; self.module = module
        self.steps = []; self.t0 = datetime.now(); self.empty = True

    def add(self, name, status, detail=""):
        self.steps.append({"name": name, "status": status, "detail": str(detail)[:2000]})
        self.empty = False
        return status == "pass"

    def ok(self, name, cond, detail=""):
        return self.add(name, "pass" if cond else "fail", detail)

    def eq(self, name, expected, actual, detail=""):
        good = expected == actual
        return self.add(name, "pass" if good else "fail", detail or ("expected=%r actual=%r" % (expected, actual)))

    def contains(self, name, needle, haystack, detail=""):
        good = needle in (haystack or "")
        return self.add(name, "pass" if good else "fail", detail or (("found %r" % needle) if good else ("missing %r" % needle)))

    def absent(self, name, needle, haystack, detail=""):
        good = needle not in (haystack or "")
        return self.add(name, "pass" if good else "fail", detail or (("absent %r" % needle) if good else ("unexpected %r" % needle)))

    def js(self, name, expr, expected=True, detail=""):
        val = self.rec.browser.eval_value("(" + expr + ")")
        good = val == expected
        return self.add(name, "pass" if good else "fail", detail or ("expr=%s expected=%r actual=%r" % (expr, expected, val)))

    def fail(self, name, detail=""):
        return self.add(name, "fail", detail)

    def block(self, name, reason=""):
        return self.add(name, "blocked", reason)

    def obs(self, name, detail=""):
        return self.add(name, "observation", detail)

    def log(self, name, detail=""):
        return self.add(name, "pass", detail)

    def shot(self, name):
        p = self.rec.browser.screenshot(self.id + "-" + name)
        if p:
            self.rec.shots.append(p)
        return p

class Recorder:
    def __init__(self, browser=None, run_dir=None):
        self.browser = browser or Browser()
        self.run_dir = run_dir or os.environ.get("BCLI_RUN_DIR", os.path.join(E2E_ROOT, "report", "run-" + datetime.now().strftime("%Y%m%d-%H%M%S")))
        os.environ.setdefault("BCLI_RUN_DIR", self.run_dir)
        self.browser.run_dir = self.run_dir
        self.browser.shot_dir = os.path.join(self.run_dir, "screenshots")
        os.makedirs(self.browser.shot_dir, exist_ok=True)
        self.results_file = os.path.join(self.run_dir, "results.jsonl")
        self.latest_file = os.path.join(self.run_dir, "results.latest.jsonl")
        self.case_timeout = int(float(os.environ.get("BCLI_CASE_TIMEOUT", "75")))
        self.shots = []
        self.api = Api()

    def _record_result(self, rec):
        with open(self.results_file, "a", encoding="utf-8") as f:
            f.write(json.dumps(rec, ensure_ascii=False) + "\n")
        latest = {}
        if os.path.exists(self.latest_file):
            try:
                with open(self.latest_file, encoding="utf-8") as f:
                    for line in f:
                        if line.strip():
                            item = json.loads(line)
                            if isinstance(item, dict) and item.get("id"):
                                latest[item["id"]] = item
            except Exception:
                latest = {}
        latest[rec["id"]] = rec
        tmp = self.latest_file + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            for item in latest.values():
                f.write(json.dumps(item, ensure_ascii=False) + "\n")
        os.replace(tmp, self.latest_file)

    @contextlib.contextmanager
    def case(self, cid, desc, priority="P1", module="", timeout=None):
        c = Case(self, cid, desc, priority, module)
        exc = None
        case_timeout = int(timeout or self.case_timeout)
        def _alarm(signum, frame):
            raise TimeoutError("case timeout after %ss" % case_timeout)
        old_handler = signal.signal(signal.SIGALRM, _alarm)
        signal.alarm(case_timeout)
        try:
            yield c
        except Exception as e:
            exc = e
            c.add("exception", "fail", traceback.format_exc())
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, old_handler)
        status = "pass"
        if any(s["status"] == "fail" for s in c.steps):
            status = "fail"
        elif any(s["status"] == "blocked" for s in c.steps):
            status = "blocked"
        if c.empty:
            c.add("no-steps", "fail", "case recorded no steps")
            status = "fail"
        dur = int((datetime.now() - c.t0).total_seconds() * 1000)
        rec = {"id": c.id, "module": module or cid.split("-")[0], "desc": desc, "priority": priority,
               "status": status, "ms": dur, "steps": c.steps, "shots": list(self.shots)}
        self.shots = []
        self._record_result(rec)
        icon = {"pass": "PASS", "fail": "FAIL", "blocked": "BLOCK"}[status]
        print("[%s] %s %s (%dms)" % (icon, c.id, desc, dur), flush=True)
        if status == "fail":
            for s in c.steps:
                if s["status"] == "fail":
                    print("    - FAIL %s: %s" % (s["name"], s["detail"][:400]), flush=True)
        # keep running remaining cases after a script exception

def load_fixtures():
    p = os.environ.get("BCLI_FIXTURES", os.path.join(STATE_DIR, "fixtures.json"))
    with open(p, encoding="utf-8") as f:
        return json.load(f)

def save_fixtures(data):
    os.makedirs(STATE_DIR, exist_ok=True)
    p = os.path.join(STATE_DIR, "fixtures.json")
    with open(p, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)
    return p

def wait_until(fn, timeout=15, interval=0.5):
    end = time.time() + timeout
    while time.time() < end:
        try:
            r = fn()
            if r:
                return r
        except Exception:
            pass
        time.sleep(interval)
    return None
