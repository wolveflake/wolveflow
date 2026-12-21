# wolveflow

The command-line client for [Wolveflake](https://wolveflake.io). Register an HTTP endpoint as a capability, chain capabilities into a service, run it, and read each step's output.

```
$ wolveflow add https://acme.dev/verify --name verify_user
✓ capability 'verify_user' registered -> https://acme.dev/verify

$ wolveflow add https://acme.dev/refunds --name create_refund
✓ capability 'create_refund' registered -> https://acme.dev/refunds

$ wolveflow chain refund verify_user create_refund --map create_refund.order=entry.order
✓ service 'refund' saved (verify_user -> create_refund)

$ wolveflow run refund order=A-1042
✓ run 8ee9444a-1c2f-4a0e-9d3b-5f6a7b8c9d0e COMPLETED
  verify_user    COMPLETED  -> {"verified":true}
  create_refund  COMPLETED  -> {"refund_id":"rf_2031"}
```

This client was called `wolve` until December 2026. Old settings keep working: each `WOLVEFLOW_*` variable falls back to its `WOLVE_*` name, and a sign-in saved by `wolve` is still used.

## Install

With Go 1.22 or later:

```sh
go install github.com/wolveflake/wolveflow@latest
```

Or download a binary for macOS, Linux or Windows from [Releases](https://github.com/wolveflake/wolveflow/releases).

## Sign in

```sh
wolveflow login     # opens your browser
wolveflow whoami    # shows the user and organization your commands run as
```

`wolveflow login` is an OAuth sign-in (authorization code with PKCE). The token is saved in `credentials.json` under your user config directory, readable only by you, and refreshed automatically. `wolveflow logout` removes it.

For scripts and CI, set `WOLVEFLOW_API_KEY` to an organization API key instead. It takes precedence over a saved sign-in.

## What a capability is

A capability is any HTTP endpoint that accepts a JSON `POST` and returns a JSON object. For each step, Wolveflake sends:

```json
{
  "inputs": { "verify_user": { "verified": true } },
  "input":  { "order": "A-1042" }
}
```

- `inputs` holds the output of every upstream step, keyed by step name. The run's own input is `entry`.
- `input` holds the fields you picked with `--map STEP.FIELD=SOURCE.PATH`.

Whatever JSON object the endpoint returns becomes that step's output. The endpoint must be reachable from the Wolveflake service, so an endpoint on your laptop needs a tunnel.

## Commands

| Command | What it does |
|---|---|
| `wolveflow add <url> [--name NAME] [--retries N] [--doc TEXT]` | Register an endpoint as a capability. Running it again updates it. |
| `wolveflow chain <service> <capability>... [--map STEP.FIELD=SOURCE.PATH]` | Save a service that runs the capabilities in order. |
| `wolveflow run <service> [key=value ...] [--input JSON\|@file] [--no-wait] [--timeout 60s]` | Run a service and print each step's output. Exits non-zero if the run does not complete. |
| `wolveflow trace <run-id>` | Print each step's status and output for a run. |
| `wolveflow ls` | List services and capabilities. |
| `wolveflow apply <file.json>...` | Save definitions written in the API's JSON format (`{"processor": ...}` or `{"workflow_cfg": ...}`). |
| `wolveflow login`, `wolveflow whoami`, `wolveflow logout` | Manage your sign-in. |

`key=value` inputs keep their JSON type when the value parses as JSON (`count=3`, `tags=["a","b"]`); anything else is a string.

## Using another server

`wolveflow` talks to `https://wolveflake.io`. To point it somewhere else, such as a local runtime, set `WOLVEFLOW_URL` or pass `--url` before the command:

```sh
WOLVEFLOW_URL=http://127.0.0.1:8080 wolveflow ls
```

A local runtime needs no sign-in.

`wolveflow serve`, the local runtime, is not part of this build yet.

## Known limits

- A step whose endpoint cannot be reached shows `FAILED` with no output; the API does not report the reason yet.
- `wolveflow chain` builds a straight line of steps. Branches, parallel steps and sub-workflows need `wolveflow apply` with a JSON definition.

## Development

```sh
go test ./...
```

The CLI uses only the Go standard library. Tests run against an in-process fake of the API and the sign-in server.

## License

Apache-2.0. See [LICENSE](LICENSE).
