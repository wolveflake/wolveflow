#!/usr/bin/env bash
# Exercise the embedded demo with only the built binary.
set -euo pipefail
binary="$1"
log="$(mktemp)"
"$binary" demo --http-port 0 >"$log" 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; cat "$log"; rm -f "$log"' EXIT
for _ in $(seq 1 320); do
  grep -q 'Explore runs' "$log" && break
  kill -0 "$pid" || exit 1
  sleep 0.1
done
export WOLVEFLOW_URL
WOLVEFLOW_URL="$(sed -n 's|Explore runs at \(http://127.0.0.1:[0-9]*\)/app.*|\1|p' "$log")"
[[ -n "$WOLVEFLOW_URL" ]]
links=($(awk '/Completed →/ {print $3}' "$log"))
[[ ${#links[@]} == 2 ]]
for index in 0 1; do
  link="${links[$index]}"
  curl -fsS "$link" | grep -i '<!doctype html'
  trace="$("$binary" trace "${link##*/}")"
  if [[ "$index" == 0 ]]; then desk=billing; else desk=technical; fi
  grep -E "${desk}_desk +COMPLETED" <<<"$trace"
  grep -F '"provider":"mock"' <<<"$trace"
done
"$binary" run support-triage customer=acme message="Can I talk to someone?" | grep -E 'general_queue +COMPLETED'
