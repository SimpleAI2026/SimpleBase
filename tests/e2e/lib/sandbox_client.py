#!/usr/bin/env python3
"""SimpleBase E2B 沙盒的最小标准库客户端，供 sandbox-run.sh 编排使用。"""

import argparse
import base64
import json
import struct
import sys
import urllib.error
import urllib.parse
import urllib.request


def request(args, method, path, body=None):
    headers = {"X-API-Key": args.api_key, "X-SimpleBase-Project": args.project}
    if args.sandbox:
        headers["E2b-Sandbox-Id"] = args.sandbox
    if body is not None:
        body = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(args.url.rstrip("/") + path, data=body, method=method, headers=headers)
    try:
        return urllib.request.urlopen(req, timeout=None)
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode(errors="replace")[:2000]
        raise RuntimeError(f"{method} {path}: HTTP {exc.code}: {detail}") from exc


def create(args):
    mounts = [{"host": args.host, "guest": args.guest, "read_only": True}]
    for item in args.extra_mount:
        host, separator, guest = item.partition("=")
        if not separator or not host or not guest:
            raise RuntimeError(f"invalid --extra-mount {item!r}")
        mounts.append({"host": host, "guest": guest, "read_only": True})
    body = {
        "metadata": {"name": args.name},
        "timeout": args.timeout,
        "readonly_mounts": mounts,
    }
    with request(args, "POST", "/e2b/sandboxes", body) as response:
        result = json.load(response)
    print(result["sandboxID"])


def read_file(args):
    path = "/files?" + urllib.parse.urlencode({"path": args.path})
    with request(args, "GET", path) as response, open(args.output, "wb") as output:
        while True:
            chunk = response.read(64 * 1024)
            if not chunk:
                break
            output.write(chunk)


def read_exact(response, size):
    data = bytearray()
    while len(data) < size:
        chunk = response.read(size - len(data))
        if not chunk:
            raise RuntimeError("truncated process stream")
        data.extend(chunk)
    return bytes(data)


def execute(args):
    envs = {}
    for item in args.env:
        key, separator, value = item.partition("=")
        if not separator or not key:
            raise RuntimeError(f"invalid --env {item!r}")
        envs[key] = value
    process = {"cmd": "/bin/sh", "args": ["-c", args.shell], "envs": envs}
    if args.cwd:
        process["cwd"] = args.cwd
    response = request(args, "POST", "/process.Process/Start", {"process": process})
    exit_code = None
    with response, open(args.log, "ab") as log:
        while True:
            header = response.read(5)
            if not header:
                break
            if len(header) != 5:
                raise RuntimeError("truncated process frame header")
            flags, size = header[0], struct.unpack(">I", header[1:])[0]
            if size > 1024 * 1024:
                raise RuntimeError("process frame is too large")
            body = json.loads(read_exact(response, size))
            if flags & 2:
                if body.get("error"):
                    raise RuntimeError(body["error"].get("message") or body["error"].get("code"))
                break
            event = body.get("event") or {}
            data = event.get("data") or {}
            for stream in ("stdout", "stderr", "pty"):
                if data.get(stream):
                    log.write(base64.b64decode(data[stream]))
                    log.flush()
            if event.get("end"):
                exit_code = int(event["end"].get("exitCode", 1))
    if exit_code is None:
        raise RuntimeError("process stream ended without an exit event")
    return exit_code


def delete(args):
    with request(args, "DELETE", "/e2b/sandboxes/" + urllib.parse.quote(args.sandbox)):
        pass


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", required=True)
    parser.add_argument("--api-key", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--sandbox", default="")
    commands = parser.add_subparsers(dest="command", required=True)

    create_parser = commands.add_parser("create")
    create_parser.add_argument("--host", required=True)
    create_parser.add_argument("--guest", required=True)
    create_parser.add_argument("--extra-mount", action="append", default=[])
    create_parser.add_argument("--name", default="ui-e2e-runner")
    create_parser.add_argument("--timeout", type=int, default=5400)

    exec_parser = commands.add_parser("exec")
    exec_parser.add_argument("--shell", required=True)
    exec_parser.add_argument("--cwd", default="/workspace")
    exec_parser.add_argument("--env", action="append", default=[])
    exec_parser.add_argument("--log", required=True)

    read_parser = commands.add_parser("read")
    read_parser.add_argument("--path", required=True)
    read_parser.add_argument("--output", required=True)

    commands.add_parser("delete")
    args = parser.parse_args()
    try:
        if args.command == "create":
            create(args)
            return 0
        if args.command == "exec":
            return execute(args)
        if args.command == "read":
            read_file(args)
            return 0
        if args.command == "delete":
            delete(args)
            return 0
    except (RuntimeError, OSError, ValueError, KeyError) as exc:
        print(f"sandbox client: {exc}", file=sys.stderr)
        return 1
    return 2


if __name__ == "__main__":
    sys.exit(main())
