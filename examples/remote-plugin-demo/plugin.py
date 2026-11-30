#!/usr/bin/env python3
"""Demo 外部插件：实现 RSI 外部插件 HTTP 线协议（P2）。

协议：
  GET  /healthz                          -> 200 {"ok": true}
  POST /invoke  {"method","context"}      -> adapter.Result JSON

端口与 token 由平台经 RSI_PLUGIN_PORT / RSI_PLUGIN_TOKEN 注入。
仅用 Python 标准库，任意支持 python3 的宿主均可运行。
"""

import json
import os
from http.server import BaseHTTPRequestHandler, HTTPServer

TOKEN = os.environ.get("RSI_PLUGIN_TOKEN", "")
PORT = int(os.environ.get("RSI_PLUGIN_PORT", "18080"))


def result(status="SUCCESS", **kwargs):
    payload = {"status": status}
    payload.update(kwargs)
    return payload


def handle_invoke(method, context):
    """按 method 分发，返回 Result dict。"""
    if method == "discover":
        return result(
            status="SUCCESS",
            data={
                "language": "python",
                "module": "demo",
                "remote": True,
                "capabilities": ["program_discovery", "parameter_discovery"],
            },
        )
    if method == "inspect":
        return result(status="SUCCESS", data={"module": "demo", "remote": True})
    if method == "health_check":
        return result(status="SUCCESS", health="HEALTHY")
    if method == "collect_metrics":
        return result(
            status="SUCCESS",
            metrics={"requests": {"value": 42, "unit": "count"}},
        )
    if method == "discover_parameters":
        return result(
            status="SUCCESS",
            parameters=[
                {
                    "name": "worker_threads",
                    "type": "integer",
                    "default": 4,
                    "minimum": 1,
                    "maximum": 64,
                    "risk": "medium",
                    "restart_required": True,
                }
            ],
        )
    return result(status="FAILED", error="not implemented: %s" % method)


class Handler(BaseHTTPRequestHandler):
    def _authorized(self):
        return self.headers.get("Authorization") == "Bearer " + TOKEN

    def _write_json(self, code, payload):
        body = json.dumps(payload).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path != "/healthz":
            self._write_json(404, {"error": "not found"})
            return
        if not self._authorized():
            self._write_json(401, {"error": "unauthorized"})
            return
        self._write_json(200, {"ok": True})

    def do_POST(self):
        if self.path != "/invoke":
            self._write_json(404, {"error": "not found"})
            return
        if not self._authorized():
            self._write_json(401, {"error": "unauthorized"})
            return
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length) if length else b"{}"
        try:
            req = json.loads(raw.decode("utf-8"))
        except json.JSONDecodeError:
            self._write_json(400, {"error": "bad json"})
            return
        self._write_json(200, handle_invoke(req.get("method", ""), req.get("context", {})))

    def log_message(self, fmt, *args):
        # 静默访问日志，避免污染子进程 stdout。
        return


def main():
    server = HTTPServer(("127.0.0.1", PORT), Handler)
    server.serve_forever()


if __name__ == "__main__":
    main()
