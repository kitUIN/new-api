"""Run real gateway executables against disposable, local-only test data."""
import argparse
import concurrent.futures
import contextlib
import http.server
import json
import os
from pathlib import Path
import secrets
import socket
import sqlite3
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request

MODEL = "ci-fixed-price"
KEY = secrets.token_hex(24)
USER = 501
BALANCE = 1000000
HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def eventually(predicate, description, timeout=20):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if predicate():
            return
        time.sleep(0.1)
    raise TimeoutError(description)


class Upstream(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.path != "/v1/chat/completions" or payload["model"] != MODEL:
            self.send_error(400)
            return
        self.server.calls += 1
        self.server.arrived.set()
        if payload.get("stream"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            chunk = {"id": "ci", "object": "chat.completion.chunk", "model": MODEL,
                     "choices": [{"index": 0, "delta": {"content": "hello"}}]}
            # The relay holds the last chunk to inspect final usage. Send two.
            self.wfile.write((f"data: {json.dumps(chunk)}\n\n" * 2).encode())
            self.wfile.flush()
            self.server.release.wait(15)
            return
        if not self.server.release.wait(15):
            self.send_error(504)
            return
        reply = {"id": "ci", "model": MODEL, "object": "chat.completion",
                 "choices": [{"index": 0, "message": {"role": "assistant", "content": "ok"},
                              "finish_reason": "stop"}],
                 "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}
        body = json.dumps(reply).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def seed(db, upstream):
    with db:
        db.execute('INSERT INTO users(id,username,password,role,status,quota,"group",setting) '
                   "VALUES(?, 'ci-user', 'disabled', 1, 1, ?, 'default', '{}')", (USER, BALANCE))
        db.execute('INSERT INTO tokens(user_id,key,name,status,remain_quota,"group",expired_time) '
                   "VALUES(?, ?, 'ci-token', 1, ?, 'default', -1)", (USER, KEY, BALANCE))
        db.execute('INSERT INTO channels(id,type,key,status,name,base_url,models,"group",weight,priority) '
                   "VALUES(501, 1, 'local', 1, 'ci-channel', ?, ?, 'default', 1, 0)",
                   (f"http://127.0.0.1:{upstream.server_port}", MODEL))
        db.execute('INSERT INTO abilities("group",model,channel_id,enabled,priority,weight) '
                   "VALUES('default', ?, 501, 1, 0, 1)", (MODEL,))
        db.executemany("INSERT OR REPLACE INTO options(key,value) VALUES(?,?)", [
            ("ModelPrice", json.dumps({MODEL: 1})), ("LogConsumeEnabled", "true"),
            ("performance_setting.monitor_enabled", "false"),
            ("RelayConcurrency", '{"group_default":1,"user_default":1,"queue_limit":0}')])


@contextlib.contextmanager
def gateway(binary, root, redis="", role="master"):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    url = f"http://127.0.0.1:{port}"
    # Never pass the parent process' database settings or load a checkout .env.
    env = {k: os.environ[k] for k in ("PATH", "SystemRoot", "WINDIR", "TMP", "TEMP",
                                      "TMPDIR", "SYSTEMROOT") if k in os.environ}
    env.update(PORT=str(port), NODE_TYPE=role, NODE_NAME=role, SQLITE_PATH=str(root / "test.db"),
               REDIS_CONN_STRING=redis, RELAY_MAX_ATTEMPTS="1", HOME=str(root),
               GLOBAL_API_RATE_LIMIT_ENABLE="false", GLOBAL_WEB_RATE_LIMIT_ENABLE="false")
    with tempfile.TemporaryDirectory(dir=root) as work, tempfile.TemporaryFile() as log:
        p = subprocess.Popen([binary], env=env, cwd=work, stdout=log, stderr=subprocess.STDOUT)
        try:
            def ready():
                check(p.poll() is None, f"{binary.name} exited before startup")
                try:
                    with HTTP.open(url + "/api/status", timeout=2) as response:
                        status = json.load(response)
                    return status["success"] and bool(status["data"]["version"])
                except (urllib.error.URLError, TimeoutError):
                    return False
            eventually(ready, "status endpoint never became ready", 60)
            with HTTP.open(url + "/", timeout=5) as response:
                check(b"<script" in response.read(), "missing embedded frontend")
            print(f"ready: {binary.name} ({role})", flush=True)
            yield url
            check(p.poll() is None, "gateway died during test")
            p.terminate()
            code = p.wait(timeout=30)
            check(os.name == "nt" or code == 0, f"unclean SIGTERM exit: {code}")
        except BaseException:
            if p.poll() is None:
                p.kill()
                p.wait()
            log.seek(0)
            print(log.read()[-4000:].decode("utf-8", errors="replace").replace(KEY, "[test key]"))
            raise


def request(url, stream=False):
    body = json.dumps({"model": MODEL, "stream": stream,
                       "messages": [{"role": "user", "content": "ping"}]}).encode()
    return urllib.request.Request(url + "/v1/chat/completions", body,
                                  {"Authorization": "Bearer sk-" + KEY, "Content-Type": "application/json"})


def relay(url, expected=200):
    try:
        with HTTP.open(request(url), timeout=20) as response:
            data = json.load(response)
            check(expected == response.status and data["choices"][0]["message"]["content"] == "ok",
                  f"expected HTTP {expected}, got {response.status}")
    except urllib.error.HTTPError as err:
        check(err.code == expected, f"expected HTTP {expected}, got {err.code}: {err.read()[:512]}")


def settled(db, calls, rejected=0):
    def consistent():
        user = db.execute("SELECT quota FROM users WHERE id=?", (USER,)).fetchone()
        token = db.execute("SELECT remain_quota FROM tokens WHERE key=?", (KEY,)).fetchone()
        logs = db.execute("SELECT count(*),sum(quota),sum(type=7),sum(quota=0) FROM logs WHERE user_id=?",
                          (USER,)).fetchone()
        consistent.last = user, token, logs
        return user == token == (BALANCE - calls,) and logs == (calls + rejected, calls, 0, rejected)
    try:
        eventually(consistent, f"incorrect wallet, token or terminal logs after {calls} calls, {rejected} rejections", 10)
    except TimeoutError:
        print("last wallet, token, logs:", consistent.last)
        raise


def cluster(args, db, root, upstream):
    def docker(*cmd):
        return subprocess.check_output(["docker", *cmd], text=True, timeout=10).strip()

    def redis(*cmd):
        return int(docker("exec", args.redis_container, "redis-cli", "--raw", *cmd))

    port = docker("port", args.redis_container, "6379/tcp").splitlines()[0].rsplit(":", 1)[1]
    address = f"redis://127.0.0.1:{int(port)}/0"
    check(redis("DBSIZE") == 0, "requires a dedicated empty Redis container")
    prefix = "new-api:{relay}:"

    def drained():
        return all(redis(op, prefix + key) == 0 for op, key in [
            ("ZCARD", "leases"), ("HLEN", "live"), ("HLEN", "queued"),
            ("ZCARD", "group:default:run"), ("XLEN", "events")])

    with gateway(args.binary, root, address) as first, gateway(args.binary, root, address, "slave") as second:
        expected = upstream.calls
        upstream.arrived.clear()
        upstream.release.clear()
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            running = pool.submit(relay, first)
            try:
                check(upstream.arrived.wait(10), "first gateway never reached upstream")
                check(redis("ZCARD", prefix + "leases") == 1, "missing lease in shared Redis")
                relay(second, 429)
            finally:
                upstream.release.set()
            running.result()
            expected += 1
            settled(db, expected, 1)
            eventually(drained, "leases or stream not drained")
            check(redis("CLIENT", "KILL", "TYPE", "normal", "SKIPME", "yes") > 0, "no Redis clients")
            relay(second)
            expected += 1
            rejected = 1
            settled(db, expected, rejected)
            deadline = time.monotonic() + args.soak
            while time.monotonic() < deadline:
                upstream.arrived.clear()
                upstream.release.clear()
                running = pool.submit(relay, second)
                try:
                    check(upstream.arrived.wait(10), "soak stalled")
                    futures = [pool.submit(relay, url, 429) for url in (first, second, first)]
                    for future in futures:
                        future.result()
                finally:
                    upstream.release.set()
                running.result()
                expected += 1
                rejected += len(futures)
                settled(db, expected, rejected)
            check(upstream.calls == expected, "a rejected request reached upstream")
            print(f"cluster: {expected} charged, {rejected} rejected, Redis reconnected", flush=True)
    eventually(drained, "shutdown left leases or unconsumed events")
    settled(db, expected, rejected)
    # Give the second process one queue slot. The first request disconnects
    # mid-stream while its upstream is still blocked, without a [DONE] event.
    with db:
        db.execute("UPDATE options SET value=? WHERE key='RelayConcurrency'",
                   ('{"group_default":1,"user_default":1,"queue_limit":1}',))
    with gateway(args.binary, root, address) as first, gateway(args.binary, root, address, "slave") as second:
        upstream.release.clear()
        with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
            try:
                with HTTP.open(request(first, stream=True), timeout=10) as stream:
                    check(b"hello" in stream.readline(), "SSE did not start")
                    waiting = pool.submit(relay, second)
                    eventually(lambda: redis("HLEN", prefix + "queued") == 1, "request never queued", 5)
                    check(upstream.calls == expected + 1, "queued request reached upstream early")
                # The queue must progress before the mock is allowed to finish.
                eventually(lambda: upstream.calls == expected + 2, "SSE disconnect leaked its slot", 8)
            finally:
                upstream.release.set()
            waiting.result()
        eventually(drained, "SSE cancellation left active work")
        settled(db, expected + 2, rejected)
        queue_ms = max(json.loads(row[0] or "{}").get("concurrency_queue_ms", 0)
                       for row in db.execute("SELECT other FROM logs WHERE user_id=? ORDER BY id DESC LIMIT 2", (USER,)))
        check(queue_ms > 0, "missing recorded queue time")
        print(f"SSE cancelled, queued request waited {queue_ms} ms, no pending events")
    eventually(drained, "restart left stale leases")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--compat", type=Path)
    parser.add_argument("--redis-container", help="dedicated, empty container with port 6379 published locally")
    parser.add_argument("--soak", type=int, default=0)
    args = parser.parse_args()
    args.binary = args.binary.resolve(strict=True)
    old = args.compat.resolve(strict=True) if args.compat else args.binary
    with tempfile.TemporaryDirectory() as work, http.server.ThreadingHTTPServer(("127.0.0.1", 0), Upstream) as upstream:
        root = Path(work)
        upstream.calls = 0
        upstream.arrived = threading.Event()
        upstream.release = threading.Event()
        upstream.release.set()
        threading.Thread(target=upstream.serve_forever, daemon=True).start()
        with contextlib.ExitStack() as stack:
            stack.callback(upstream.shutdown)
            with gateway(old, root):
                pass
            db = stack.enter_context(contextlib.closing(sqlite3.connect(root / "test.db")))
            seed(db, upstream)
            sequence = [args.binary, old, args.binary] if args.compat else [args.binary, args.binary]
            for count, binary in enumerate(sequence, 1):
                with gateway(binary, root) as url:
                    relay(url)
                    settled(db, count)
                check(upstream.calls == count, "unexpected upstream replay")
                settled(db, count)
            if args.redis_container:
                cluster(args, db, root, upstream)
            check(db.execute("PRAGMA integrity_check").fetchone() == ("ok",), "database integrity check failed")
            print("gateway lifecycle passed")


if __name__ == "__main__":
    main()
