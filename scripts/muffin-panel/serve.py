#!/usr/bin/python3
"""Loopback-only preview of the community edition cluster view. No command handlers."""
import json
import os
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

STATIC = Path("/usr/local/share/muffin-panel/public")
SNAP = Path("/run/muffin-panel/snapshot.json")
LIMIT = 512 * 1024
MIME = {".css": "text/css", ".js": "text/javascript", ".html": "text/html"}
PORT = 29121


def read_file(path, limit):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > limit:
        raise ValueError()
    # The parent directory is root-owned and not writable by this service.
    with path.open("rb") as f:
        b = f.read(limit + 1)
    if len(b) > limit:
        raise ValueError()
    return b


class View(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_GET(self):
        if self.headers.get("Host", "") not in {"127.0.0.1:29121", "localhost:29121"}:
            self.send_error(403)
            return
        if self.headers.get("Sec-Fetch-Site", "") == "cross-site" and self.path != "/":
            self.send_error(403)
            return
        try:
            if self.path == "/api/v2/muffin-cluster/snapshot":
                body = read_file(SNAP, LIMIT)
                if not isinstance(json.loads(body), dict):
                    raise ValueError()
                mime = "application/json"
            elif self.path == "/" or re.fullmatch(r"/assets/cluster-[A-Za-z0-9_-]+\.(js|css)", self.path):
                p = STATIC / ("cluster.html" if self.path == "/" else self.path[1:])
                body, mime = read_file(p, 2 * 1024 * 1024), MIME[p.suffix]
            else:
                self.send_error(404)
                return
        except (OSError, ValueError):
            self.send_error(503)
            return
        self.send_response(200)
        self.send_header("Content-Type", mime + "; charset=utf-8")
        self.send_header("Content-Disposition", "inline")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Content-Security-Policy",
                         "default-src 'none'; base-uri 'none'; script-src 'self'; "
                         "style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; "
                         "frame-ancestors 'none'; form-action 'none'")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)


if __name__ == "__main__":
    if os.getuid() == 0:
        raise SystemExit("Use the unprivileged service unit")
    ThreadingHTTPServer(("127.0.0.1", PORT), View).serve_forever()
