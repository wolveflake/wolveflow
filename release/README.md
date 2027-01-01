# Wolveflow {{VERSION}}

Wolveflow composes HTTP endpoints and AI into services, runs them, and shows every step's input and output. This is the local runtime: one process, no database, no account. Run state is kept in memory and is lost when the process exits.

| File | What it is |
|---|---|
| `wolveflow` | The only binary. `wolveflow serve` runs the runtime: HTTP API, web UI, MCP endpoint and workflow engine. Use `wolveflow demo` to start with two sample runs. |
| `examples/` | Two runnable examples. They need `curl`, `python3` and `openssl`. |
| `docs/local-runtime.md` | What the runtime serves, its security model and its limits. |

## Run the demo

```sh
./wolveflow demo
```

Open the printed links to compare a billing request and a dashboard error. The demo uses a mock router and sample data. It needs no additional tools or credentials. Press Ctrl+C before starting a clean runtime.

## Start a clean runtime

```sh
./wolveflow serve --allow-local-network
```

Then open http://127.0.0.1:8080/. `--allow-local-network` lets workflows call endpoints on your machine, which both examples use. Leave it off when you don't need that.

On macOS, a downloaded binary may be blocked by Gatekeeper because these builds are not signed yet. To allow it, run:

```sh
xattr -d com.apple.quarantine wolveflow
```

## Try it

In a second terminal:

```sh
examples/quickstart/run.sh "hello wolveflow"   # two HTTP endpoints chained into a service
examples/triage/run.sh                         # webhook, AI Router, two desk sub-workflows
```

The triage example routes with a mock AI Router, so it needs no API key. With `ANTHROPIC_API_KEY` set, `examples/triage/run.sh --real` routes with Claude instead.

The example READMEs call the binary `wolveflow`; here it is `./wolveflow`, or put this folder on your `PATH`.

## From the terminal or an agent

```sh
./wolveflow ls                 # services and capabilities
./wolveflow trace <run-id>     # each step's status and output
claude mcp add --transport http wolveflow http://127.0.0.1:8080/mcp
```

Run `./wolveflow help` to see all commands and `./wolveflow serve --help` to see the runtime's flags.
