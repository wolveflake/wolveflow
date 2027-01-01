#!/usr/bin/env bash
#
# Builds the release archives:
#
#   dist/wolveflow_<version>_<os>_<arch>.tar.gz   for linux and darwin, amd64 and arm64
#   dist/SHA256SUMS
#
# Each archive holds the wolveflow binary (`wolveflow serve` is the runtime,
# with the web console embedded; the other commands are its client), the
# runnable examples, a README, LICENSE, NOTICE and the third-party license
# texts. The binary is pure Go and reports the version with --version.
#
# Usage: release/build.sh <version> [out_dir]     e.g. release/build.sh v0.1.0
#
# Needs only Go: the console (web/console/dist) and the generated protobuf
# code are committed.
set -euo pipefail

VERSION="${1:?usage: release/build.sh <version> [out_dir]}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$(mkdir -p "${2:-$ROOT/dist}" && cd "${2:-$ROOT/dist}" && pwd)"
PLATFORMS=(linux_amd64 linux_arm64 darwin_amd64 darwin_arm64)
cd "$ROOT"

[[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || { echo "version must look like v1.2.3 or v1.2.3-rc.1, got: $VERSION" >&2; exit 1; }
[[ -f web/console/dist/index.html ]] || { echo "web/console/dist is missing; the UI would not be embedded" >&2; exit 1; }

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
rm -f "$OUT"/wolveflow_*.tar.gz "$OUT/SHA256SUMS"

for platform in "${PLATFORMS[@]}"; do
  name="wolveflow_${VERSION#v}_$platform"
  dir="$STAGE/$name"
  mkdir -p "$dir/docs" "$dir/licenses"
  CGO_ENABLED=0 GOOS="${platform%_*}" GOARCH="${platform#*_}" \
    go build -trimpath -ldflags "-s -w -buildid= -X main.version=$VERSION" -o "$dir/wolveflow" .
  sed "s/{{VERSION}}/$VERSION/g" release/README.md > "$dir/README.md"
  cp docs/local-runtime.md "$dir/docs/"
  cp LICENSE NOTICE "$dir/"
  cp licenses/go.txt licenses/npm.txt "$dir/licenses/"
  for example in quickstart triage; do
    # The examples without their Bazel test wiring.
    rsync -a --exclude BUILD.bazel --exclude demo.go --exclude '*_test.sh' "examples/$example" "$dir/examples/"
  done
  python3 -I "$ROOT/release/pack.py" "$dir" "$OUT/$name.tar.gz"
  echo "built $OUT/$name.tar.gz"
done

(cd "$OUT" && python3 -I -c '
import hashlib, pathlib
for p in sorted(pathlib.Path(".").glob("wolveflow_*.tar.gz")):
    print(f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}")
' > SHA256SUMS)
cat "$OUT/SHA256SUMS"
