#!/usr/bin/env python3
"""本机靶场：给 Lance 的自主渗透引擎一个真实、无害、明确授权的目标。

只用标准库，绑 127.0.0.1:18099，无写操作、无外部依赖。
存在的意义：演示/验收时引擎打的是这个靶场，而不是去碰平台自己或已删除的实例。
"""
import json
import http.server
import socketserver

ADDR = ("127.0.0.1", 18099)


class Handler(http.server.BaseHTTPRequestHandler):
    server_version = "LabTarget/0.3"
    sys_version = ""

    def _send(self, code, body, extra=None, ctype="text/html; charset=utf-8"):
        raw = body.encode() if isinstance(body, str) else body
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("X-Lab-Flavor", "training")
        for k, v in (extra or {}).items():
            self.send_header(k, v)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(raw)

    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):  # noqa: C901 - 靶场路由就这几条，直白点更好读
        p = self.path.split("?")[0]
        if p == "/":
            self._send(200, """<!doctype html><html><head><title>Lab Portal</title></head>
<body><h1>内部训练站</h1>
<form action="/login" method="post"><input name="user"><input name="pass" type="password"></form>
<script src="/static/app.js"></script></body></html>""")
        elif p == "/login":
            self._send(200, "<h1>登录</h1><p>用户名或口令错误</p>")
        elif p == "/api/me":
            self._send(401, json.dumps({"error": "unauthorized"}), ctype="application/json")
        elif p == "/api/users":
            # 故意留的未授权面：能读到一份最小用户清单（靶场数据，全是假的）
            self._send(200, json.dumps({"users": [{"id": 1, "name": "alice"}, {"id": 2, "name": "bob"}]}),
                       ctype="application/json")
        elif p == "/admin":
            self._send(403, "<h1>403</h1>")
        elif p == "/robots.txt":
            self._send(200, "User-agent: *\nDisallow: /admin\nDisallow: /api/\n", ctype="text/plain")
        elif p == "/static/app.js":
            self._send(200, "console.log('lab');\nfetch('/api/me');\n", ctype="text/javascript")
        elif p == "/.well-known/security.txt":
            self._send(200, "Contact: lab@localhost\n", ctype="text/plain")
        else:
            self._send(404, "<h1>404</h1>")

    def log_message(self, format, *args):  # noqa: A002 - 覆盖父类签名，安静点别刷屏
        pass


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


if __name__ == "__main__":
    with Server(ADDR, Handler) as httpd:
        print(f"lab target on http://{ADDR[0]}:{ADDR[1]}", flush=True)
        httpd.serve_forever()
