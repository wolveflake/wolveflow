# Wolveflow

Wolveflow composes HTTP endpoints and AI into services, runs them, and shows every step's input and output. This repository is the open-source local runtime: one binary, one process, no database and no account. Run state is kept in memory and is lost when the process exits.

`wolveflow serve` runs the runtime: the HTTP API, a web console, an MCP endpoint for agents, and the workflow engine. The binary's other commands are a client for that runtime or for the hosted Wolveflake service.

## Install

With Go 1.25 or later:

```sh
go install github.com/wolveflake/wolveflow@latest
```

Or download a release archive from the Releases page.

## Start

```sh
wolveflow serve --allow-local-network
```

Then open http://127.0.0.1:8080/. `--allow-local-network` lets workflows call endpoints on your machine, which both examples use. Leave it off when you don't need it.

In a second terminal:

```sh
examples/quickstart/run.sh "hello wolveflow"   # two HTTP endpoints chained into a service
examples/triage/run.sh                         # webhook, AI Router, two desk sub-workflows
```

The triage example routes with a mock AI Router, so it needs no API key. With `ANTHROPIC_API_KEY` set, `examples/triage/run.sh --real` routes with Claude instead. The examples need `curl`, `python3` and `openssl`.

## From the terminal or an agent

```sh
wolveflow ls                 # services and capabilities
wolveflow trace <run-id>     # each step's status and output
claude mcp add --transport http wolveflow http://127.0.0.1:8080/mcp
```

Run `wolveflow help` for all commands and `wolveflow serve --help` for the runtime's flags. [`docs/local-runtime.md`](docs/local-runtime.md) covers what the runtime serves, its security model and its limits.

## Build from source

Both build systems work on the same sources.

```sh
go build -o wolveflow .          # Go toolchain only
bazel build //:wolveflow         # Bazel
```

Generated protobuf code (`proto/**/*.pb.go`) and the built web console (`web/console/dist`) are committed, so neither build needs protoc or Node.js. To change them, see [CONTRIBUTING.md](CONTRIBUTING.md). To change the console, run `npm ci && npm run build` in `web/` and commit `web/console/dist` with your change.

## License

Apache License 2.0; see [LICENSE](LICENSE). Third-party notices are in [NOTICE](NOTICE) and [`licenses/`](licenses/).
