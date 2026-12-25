# Wolveflow

**Turn HTTP endpoints into a workflow you can watch run.** Chain two APIs, let an AI router choose the next step, and inspect the input and output at each stop. The open-source runtime fits in one binary and runs locally without a database or account. Run history lives in memory until the process exits.

[Run your first workflow](#run-your-first-workflow) · [Explore the runtime](docs/local-runtime.md) · [Wolveflake paid hosted service ↗](https://wolveflake.io)

## Inside a run

The included [support triage example](examples/triage/README.md) turns an incoming request into a routing decision. Open the run in the web console to see which desk received it and what each step returned.

```mermaid
flowchart LR
    A[Support webhook] --> B{AI Router}
    B -->|Billing| C[Billing desk]
    B -->|Technical| D[Technical desk]
```

## Run your first workflow

Install with Go 1.25 or later, or download a binary from [GitHub Releases](https://github.com/wolveflake/wolveflow/releases).

```sh
go install github.com/wolveflake/wolveflow@latest
wolveflow serve --allow-local-network
```

Open [the local console](http://127.0.0.1:8080/). The examples need the network flag to call processors on your machine. For ordinary use, start with `wolveflow serve`.

In a second terminal, run the quickstart with `curl`, `python3` and `openssl` installed. If you already have a checkout, run the last command from its root.

```sh
git clone https://github.com/wolveflake/wolveflow.git
cd wolveflow
examples/quickstart/run.sh "hello wolveflow"
```

The first endpoint returns `HELLO WOLVEFLOW!` and the second counts **2 words and 16 characters**. The script runs the chain over HTTP and then through MCP. Use either run ID to follow the data in the console.

Try `examples/triage/run.sh` next. Its mock router works without an API key. With `ANTHROPIC_API_KEY` set, add `--real` to route with Claude.

## Work from your terminal or agent

```sh
wolveflow ls
wolveflow trace <run-id>
claude mcp add --transport http wolveflow http://127.0.0.1:8080/mcp
```

Use `wolveflow help` for CLI commands and `wolveflow serve --help` for runtime flags. The [runtime guide](docs/local-runtime.md) covers the API, network permissions and secret handling.

## Run on Wolveflake

[Wolveflake](https://wolveflake.io) is the paid hosted service for teams. Use the same CLI with your hosted account, or use an organization API key for CI.

```sh
export WOLVEFLOW_URL=https://wolveflake.io
wolveflow login
wolveflow whoami
```

## Build from source

Both build systems work on the same sources.

```sh
go build -o wolveflow .          # Go toolchain only
bazel build //:wolveflow         # Bazel
```

Generated protobuf code (`proto/**/*.pb.go`) and the built web console (`web/console/dist`) are committed, so neither build needs protoc or Node.js. To change them, see [CONTRIBUTING.md](CONTRIBUTING.md). To change the console, run `npm ci && npm run build` in `web/` and commit `web/console/dist` with your change.

## License

Apache License 2.0; see [LICENSE](LICENSE). Third-party notices are in [NOTICE](NOTICE) and [`licenses/`](licenses/).
