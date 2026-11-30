"""标准库 http.server 实现的 REST API + 静态文件服务。"""
from __future__ import annotations

import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

STATIC_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "static")

CONTENT_TYPES = {
    ".html": "text/html; charset=utf-8",
    ".js": "application/javascript; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".json": "application/json; charset=utf-8",
    ".png": "image/png",
    ".svg": "image/svg+xml",
    ".ico": "image/x-icon",
}


def _safe_static_path(rel_path: str) -> str:
    """防止目录穿越：规范化后必须仍位于 STATIC_DIR 内。"""
    rel = rel_path.lstrip("/")
    if rel in ("", "index.html"):
        rel = "index.html"
    full = os.path.normpath(os.path.join(STATIC_DIR, rel))
    if not full.startswith(os.path.normpath(STATIC_DIR)):
        return ""
    return full


def make_handler(engine):
    """把共享 engine 闭包进请求处理器。"""

    class Handler(BaseHTTPRequestHandler):
        def _send_json(self, obj, status: int = 200):
            body = json.dumps(obj, ensure_ascii=False).encode("utf-8")
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def _send_file(self, path: str):
            if not path or not os.path.isfile(path):
                self.send_error(404, "Not Found")
                return
            ext = os.path.splitext(path)[1].lower()
            ctype = CONTENT_TYPES.get(ext, "application/octet-stream")
            with open(path, "rb") as f:
                body = f.read()
            self.send_response(200)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):  # noqa: N802
            path = self.path.split("?")[0]
            if path in ("/", "/index.html"):
                self._send_file(os.path.join(STATIC_DIR, "index.html"))
            elif path == "/api/state":
                self._send_json({"ok": True, "state": engine.state.snapshot()})
            else:
                self._send_file(_safe_static_path(path))

        def do_POST(self):  # noqa: N802
            path = self.path.split("?")[0]
            if path != "/api/run":
                self._send_json({"ok": False, "error": "Not Found"}, 404)
                return
            length = int(self.headers.get("Content-Length", "0"))
            body = self.rfile.read(length) if length else b"{}"
            try:
                payload = json.loads(body.decode("utf-8"))
            except (json.JSONDecodeError, UnicodeDecodeError):
                self._send_json({"ok": False, "error": "非法 JSON"}, 400)
                return
            program = payload.get("program")
            if program not in engine.state.programs:
                self._send_json({"ok": False, "error": "未知程序：%s" % program}, 400)
                return
            result = engine.start(program)
            self._send_json(result)

        def log_message(self, format, *args):  # noqa: A002
            # 安静输出，避免控制台刷屏
            return

    return Handler


def create_server(engine, host: str = "127.0.0.1", port: int = 8000) -> ThreadingHTTPServer:
    handler = make_handler(engine)
    return ThreadingHTTPServer((host, port), handler)
