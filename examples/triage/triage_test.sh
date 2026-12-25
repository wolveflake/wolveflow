#!/usr/bin/env bash
# Runs the triage demo against a real local runtime so the example can't go stale.
# Usage (from Bazel): triage_test.sh <wolveflow binary> <run.sh>
set -euo pipefail

BIN="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
RUN="$2"
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }
HTTP_PORT="$(free_port)"; GRPC_PORT="$(free_port)"; PROC_PORT="$(free_port)"
LOG="${TEST_UNDECLARED_OUTPUTS_DIR:-$(mktemp -d)}/runtime.log"

# No API keys: the demo must run in mock mode without any account.
env -u ANTHROPIC_API_KEY -u OPENAI_API_KEY \
  "$BIN" serve --http-port "$HTTP_PORT" --grpc-port "$GRPC_PORT" --allow-local-network >"$LOG" 2>&1 &
RT=$!
trap 'kill $RT 2>/dev/null' EXIT
for _ in $(seq 1 80); do curl -sf -o /dev/null "http://127.0.0.1:$HTTP_PORT/health" && break; sleep 0.25; done

run() { WOLVEFLOW_URL="http://127.0.0.1:$HTTP_PORT" PROCESSOR_PORT="$PROC_PORT" "$RUN" "$@"; }
out="$(run)"
# A second run with other messages also checks that re-registering works.
out+=$'\n'"$(run "Can I talk to someone?")"
echo "$out"

expect() { grep -qF -- "$1" <<<"$out" || { echo "FAIL: expected output to contain: $1" >&2; exit 1; }; }
expect 'router: mock (no model, no API key)'
expect 'classify        -> billing (mock): [mock] the request mentions "charges", "invoices", "refunds", from the "billing" route'
expect 'billing_desk    -> ticket T-CA9B34, sub-workflow billing-desk'
expect "reply         -> You were billed twice (INV-1042, INV-1043). We've refunded INV-1043"
expect 'classify        -> technical (mock): [mock] the request mentions "errors", "dashboard", from the "technical" route'
expect 'technical_desk  -> ticket T-777844, sub-workflow tech-desk'
expect 'reply         -> This is a known issue (INC-311)'
expect 'classify        -> continue (mock)'
expect 'general_queue   -> ticket T-CD93F4 in the general queue'
[[ "$(grep -c ': COMPLETED' <<<"$out")" == 3 ]] || { echo "FAIL: expected three completed runs" >&2; exit 1; }
! grep -q 'router error' <<<"$out" || { echo "FAIL: the mock router reported an error" >&2; exit 1; }
echo PASS
