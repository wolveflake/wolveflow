# Compatibility policy

Wolveflow follows [Semantic Versioning](https://semver.org/). Before 1.0, a minor release (0.x.0) may make breaking changes and a patch release (0.x.y) does not. Every breaking change is listed under **Changed** or **Removed** in `CHANGELOG.md`, with what to do about it.

## What the policy covers

These are the interfaces users and tools depend on:

- **Workflow, processor and trigger definitions** (the JSON accepted by the API, the CLI and the console). A definition that works in one release keeps working in the next patch release, and a minor release that breaks one says so in the changelog.
- **The `/v1` HTTP API** served by `wolveflow serve`: paths, request and response fields, and status codes.
- **The command line**: commands, flags and their exit codes.
- **The MCP tools** exposed at `/mcp`: tool names and their arguments.

Fields may be added to responses and definitions in any release; clients should ignore fields they do not know.

## What it does not cover

- **Go packages.** The packages under `go/` and the generated Go types under `proto/` are the implementation of the binary, not a library API, and may change in any release.
- **Run state across restarts.** The runtime keeps state in memory; nothing persists between processes.
- **The web console's internal routes and layout.**
