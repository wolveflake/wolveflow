# Quickstart

Two custom processors chained into a service, run over the HTTP API and then by an agent over MCP. Everything runs on your machine.

```sh
# 1. Start the local runtime. The processors are served on localhost, so
#    outbound calls to local addresses must be allowed.
wolveflow serve --allow-local-network
# from a checkout: bazel run //:wolveflow -- serve --allow-local-network

# 2. In another terminal:
examples/quickstart/run.sh "hello wolveflow"
```

```
== HTTP API
registered processors shout, count; saved service quickstart
run 8ee9444a-…: COMPLETED
  shout -> {"text": "HELLO WOLVEFLOW!"}
  count -> {"chars": 16, "words": 2}
== MCP
services: ['quickstart']
run 992387ec-…: COMPLETED
  count -> {"chars": 16, "words": 2}
```

Open http://127.0.0.1:8080/ to see both runs and their step graph.

## What's here

| File | What it is |
|---|---|
| `processor.py` | The processors: one plain HTTP server, standard library only, serving `/shout` and `/count`. |
| `shout.processor.json`, `count.processor.json` | Registrations that point the `shout` and `count` processors at those endpoints. |
| `service.json` | The service: step 1 runs `shout` on the entry payload, step 2 runs `count` on step 1's output. |
| `run.sh` | Registers everything, runs the service, and prints each step's output; then repeats the run through MCP tools. |

## How a processor sees a step

For step 2, the runtime POSTs:

```json
{
  "workflowId": "…",
  "stepId": 2,
  "inputs": { "shout": { "text": "HELLO WOLVEFLOW!" } },
  "input": { "text": "HELLO WOLVEFLOW!" }
}
```

- `inputs` holds the outputs of the step's upstream steps, keyed by step name. The entry payload is `entry`.
- `input` holds the fields picked out by the step's `input_mappings`. `"text": "shout.text"` reads `text` from the `shout` step's output.
- `config` (not used here) carries the processor's configuration values, with secrets resolved.

The JSON object the processor returns becomes the step's output.

## Connect an agent

```sh
claude mcp add --transport http wolveflow http://127.0.0.1:8080/mcp
```

Then ask the agent to run the `quickstart` service, or to compose a new service from the `shout` and `count` processors.

CI runs this example against the real runtime binary (`//examples/quickstart:quickstart_test`).
