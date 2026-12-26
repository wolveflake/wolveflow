# Local runtime

`wolveflow serve` runs the whole workflow engine in one process, with all state in memory. It needs no database, message bus or sign-in. `wolveflow` is a single binary: `serve` runs the runtime, and every other command is a client of its API (see [Try it from the terminal](#try-it-from-the-terminal)).

```sh
wolveflow serve                       # from a release archive (docs/releasing.md)

# from a checkout:
(cd web && npm ci && npm run build)   # the web UI is embedded at build time
bazel run //:wolveflow -- serve
```

`wolveflow serve --help` lists its flags. `//go/wolveflow_memory/server` is the same runtime without the client commands, plus the Slack lambda at `/v1/slack/lambda` for the Slack demos. It is not part of the open-source edition and also builds the container image.

Without the web build the runtime still starts; the UI pages return a 503 that says to build the web UI. The runtime serves the local console (`web/console`), not the hosted app in `web/src/main.tsx`; `npm run build` builds both.

It serves on `127.0.0.1` by default:

| Endpoint | Port | Purpose |
|---|---|---|
| `/` | 8080 | Web UI: runs and their step graph, services, processors, triggers, secrets |
| `/v1/...` | 8080 | HTTP API (the same routes as the hosted gateway) |
| `/mcp` | 8080 | MCP endpoint for agents |
| `/v1/hooks/local/<path>` | 8080 | Inbound webhooks |
| gRPC | 8090 | Service API |

For a first run, follow [`examples/quickstart`](../examples/quickstart/README.md): two custom processors chained into a service, run over HTTP and then over MCP.

Then try [`examples/triage`](../examples/triage/README.md): a webhook, an AI Router choosing between two desk sub-workflows, and a switch from a mock router to a real model.

## AI Router

The runtime serves the AI Router integration itself, with no separate server. A router processor with `"provider": "mock"` needs no key: it picks the route whose name and description share the most words with the input, and every reason starts with `[mock]`. For `anthropic` or `openai`, reference a stored secret as the processor's `api_key`, or start the runtime with `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` set. To use a router you run yourself, pass `--integration-url ai_router=<url>`.

## Try it from the terminal

The other `wolveflow` commands are a client for the same `/v1` API. They register an HTTP endpoint as a capability (a processor), chain capabilities into a service, run it and print each step's output.

```sh
# from a checkout: bazel build //:wolveflow
#                  alias wolveflow="$PWD/bazel-bin/go/cmd/wolveflow/wolveflow_/wolveflow"

wolveflow serve --allow-local-network &   # processors on localhost need the flag
python3 examples/quickstart/processor.py & # two endpoints: /shout and /count

wolveflow add http://127.0.0.1:9099/shout
wolveflow add http://127.0.0.1:9099/count
wolveflow chain demo shout count --map shout.text=entry.text --map count.text=shout.text
wolveflow run demo text="hello wolveflow"
```

```
✓ run 307f7918-54f1-4fb1-bf6f-0966e8f7d2de COMPLETED
  shout  COMPLETED  -> {"text":"HELLO WOLVEFLOW!"}
  count  COMPLETED  -> {"chars":16,"words":2}
```

- `--map STEP.FIELD=SOURCE.PATH` fills a step's `input`. The source is `entry` (the run's input) or an earlier step. Without a mapping a step still receives every upstream output under `inputs`.
- `wolveflow trace <run-id>` prints the same view for any run, `wolveflow ls` lists services and capabilities, and `wolveflow apply <file.json>` saves definitions written in the API's own JSON format.
- It talks to `http://127.0.0.1:8080` by default, where no sign-in is needed. For the hosted service:

  ```sh
  export WOLVEFLOW_URL=https://wolveflake.io
  wolveflow login      # opens your browser; `wolveflow whoami` shows the account, `wolveflow logout` removes it
  ```

  `wolveflow login` is the same OAuth sign-in MCP clients use. The token is saved in a file only you can read (`wolveflow/credentials.json` under your user config directory, or the path in `WOLVEFLOW_CREDENTIALS_FILE`) and refreshed automatically. Scripts and CI can set `WOLVEFLOW_API_KEY` to an organization API key (Agent Access page) instead; it takes precedence over a saved sign-in.
- Settings from the standalone `wolve` client keep working: each `WOLVEFLOW_*` variable falls back to its `WOLVE_*` name, and a sign-in saved by `wolve` (`wolve/credentials.json` under your user config directory) is still used.
- A step whose endpoint cannot be reached shows `FAILED` with no output, because the API records no error text for it.

## Connect an agent

```sh
claude mcp add --transport http wolveflow http://127.0.0.1:8080/mcp
```

The tools are the same as the hosted MCP server's. They call this process's own `/v1` API, so an agent sees exactly what an HTTP client sees.

## What it does not do

- The web UI hides pages that need hosted services: the AI Assistant, Observability, Teams, RPC domains and Agent Access. Their URLs open the runs page instead.
- Runs, timers and trigger history are lost when the process exits. Workflows that set `is_durable=true` are refused, rather than silently run in memory.
- There are no users or organizations. Every request runs as the owner of a fixed `local` organization.

## Secrets

Secrets are stored in process memory, like runs, and are lost when the process exits. Create them with the secrets API, the Secrets page or the `upsert_secret` MCP tool, then reference them from processors and triggers as `{"k8s_secret_ref": {"name": "...", "key": "..."}}`.

A plaintext secret written inline (`{"text": "..."}`) on a processor, a workflow step's processor, or a trigger is moved into the secret store when it is saved and replaced by a reference. Read APIs, the UI and MCP therefore return references, never values. Lambdas receive resolved values in their `config` field.

## Security model

There is no authentication, so the runtime relies on who can reach it:

- Both listeners default to loopback. Loopback IP addresses and `localhost` work directly. Other host values require `--allow-unauthenticated-remote`. Anyone who can reach either listener has owner access. To receive an external webhook, keep both listeners private and configure the proxy to forward only the exact webhook route.
- Browser pages cannot drive it. Cross-origin writes are rejected, and so are requests that reach a loopback address with a non-loopback `Host` header (DNS rebinding). Agents, SDKs and curl don't send browser headers and are unaffected.
- `/v1/hooks/` and `/v1/webhooks/` skip the `Host` check so tunnels such as ngrok work. Cross-origin browser writes to them are still rejected. Webhook deliveries require a configured secret. Provider verification challenges are handled separately.

### Migrating a container command

For a container that previously ran `wolveflow serve --host 0.0.0.0`, add the explicit opt-in:

```sh
wolveflow serve --host 0.0.0.0 --allow-unauthenticated-remote
```

For host-local console access, publish the HTTP port with Docker's `-p 127.0.0.1:8080:8080`. Use a trusted container network because peers can reach the listeners directly.

## Useful flags

- `--workflow-config`, `--triggers-config`: load definitions from files at startup.
- `--allow-local-network`: let processors and connectors call `localhost` and private-network addresses, such as an API you are developing on `localhost:3000`. It is off by default because a remote lambda can return a sub-workflow naming any URL; with the flag on, that URL can reach services on your machine. Cloud metadata (`169.254.169.254`) and other link-local addresses stay blocked either way.
- `--integration-url name=url`: point a connector at another URL, for example `ai_router=http://localhost:9080/v1/ai_router/lambda` to use a separately run AI Router instead of the in-process one. The AI Router is the only integration this build knows; a service whose step uses a processor naming another integration (Slack, Telegram, ChatGPT and so on) fails to start with `unknown integration`. Use an HTTP processor to call those services directly. A `localhost` URL also needs `--allow-local-network`.
- `--external-url`: base URL printed for webhook endpoints when you run behind a tunnel.
