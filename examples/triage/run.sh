#!/usr/bin/env bash
#
# Support triage: a webhook receives a customer message, the AI Router picks
# the billing or technical desk, and that desk's sub-workflow drafts a reply.
#
# Prerequisites: a local runtime started with --allow-local-network (the desk
# processors are served on localhost), plus curl, openssl and python3.
#
#   wolveflow serve --allow-local-network
#     (from a checkout: bazel run //:wolveflow -- serve --allow-local-network)
#   examples/triage/run.sh                       # two sample requests, mock router
#   examples/triage/run.sh "My login is broken"  # your own messages
#   ANTHROPIC_API_KEY=sk-ant-... examples/triage/run.sh --real
#
# Without --real the router runs with provider "mock": it matches words against
# the route descriptions, needs no account or key, and says "[mock]" in every
# reason. With --real the same definitions run against Anthropic; the key is
# stored in the runtime's secret store, never in the processor definition.
#
# Environment: WOLVEFLOW_URL (default http://127.0.0.1:8080),
#              PROCESSOR_PORT (default 9098), CUSTOMER (default acme).
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
URL="${WOLVEFLOW_URL:-http://127.0.0.1:8080}"
PORT="${PROCESSOR_PORT:-9098}"
CUSTOMER="${CUSTOMER:-acme}"
WEBHOOK_SECRET="$(openssl rand -hex 32)"

