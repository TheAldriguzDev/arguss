"""Minimal development server for the Argus frontend.

Serves fe/src at http://localhost:5173 and maps clean URLs to HTML files
(/login -> login.html, /signup -> signup.html, /honey -> honey.html).

Run: python3 fe/server.py
"""

import os
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "src")
HOST, PORT = "localhost", 5173

class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=ROOT, **kwargs)

    def translate_path(self, path):
        fs_path = super().translate_path(path)
        if not os.path.exists(fs_path) and os.path.isfile(fs_path + ".html"):
            return fs_path + ".html"
        return fs_path

    def end_headers(self):
        # Always serve the latest files during development.
        self.send_header("Cache-Control", "no-store")
        super().end_headers()

if __name__ == "__main__":
    print(f"Argus frontend running at http://{HOST}:{PORT}")
    ThreadingHTTPServer((HOST, PORT), Handler).serve_forever()
