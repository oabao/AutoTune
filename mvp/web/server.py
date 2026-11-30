"""RSI MVP 的 Web 服务：REST API + 静态工作台（纯标准库）。

提供：
  /api/v1/*       控制平面 REST API（项目/程序/测试集/契约/目标/任务 CRUD + 运行）
  GET  /api/state 旧版工作台实时状态（兼容保留）
  GET  /          工作台页面
"""
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

STATIC_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "static")

_MIME = {
    ".html": "text/html; charset=utf-8",
    ".js": "application/javascript; charset=utf-8",
    ".css": "text/css; charset=utf-8",
}


def make_handler(holder, engine_factory, programs, default_program, api=None):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass  # 静默访问日志

        def _json(self, data, status=200):
            body = json.dumps(data, ensure_ascii=False).encode("utf-8")
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def _file(self, name):
            path = os.path.join(STATIC_DIR, name)
            if not os.path.exists(path):
                self._json({"error": "not found"}, 404)
                return
            ext = os.path.splitext(name)[1]
            body = open(path, "rb").read()
            self.send_response(200)
            self.send_header("Content-Type", _MIME.get(ext, "application/octet-stream"))
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def _read_body(self):
            length = int(self.headers.get("Content-Length", 0) or 0)
            try:
                return json.loads(self.rfile.read(length) or b"{}")
            except ValueError:
                return {}

        def _query(self):
            return {k: v[0] for k, v in parse_qs(urlparse(self.path).query).items()}

        def _v1(self, method):
            """把 /api/v1/xxx 转发给 ApiHandler，返回 (status, data)。"""
            raw = urlparse(self.path).path
            path = raw[len("/api/v1"):] if raw.startswith("/api/v1/") else None
            if path is None or api is None:
                return None
            body = self._read_body() if method == "POST" else self._query()
            return api.handle(method, path, body)

        def do_GET(self):
            v1 = self._v1("GET")
            if v1 is not None:
                self._json(v1[1], v1[0])
                return
            path = urlparse(self.path).path
            if path == "/api/state":
                state = holder["engine"].get_state()
                state["programs"] = programs
                self._json(state)
            elif path in ("/", "/index.html"):
                self._file("index.html")
            elif path in ("/app.js", "/style.css"):
                self._file(path.lstrip("/"))
            else:
                self._json({"error": "not found"}, 404)

        def do_POST(self):
            v1 = self._v1("POST")
            if v1 is not None:
                self._json(v1[1], v1[0])
                return
            path = urlparse(self.path).path
            if path == "/api/run":
                body = self._read_body()
                program = body.get("program", default_program)
                if program not in programs:
                    self._json({"error": "unknown program"}, 400)
                    return
                holder["engine"] = engine_factory(program)
                holder["engine"].run_async()
                self._json({"ok": True, "program": program})
            else:
                self._json({"error": "not found"}, 404)

    return Handler


def serve(engine_factory, programs, default_program, api=None,
          host="127.0.0.1", port=8000):
    holder = {"engine": engine_factory(default_program)}
    holder["engine"].run_async()  # 启动默认程序的优化任务
    handler = make_handler(holder, engine_factory, programs, default_program, api)
    httpd = ThreadingHTTPServer((host, port), handler)
    print(f"RSI MVP 工作台已启动: http://{host}:{port}")
    print(f"可用目标程序: {', '.join(programs)}")
    print("按 Ctrl+C 停止")
    try:
        httpd.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        httpd.server_close()