REAL=0
if [[ "${1:-}" == "--real" ]]; then REAL=1; shift; fi
MESSAGES=("$@")
if [[ ${#MESSAGES[@]} -eq 0 ]]; then
  MESSAGES=(
    "I was charged twice on my last invoice, please refund one."
    "The dashboard shows an error and won't load since this morning."
  )
fi

json() { python3 -c "import json,sys; d=json.load(sys.stdin); print(eval(sys.argv[1], {'d': d, 'json': json}))" "$1"; }
api() { # api METHOD PATH [BODY_FILE]
  local args=(-sS -X "$1" "$URL$2" -H 'Content-Type: application/json' -w '\n%{http_code}')
  [[ $# -ge 3 ]] && args+=(--data-binary @"$3")
  local out code
  out="$(curl "${args[@]}")"
  code="${out##*$'\n'}"; out="${out%$'\n'*}"
  if [[ "$code" != 2* ]]; then echo "$1 $2 failed ($code): $out" >&2; exit 1; fi
  printf '%s' "$out"
}
with_port() { # copy a JSON file, pointing processor URLs at $PORT
  local tmp; tmp="$(mktemp)"; sed "s/127.0.0.1:9098/127.0.0.1:$PORT/" "$1" > "$tmp"; echo "$tmp"
}
wait_done() { # wait_done RUN_ID -> prints final status
  for _ in $(seq 1 80); do
    status="$(api GET "/v1/workflows/$1" | json "d['workflowState']['status']")"
    case "$status" in COMPLETED|FAILED|CANCELLED) echo "$status"; return;; esac
    sleep 0.25
  done
  echo "TIMEOUT"
}
event() { api GET "/v1/events/$1" | json "json.dumps(d['event']['event'], sort_keys=True)"; }
step() { # step RUN_ID STEP_ID FIELD -> a field of the step's state, empty if the step never ran
  api GET "/v1/workflow/state/$1" | json "d['workflowState']['steps'].get('$2', {}).get('$3', '')"
}
save_processor() { # create the processor, or update it when it already exists
  local id; id="$(json "d['processor']['id']" < "$1")"
  if curl -sf -o /dev/null "$URL/v1/processors/$id"; then api PUT "/v1/processors/$id" "$1"; else api POST /v1/processors "$1"; fi
}
field() { python3 -c "import json,sys; d=json.loads(sys.argv[1]); print(eval(sys.argv[2], {'d': d}))" "$1" "$2"; }

curl -sf -o /dev/null "$URL/health" || { echo "No runtime at $URL. Start one with: wolveflow serve --allow-local-network" >&2; exit 1; }

# 1. Serve the desk processors. Each is a plain HTTP endpoint; see processor.py.
if ! curl -s -o /dev/null -X POST "http://127.0.0.1:$PORT/ticket" -d '{}'; then
  python3 -I "$HERE/processor.py" "$PORT" &
  PROC_PID=$!
  trap 'kill $PROC_PID 2>/dev/null' EXIT
  for _ in $(seq 1 40); do curl -s -o /dev/null -X POST "http://127.0.0.1:$PORT/ticket" -d '{}' && break; sleep 0.25; done
fi

# 2. Register the processors, the two desk sub-workflows and the entry service.
router="$HERE/processors/triage-router.json"
if [[ $REAL == 1 ]]; then
  [[ -n "${ANTHROPIC_API_KEY:-}" ]] || { echo "--real needs ANTHROPIC_API_KEY in the environment." >&2; exit 1; }
  python3 -c 'import json,os; print(json.dumps({"name": "triage-demo", "key": "anthropic_api_key", "value": os.environ["ANTHROPIC_API_KEY"]}))' |
    api POST /v1/secrets/upsert - >/dev/null
  router="$(mktemp)"
  python3 - "$HERE/processors/triage-router.json" > "$router" <<'EOF'
import json, sys
d = json.load(open(sys.argv[1]))
d["processor"]["configuration_values"]["provider"] = "anthropic"
d["processor"]["secret_configuration_values"] = {
    "api_key": {"k8s_secret_ref": {"name": "triage-demo", "key": "anthropic_api_key"}}}
print(json.dumps(d))
EOF
fi
save_processor "$router" >/dev/null
for f in "$HERE"/processors/*.json; do
  [[ "$(basename "$f")" == triage-router.json ]] && continue
  save_processor "$(with_port "$f")" >/dev/null
done
for s in billing-desk tech-desk support-triage; do api POST /v1/configs/workflow "$HERE/services/$s.json" >/dev/null; done

# 3. Rotate the demo signing key and point the demo trigger at it.
WEBHOOK_SECRET="$WEBHOOK_SECRET" python3 -c 'import json,os; print(json.dumps({"name": "triage-demo", "key": "webhook_key", "value": os.environ["WEBHOOK_SECRET"]}))' |
  api POST /v1/secrets/upsert - >/dev/null
trigger="$(api GET /v1/triggers | json "next((t['triggerId'] for t in d.get('triggers', []) if t.get('workflowCfgId') == 'support-triage' and t.get('name') == 'Support requests' and t.get('webhookConfig', {}).get('urlPath') == '/support'), '')")"
if [[ -z "$trigger" ]]; then
  trigger="$(api POST /v1/triggers "$HERE/trigger.json" | json "d['trigger']['triggerId']")"
else
  api PUT "/v1/triggers/$trigger" "$HERE/trigger.json" >/dev/null
fi
api POST "/v1/triggers/$trigger/enable" <(echo '{}') >/dev/null
hook="$URL/v1/hooks/local/support"
if [[ $REAL == 1 ]]; then mode="anthropic (your key)"; else mode="mock (no model, no API key)"; fi
echo "registered 6 processors, services support-triage, billing-desk, tech-desk; webhook $hook"
echo "router: $mode"

# 4. Send each message to the webhook, signed like any generic webhook, and
#    follow the run: the route taken, the ticket, and the desk's reply.
for message in "${MESSAGES[@]}"; do
  body="$(python3 -c 'import json,sys; print(json.dumps({"customer": sys.argv[1], "message": sys.argv[2]}))' "$CUSTOMER" "$message")"
  sig="$(printf '%s' "$body" | WEBHOOK_SECRET="$WEBHOOK_SECRET" python3 -c 'import hashlib,hmac,os,sys; print(hmac.new(os.environ["WEBHOOK_SECRET"].encode(), sys.stdin.buffer.read(), hashlib.sha256).hexdigest())')"
  run="$(curl -sS -X POST "$hook" -H 'Content-Type: application/json' -H "X-Webhook-Signature: sha256=$sig" -d "$body" | json "d['workflow_id']")"

  echo
  echo "== \"$message\""
  echo "run $run: $(wait_done "$run")"
  decision="$(event "$(step "$run" 1 eventId)")"
  echo "  classify        -> $(field "$decision" "d['result']['route']") ($(field "$decision" "d['result']['provider']")): $(field "$decision" "d['result']['reason'] or 'no reason given'")"
  router_error="$(field "$decision" "d['result'].get('error', '')")"
  [[ -z "$router_error" ]] || echo "                     router error, fell back to the default route: $router_error"
  for id in 2 3 4; do
    [[ -n "$(step "$run" $id eventId)" ]] || continue
    case $id in 2) name=billing_desk;; 3) name=technical_desk;; 4) name=general_queue;; esac # services/support-triage.json
    child="$(step "$run" $id workflowId)"
    if [[ -z "$child" ]]; then
      ticket="$(event "$(step "$run" $id eventId)")"
      echo "  $(printf '%-15s' "$name") -> ticket $(field "$ticket" "d['ticket_id']") in the $(field "$ticket" "d['queue']") queue, for a person to pick up"
      continue
    fi
    entry="$(event "$(step "$child" 0 eventId)")"
    echo "  $(printf '%-15s' "$name") -> ticket $(field "$entry" "d['ticket_id']"), sub-workflow $(api GET "/v1/workflows/$child" | json "d['workflowState']['workflowCfgId']") $child"
    reply="$(event "$(step "$child" 2 eventId)")"
    echo "    reply         -> $(field "$reply" "d['reply']")"
  done
done
echo
echo "Open $URL/ to see these runs and their step graphs."
