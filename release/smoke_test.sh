#!/usr/bin/env bash
#
# Checks a release archive the way a user would use it: extract it, start the
# runtime, open the UI, and run both examples and the CLI from the archive.
# The archive must be for the machine running this script.
#
# Usage: release/smoke_test.sh dist/wolveflow_<version>_<os>_<arch>.tar.gz
set -euo pipefail

ARCHIVE="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
name="$(basename "$ARCHIVE" .tar.gz)"            # wolveflow_0.1.0_linux_amd64
version="v$(cut -d_ -f2 <<<"$name")"
WORK="$(mktemp -d)"
RT=""
DEMO=""
trap 'kill $RT $DEMO 2>/dev/null; rm -rf "$WORK"' EXIT

fail() { echo "FAIL: $*" >&2; [[ -f "$WORK/runtime.log" ]] && tail -20 "$WORK/runtime.log" >&2; exit 1; }

tar -xzf "$ARCHIVE" -C "$WORK"
cd "$WORK/$name"
for f in wolveflow LICENSE NOTICE licenses/go.txt licenses/npm.txt README.md docs/local-runtime.md examples/quickstart/run.sh examples/triage/run.sh; do
  [[ -e "$f" ]] || fail "archive is missing $f"
done
[[ ! -e examples/triage/BUILD.bazel ]] || fail "archive should not ship Bazel files"
[[ "$(./wolveflow --version)" == "wolveflow $version" ]] || fail "wolveflow --version: $(./wolveflow --version)"
[[ ! -e wolve ]] || fail "archive should ship one binary, wolveflow"

free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }
HTTP_PORT="$(free_port)"; GRPC_PORT="$(free_port)"
URL="http://127.0.0.1:$HTTP_PORT"
env -u ANTHROPIC_API_KEY -u OPENAI_API_KEY \
  ./wolveflow serve --http-port "$HTTP_PORT" --grpc-port "$GRPC_PORT" --allow-local-network >"$WORK/runtime.log" 2>&1 &
RT=$!
for _ in $(seq 1 80); do curl -sf -o /dev/null "$URL/health" && break; sleep 0.25; done
curl -sf -o /dev/null "$URL/health" || fail "runtime did not become healthy"

curl -sf "$URL/" | grep -qi '<!doctype html' || fail "the web UI is not embedded (GET / did not return the app)"

quick="$(WOLVEFLOW_URL="$URL" PROCESSOR_PORT="$(free_port)" examples/quickstart/run.sh "hello wolveflow")" || fail "quickstart failed: $quick"
grep -qF 'shout -> {"text": "HELLO WOLVEFLOW!"}' <<<"$quick" || fail "unexpected quickstart output: $quick"
triage="$(WOLVEFLOW_URL="$URL" PROCESSOR_PORT="$(free_port)" examples/triage/run.sh)" || fail "triage failed: $triage"
grep -qF 'billing_desk    -> ticket T-CA9B34' <<<"$triage" || fail "unexpected triage output: $triage"
WOLVEFLOW_URL="$URL" ./wolveflow ls | grep -q support-triage || fail "wolveflow ls does not list the triage service"

# The demo needs only the binary: no network flag, Python or API key.
env -u ANTHROPIC_API_KEY -u OPENAI_API_KEY ./wolveflow demo --http-port 0 >"$WORK/demo.log" 2>&1 &
DEMO=$!
for _ in $(seq 1 160); do grep -q 'Explore runs' "$WORK/demo.log" && break; kill -0 "$DEMO" 2>/dev/null || break; sleep 0.25; done
[[ "$(grep -c 'Completed →' "$WORK/demo.log")" == 2 ]] || fail "the demo did not complete two runs: $(cat "$WORK/demo.log")"

echo "PASS $name"
