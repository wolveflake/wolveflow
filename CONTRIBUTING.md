# Contributing to Wolveflow

Thanks for helping. Bug reports, fixes, examples and documentation are all welcome. For a larger change, open an issue first so we can agree on the approach before you write it.

## Build and test

Wolveflow builds with the Go toolchain or with Bazel; both use the same sources, and CI runs both.

```sh
go build ./... && go vet ./... && go test ./...
bazel test //...
```

After adding or moving Go packages or imports, run `bazel run //:gazelle` and commit the BUILD file changes. Keep `go.mod` tidy (`go mod tidy`).

## The web console

The console lives in `web/` (entry point `web/console/`). The binary embeds the built console from `web/console/dist`, which is committed so that `go install` works without Node.js.

```sh
cd web
npm ci
npm run dev      # against a runtime on localhost:8080
npm run build    # type-checks, builds web/console/dist
```

Commit `web/console/dist` together with the source change; CI fails if a rebuild differs from what is committed. The build also checks the console's source files and npm packages against `oss/web_allowlist.txt` and `oss/web_npm_packages.txt`; after a deliberate change, regenerate them with `UPDATE_WEB_ALLOWLIST=1 npm run build`.

## Protobuf contracts

`proto/**/*.proto` are the source of truth, and the generated Go code beside them (`*.pb.go`, `*_grpc.pb.go`, `*.pb.gw.go`) is committed. After editing a `.proto` file, regenerate with:

```sh
go run github.com/bufbuild/buf/cmd/buf@v1.65.0 generate
```

This needs only Go: buf and its plugins run through `go run` at the versions pinned in `buf.gen.yaml`, and the Google HTTP annotations are vendored in `third_party/googleapis`. Commit the regenerated files with the `.proto` change; CI fails if they differ.

## Pull requests

- Keep each pull request focused on one change, and describe what it does and how you tested it.
- Format Go code with `gofmt`. Add or update tests for behavior you change.
- Changes visible to users (CLI flags, the `/v1` API, workflow definitions, MCP tools) need a line in `CHANGELOG.md` and must follow [`docs/compatibility.md`](docs/compatibility.md).

By submitting a contribution you agree that it is licensed under the Apache License 2.0, the license of this repository.

## Releases

Maintainers release by pushing a `vX.Y.Z` tag after moving the `Unreleased` section of `CHANGELOG.md` under that version. The Release workflow builds the archives with `release/build.sh` (Go only), smoke-tests them on Linux and macOS with `release/smoke_test.sh`, and attaches them to a draft GitHub release for a maintainer to review and publish. Run the workflow by hand for a dry run.

If a change adds or removes a Go module or an npm package the binary uses, regenerate the third-party notices with `python3 oss/notices.py` (needs Bazel and `web/node_modules`) and commit `licenses/`; CI checks them.

## Security issues

Do not open public issues for vulnerabilities; see [SECURITY.md](SECURITY.md).
