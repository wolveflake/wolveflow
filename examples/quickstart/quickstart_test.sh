#!/usr/bin/env bash
# Runs the quickstart against a real local runtime so the example can't go stale.
# Usage (from Bazel): quickstart_test.sh <wolveflow binary> <run.sh>
set -euo pipefail

BIN="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
RUN="$2"
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }
HTTP_PORT="$(free_port)"; GRPC_PORT="$(free_port)"; PROC_PORT="$(free_port)"
LOG="${TEST_UNDECLARED_OUTPUTS_DIR:-$(mktemp -d)}/runtime.log"

"$BIN" serve --http-port "$HTTP_PORT" --grpc-port "$GRPC_PORT" --allow-local-network >"$LOG" 2>&1 &
RT=$!
trap 'kill $RT 2>/dev/null' EXIT
for _ in $(seq 1 80); do curl -sf -o /dev/null "http://127.0.0.1:$HTTP_PORT/health" && break; sleep 0.25; done

out="$(WOLVEFLOW_URL="http://127.0.0.1:$HTTP_PORT" PROCESSOR_PORT="$PROC_PORT" "$RUN" "hello wolveflow")"
echo "$out"

expect() { grep -qF -- "$1" <<<"$out" || { echo "FAIL: expected output to contain: $1" >&2; exit 1; }; }
expect 'shout -> {"text": "HELLO WOLVEFLOW!"}'
expect "services: ['quickstart']"
[[ "$(grep -c ': COMPLETED' <<<"$out")" == 2 ]] || { echo "FAIL: expected two completed runs" >&2; exit 1; }
[[ "$(grep -cF 'count -> {"chars": 16, "words": 2}' <<<"$out")" == 2 ]] || { echo "FAIL: expected count output from both runs" >&2; exit 1; }
echo PASS
