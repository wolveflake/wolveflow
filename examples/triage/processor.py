#!/usr/bin/env python3
"""The support desk's processors: plain HTTP endpoints, standard library only.

Wolveflow POSTs one JSON object per step run and the JSON object returned
becomes the step's output (see examples/quickstart/README.md). The data here
is fixtures, so every run gives the same answer:

  POST /ticket          open a ticket for a routed request
  POST /billing/account a customer's plan and recent invoices
  POST /billing/reply   draft a billing answer from the account fields
  POST /support/status  service incidents that match the request
  POST /support/reply   draft a technical answer from the matching incidents

Usage: processor.py [port]   (default 9098)
"""
import hashlib
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

ACCOUNTS = {
    "acme": {
        "plan": "Team, $49/month",
        "invoices": [
            {"id": "INV-1042", "date": "2026-12-01", "amount": 49.0},
            {"id": "INV-1043", "date": "2026-12-01", "amount": 49.0},
            {"id": "INV-0987", "date": "2026-11-01", "amount": 49.0},
        ],
    },
    "globex": {
        "plan": "Starter, $19/month",
        "invoices": [{"id": "INV-2210", "date": "2026-12-01", "amount": 19.0}],
    },
}

INCIDENTS = [
    {"id": "INC-311", "component": "dashboard", "status": "investigating",
     "summary": "The dashboard fails to load for some workspaces since 09:40 UTC."},
    {"id": "INC-305", "component": "login", "status": "resolved",
     "summary": "Single sign-on logins timed out between 02:10 and 02:55 UTC."},
]


def field(req, name, default=""):
    return req.get("input", {}).get(name) or default


def ticket(req):
    message = str(field(req, "message"))
    queue = str(field(req, "queue", "general"))
    if queue == "continue":
        queue = "general"
    digest = hashlib.sha256(message.encode()).hexdigest()[:6].upper()
    return {
        "ticket_id": f"T-{digest}",
        "queue": queue,
        "customer": field(req, "customer", "unknown"),
        "message": message,
        "routing_reason": field(req, "reason"),
    }


def billing_account(req):
    customer = str(field(req, "customer"))
    account = ACCOUNTS.get(customer)
    if account is None:
        return {"customer": customer, "found": False, "invoices": []}
    invoices = account["invoices"]
    dates = [i["date"] for i in invoices]
    duplicates = [i["id"] for i in invoices if dates.count(i["date"]) > 1]
    return {"customer": customer, "found": True, "plan": account["plan"],
            "invoices": invoices, "duplicate_invoices": duplicates}


def billing_reply(req):
    account = req.get("input", {})
    if not account.get("found"):
        reply = "We couldn't find a billing account for this customer. A billing specialist will follow up."
    elif account.get("duplicate_invoices"):
        dup = account["duplicate_invoices"]
        reply = (f"You were billed twice ({', '.join(dup)}). We've refunded {dup[-1]}; "
                 "it reaches your card in 5-10 business days.")
    else:
        latest = account["invoices"][0]
        reply = f"Your latest invoice is {latest['id']} for ${latest['amount']:.2f} on the {account['plan']} plan."
    return {"ticket_id": field(req, "ticket_id"), "desk": "billing", "reply": reply}


def support_status(req):
    words = set(str(field(req, "message")).lower().replace(".", " ").split())
    matching = [i for i in INCIDENTS if i["component"] in words]
    return {"incidents": matching, "open_incidents": [i["id"] for i in matching if i["status"] != "resolved"]}


def support_reply(req):
    status = req.get("input", {})
    incidents = status.get("incidents") or []
    if status.get("open_incidents"):
        incident = next(i for i in incidents if i["id"] in status["open_incidents"])
        reply = f"This is a known issue ({incident['id']}): {incident['summary']} We'll update you when it's fixed."
    elif incidents:
        reply = f"{incidents[0]['summary']} That incident is resolved; please try again and reply if it persists."
    else:
        reply = "No known incident matches this. An engineer will reproduce it and follow up."
    return {"ticket_id": field(req, "ticket_id"), "desk": "technical", "reply": reply}


ROUTES = {
    "/ticket": ticket,
    "/billing/account": billing_account,
    "/billing/reply": billing_reply,
    "/support/status": support_status,
    "/support/reply": support_reply,
}


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        op = ROUTES.get(self.path)
        if op is None:
            self.send_error(404)
            return
        req = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        if "--debug" in sys.argv:
            print(self.path, json.dumps(req), file=sys.stderr, flush=True)
        body = json.dumps(op(req)).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    port = int(next((a for a in sys.argv[1:] if a.isdigit()), "9098"))
    HTTPServer(("127.0.0.1", port), Handler).serve_forever()
