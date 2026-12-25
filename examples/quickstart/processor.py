#!/usr/bin/env python3
"""A custom processor: a plain HTTP endpoint, here using only the standard library.

Wolveflow POSTs one JSON object per step run:
  inputs  outputs of upstream steps, keyed by step name
  input   fields picked out for this step by its input_mappings
  config  the processor's configuration values, with secrets resolved
Whatever JSON object it returns becomes the step's output.

Two operations are served:
  POST /shout  {"input": {"text": ...}}   -> {"text": "<TEXT>!"}
  POST /count  {"input": {"text": ...}}   -> {"words": n, "chars": n}

Usage: processor.py [port]   (default 9099)
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer


def shout(req):
    text = str(req.get("input", {}).get("text", ""))
    return {"text": text.upper() + "!"}


def count(req):
    text = str(req.get("input", {}).get("text", ""))
    return {"words": len(text.split()), "chars": len(text)}


ROUTES = {"/shout": shout, "/count": count}


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        op = ROUTES.get(self.path)
        if op is None:
            self.send_error(404)
            return
        req = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        if "--debug" in sys.argv:
            print(json.dumps(req), file=sys.stderr, flush=True)
        body = json.dumps(op(req)).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    port = int(next((a for a in sys.argv[1:] if a.isdigit()), "9099"))
    HTTPServer(("127.0.0.1", port), Handler).serve_forever()
