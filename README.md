# Wolveflow

**Your APIs are already workflow steps.** Connect HTTP endpoints into branching workflows and inspect every step's inputs and outputs in a local web console. Run the same workflow from your terminal, over HTTP, or through an AI agent using MCP.

[![CI](https://github.com/wolveflake/wolveflow/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/wolveflake/wolveflow/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue)](LICENSE)

[**Run the demo**](#run-the-demo) · [Connect your own endpoint](examples/triage/README.md#replace-a-processor-with-your-own) · [Use MCP](#use-mcp) · [Runtime guide](docs/local-runtime.md)

![Support triage workflow diagram. A duplicate charge goes to billing and a dashboard error goes to technical support. Both desks draft replies.](docs/triage.svg)

## Run the demo

With **Go 1.25+**, run this from any directory. No checkout, database, account, or API key required.

```sh
go run github.com/wolveflake/wolveflow@latest demo
```

**No Go installed?** [Download a macOS or Linux binary](https://github.com/wolveflake/wolveflow/releases/latest), extract the archive and run `./wolveflow demo`.

<details>
<summary>Run from source with Go</summary>

From the repository root, run `go run . demo`. To start with a fresh checkout, use the commands below.

```sh
git clone --depth 1 https://github.com/wolveflake/wolveflow.git
cd wolveflow
go run . demo
```

</details>

<details>
<summary>Alternative: Run with Bazel</summary>

From the repository root, run the same demo with Bazel.

```sh
bazel run //:wolveflow -- demo
```

For an empty runtime, choose one of these commands. Use the second only when workflows need to reach localhost or private network addresses.

```sh
bazel run //:wolveflow -- serve
```

```sh
bazel run //:wolveflow -- serve --allow-local-network
```

</details>

Follow either run link in the terminal or open the [local console](http://127.0.0.1:8080/app). Select **classify** to see which words determined the route. Compare the two runs to see which desk ran and which steps were skipped.

The demo uses the [support triage definitions](examples/triage/services/support-triage.json), a keyword-based mock router, and sample data. It makes no model calls and issues no refunds.

**Try a third route.** Open [Run Service](http://127.0.0.1:8080/app/trigger), choose **From Saved → support-triage**, paste this into **Entrypoint Payload**, and click **Execute**.

```json
{"customer":"acme","message":"Can I talk to someone?"}
```

The ticket lands in `general_queue`. Change the message to `"My login is broken"` and watch it go to technical support.

<details>
<summary>Try the same request from your terminal</summary>

In another terminal, send a request to the running demo.

```sh
WOLVEFLOW_URL=http://127.0.0.1:8080 go run github.com/wolveflake/wolveflow@latest run support-triage customer=acme message="Can I talk to someone?"
```

</details>

Press Ctrl+C in the first terminal to stop. **Local state is in memory** and disappears on exit. The local runtime does not save workflows or run history across restarts.

## Build your own workflow

| What you want to do | Where to start |
| --- | --- |
| Chain two HTTP endpoints and pass data between them | [Two-step quickstart](examples/quickstart/README.md) |
| Use your own code to draft a reply | [Replace one endpoint](examples/triage/README.md#replace-a-processor-with-your-own) |
| Receive signed webhooks and try Claude routing | [Support triage with a real model](examples/triage/README.md#mock-mode-and-a-real-model) |
| Define and trace workflows from the CLI | [Terminal walkthrough](docs/local-runtime.md#try-it-from-the-terminal) |

For a clean runtime, run `wolveflow serve` after [installing the CLI](#install-and-contribute). The standalone example scripts use local HTTP servers and need `wolveflow serve --allow-local-network`. This flag lets workflows reach private network addresses. The built-in demo keeps that access disabled.

## Use MCP

While the demo is running, connect Claude Code to the same runtime.

```sh
claude mcp add --transport http wolveflow http://127.0.0.1:8080/mcp
```

Try asking your agent to **list the available workflows and explain the steps in support-triage**. You can inspect the same service in the [console](http://127.0.0.1:8080/app).

## Install and contribute

Install the latest release with Go 1.25 or later, or download a binary from [GitHub Releases](https://github.com/wolveflake/wolveflow/releases).

```sh
go install github.com/wolveflake/wolveflow@latest
wolveflow help
```

For the demo, use v0.3.0 or later. Check your installed version with `wolveflow --version`.

Go builds include the console and generated protobuf code. You can also build with `bazel build //:wolveflow`. See [Contributing](CONTRIBUTING.md), [compatibility](docs/compatibility.md), and the [changelog](CHANGELOG.md).

[Wolveflake](https://wolveflake.io) offers paid hosting for teams. Use the same CLI with your hosted account in a separate shell.

```sh
export WOLVEFLOW_URL=https://wolveflake.io
wolveflow login
wolveflow whoami
```

## License

[Apache License 2.0](LICENSE) · [Third-party notices](NOTICE) · [Dependency licenses](licenses/)
