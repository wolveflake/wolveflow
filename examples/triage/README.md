# Support triage

A webhook receives a customer message. The AI Router decides whether it is a billing or a technical problem, a ticket is opened, and the matching desk, a sub-workflow, looks up what it needs and drafts a reply. It runs on your machine with no account and no API key.

```sh
# 1. Start the local runtime. The desk processors are served on localhost,
#    so outbound calls to local addresses must be allowed.
wolveflow serve --allow-local-network
# from a checkout: bazel run //:wolveflow -- serve --allow-local-network

# 2. In another terminal:
examples/triage/run.sh
```

```
registered 6 processors, services support-triage, billing-desk, tech-desk; webhook http://127.0.0.1:8080/v1/hooks/local/support
router: mock (no model, no API key)

== "I was charged twice on my last invoice, please refund one."
run ef85dce4-…: COMPLETED
  classify        -> billing (mock): [mock] the request mentions "charges", "invoices", "refunds", from the "billing" route
  billing_desk    -> ticket T-CA9B34, sub-workflow billing-desk 5cb52879-…
    reply         -> You were billed twice (INV-1042, INV-1043). We've refunded INV-1043; it reaches your card in 5-10 business days.

== "The dashboard shows an error and won't load since this morning."
run 4bdb6839-…: COMPLETED
  classify        -> technical (mock): [mock] the request mentions "errors", "dashboard", from the "technical" route
  technical_desk  -> ticket T-777844, sub-workflow tech-desk 140d5315-…
    reply         -> This is a known issue (INC-311): The dashboard fails to load for some workspaces since 09:40 UTC. We'll update you when it's fixed.
```

Each invocation rotates the signing key for the demo support webhook. Run one copy at a time against a given runtime.

Open http://127.0.0.1:8080/ to see these runs and their step graphs.

Send your own messages with `examples/triage/run.sh "My login keeps failing" "Can I talk to someone?"`. A message that fits neither desk goes to `continue` and gets a ticket in the general queue.

## How it fits together

```
webhook /v1/hooks/local/support
  └─ classify (AI Router: triage-router)
       ├─ billing   → billing_desk   (open-ticket) → sub-workflow billing-desk: account → reply
       ├─ technical → technical_desk (open-ticket) → sub-workflow tech-desk:    status  → reply
       └─ continue  → general_queue  (open-ticket)
```

- **Routes live on the processor.** `processors/triage-router.json` lists `billing` and `technical` with a description of each. A step joins a route with `"dependencies": [{"step_id": 1, "branches": ["billing"]}]`. Only the selected route's steps run.
- **The router echoes its input.** `classify` returns `{"result": {"route", "reason", "provider", "model", "input"}}`, so later steps read the original message as `classify.result.input.prompt`.
- **A sub-workflow's entry is the parent step's output.** `billing_desk` runs `open-ticket` and then starts `billing-desk`, whose steps read the ticket as `entry.ticket_id`, `entry.customer` and `entry.message`.
- **Map fields, not whole steps.** `billing-desk`'s reply step maps `account.found`, `account.plan` and so on. Every upstream output is also available, unmapped, under `inputs`.

## Mock mode and a real model

`triage-router` sets `"provider": "mock"`. The mock router makes no model call. It picks the route whose name and description share the most words with the message, so the same message always takes the same route. Every mock reason starts with `[mock]`, and the run records `provider: mock`, `model: keyword-match`, so a mock decision can't be mistaken for a model's.

To run the same definitions with Claude:

```sh
ANTHROPIC_API_KEY=sk-ant-... examples/triage/run.sh --real
```

`--real` stores the key in the runtime's secret store as `triage-demo/anthropic_api_key` and switches the router to `"provider": "anthropic"` with a reference to that secret. The saved processor holds only the reference. Lines then read `(anthropic)` and the reason is the model's own sentence. If the call fails, for example with a bad key, the run still completes. The router falls back to `continue`, and the error is printed under `classify`. Run `run.sh` without `--real` to go back to mock mode.

## Replace a processor with your own

Each desk step is a plain HTTP endpoint. `processor.py` serves all of them with fixture data. To answer billing tickets from your own code, serve an endpoint that takes the fields `billing-desk` maps and returns a `reply`:

```python
# my_reply.py: python3 my_reply.py, then point billing-reply at it
import json
from http.server import BaseHTTPRequestHandler, HTTPServer

class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        i = req["input"]  # ticket_id, message, found, plan, invoices, duplicate_invoices
        body = json.dumps({"ticket_id": i["ticket_id"], "desk": "billing",
                           "reply": f"Hi! You're on {i.get('plan')}. We're on it."}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers()
        self.wfile.write(body)

HTTPServer(("127.0.0.1", 3000), Handler).serve_forever()
```

Then change the URL in `processors/billing-reply.json` to `http://127.0.0.1:3000/` and run `run.sh` again. The service doesn't change: the `reply` step now calls your endpoint. Start the runtime with `--allow-local-network` for endpoints on your machine.

## What's here

| File | What it is |
|---|---|
| `processors/triage-router.json` | The AI Router processor: provider, instruction, and the `billing` and `technical` routes. |
| `processors/*.json` (others) | The desk processors, each pointing at one endpoint of `processor.py`. |
| `processor.py` | The desk endpoints, standard library only, with fixture accounts and incidents. |
| `services/support-triage.json` | The entry service: classify, then one branch per route. |
| `services/billing-desk.json`, `services/tech-desk.json` | The desk sub-workflows. |
| `trigger.json` | A generic webhook at `/v1/hooks/local/support`, signed with HMAC-SHA256 (`X-Webhook-Signature`). |
| `run.sh` | Registers everything, sends signed requests to the webhook, and prints each run. It is safe to re-run. |

The local runtime serves the AI Router in-process, so nothing else needs to run. CI runs this example in mock mode against the real runtime binary (`//examples/triage:triage_test`).
