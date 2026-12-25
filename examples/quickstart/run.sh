#!/usr/bin/env bash
#
# Quickstart: register two processors, save a service that chains them, run
# it, and read each step's output, first over the HTTP API and then over MCP.
#
# Prerequisites: a local runtime started with --allow-local-network (the
# processors are served on localhost), plus curl and python3.
#
#   wolveflow serve --allow-local-network
#     (from a checkout: bazel run //:wolveflow -- serve --allow-local-network)
#   examples/quickstart/run.sh "hello wolveflow"
#
# Environment: WOLVEFLOW_URL (default http://127.0.0.1:8080),
#              PROCESSOR_PORT (default 9099).
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
URL="${WOLVEFLOW_URL:-http://127.0.0.1:8080}"
PORT="${PROCESSOR_PORT:-9099}"
TEXT="${1:-hello wolveflow}"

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
  local tmp; tmp="$(mktemp)"; sed "s/127.0.0.1:9099/127.0.0.1:$PORT/" "$1" > "$tmp"; echo "$tmp"
}
wait_done() { # wait_done RUN_ID -> prints final status
  for _ in $(seq 1 60); do
    status="$(api GET "/v1/workflows/$1" | json "d['workflowState']['status']")"
    case "$status" in COMPLETED|FAILED|CANCELLED) echo "$status"; return;; esac
    sleep 0.25
  done
  echo "TIMEOUT"
}
step_output() { # step_output RUN_ID STEP_ID
  local event
  event="$(api GET "/v1/workflow/state/$1" | json "d['workflowState']['steps']['$2']['eventId']")"
  api GET "/v1/events/$event" | json "json.dumps(d['event']['event'], sort_keys=True)"
}

curl -sf -o /dev/null "$URL/health" || { echo "No runtime at $URL. Start one with: wolveflow serve --allow-local-network" >&2; exit 1; }

# 1. Serve the processors. A processor is any HTTP endpoint; see processor.py.
if ! curl -s -o /dev/null -X POST "http://127.0.0.1:$PORT/shout" -d '{}'; then
  python3 -I "$HERE/processor.py" "$PORT" &
  PROC_PID=$!
  trap 'kill $PROC_PID 2>/dev/null' EXIT
  for _ in $(seq 1 40); do curl -s -o /dev/null -X POST "http://127.0.0.1:$PORT/shout" -d '{}' && break; sleep 0.25; done
fi

# 2. Register them, then save a service that chains them.
echo "== HTTP API"
api POST /v1/processors "$(with_port "$HERE/shout.processor.json")" >/dev/null
api POST /v1/processors "$(with_port "$HERE/count.processor.json")" >/dev/null
api POST /v1/configs/workflow "$HERE/service.json" >/dev/null
echo "registered processors shout, count; saved service quickstart"

# 3. Run it and read each step's output.
body="$(mktemp)"; python3 -c 'import json,sys; print(json.dumps({"workflow_cfg_id": "quickstart", "entrypoint": {"text": sys.argv[1]}}))' "$TEXT" > "$body"
run="$(api POST /v1/workflows/trigger "$body" | json "d['workflowId']")"
echo "run $run: $(wait_done "$run")"
echo "  shout -> $(step_output "$run" 1)"
echo "  count -> $(step_output "$run" 2)"

# 4. The same service, run by an agent over MCP (JSON-RPC over HTTP).
echo "== MCP"
mcp() { # mcp TOOL ARGS_JSON -> the tool's text result
  local req; req="$(mktemp)"
  python3 -c 'import json,sys; print(json.dumps({"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":sys.argv[1],"arguments":json.loads(sys.argv[2])}}))' "$1" "$2" > "$req"
  curl -sS "$URL/mcp" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' --data-binary @"$req" |
    sed -n 's/^data: //p' | python3 -c 'import json,sys; r=json.load(sys.stdin); print(r["result"]["content"][0]["text"]) if "result" in r else sys.exit("MCP error: "+json.dumps(r))'
}
mcp list_services '{}' | python3 -c 'import json,sys; print("services:", [w["id"] for w in json.load(sys.stdin)["config"]["workflows"]])'
args="$(python3 -c 'import json,sys; print(json.dumps({"workflow_cfg_id": "quickstart", "entrypoint": {"text": sys.argv[1]}}))' "$TEXT")"
run="$(mcp run_service "$args" | json "d['workflowId']")"
echo "run $run: $(wait_done "$run")"
echo "  count -> $(step_output "$run" 2)"
