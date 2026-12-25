# Changelog

All notable changes to Wolveflow are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [the compatibility policy](docs/compatibility.md).

## [Unreleased]

### Added

- The local runtime, `wolveflow serve`: one process with the `/v1` HTTP API, a web console, an MCP endpoint for agents and the workflow engine, with all state in memory.
- Workflow composition: sequential steps, parallel branches, fan-in, conditional branches through the AI Router, and sub-workflows.
- Processor types: HTTP endpoints, delays, and the AI Router integration (mock routing built in; Anthropic with your own API key).
- Triggers: signed webhooks and cron schedules.
- Runnable examples: `examples/quickstart` and `examples/triage`.
- Builds with `go install` or Bazel; release archives include third-party license notices.

### Changed

- The repository root is now the full `wolveflow` binary. The client commands of earlier versions are unchanged and run alongside `wolveflow serve`.
