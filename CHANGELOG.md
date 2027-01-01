# Changelog

All notable changes to Wolveflow are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [the compatibility policy](docs/compatibility.md).

## [Unreleased]

## [0.3.0] - 2027-01-01

### Added

- `wolveflow demo` runs two support requests with a mock router and prints links to their traces in the local console. The binary includes all sample processors and workflow definitions.

### Fixed

- `wolveflow --version` reports the release version in binaries installed with `go install`, instead of `dev`.

## [0.2.0] - 2026-12-26

### Changed

- Remote HTTP and gRPC listeners require `--allow-unauthenticated-remote`. Update existing container commands to `wolveflow serve --host 0.0.0.0 --allow-unauthenticated-remote`. See the [container migration example](docs/local-runtime.md#migrating-a-container-command).

### Security

- The triage demo rotates its webhook signing key and streams provider credentials directly to the runtime.

## [0.1.0] - 2026-12-25

The first release of the local runtime.

### Added

- The local runtime, `wolveflow serve`: one process with the `/v1` HTTP API, a web console, an MCP endpoint for agents and the workflow engine, with all state in memory.
- Workflow composition: sequential steps, parallel branches, fan-in, conditional branches through the AI Router, and sub-workflows.
- Processor types: HTTP endpoints, delays, and the AI Router integration (mock routing built in; Anthropic with your own API key).
- Triggers: signed webhooks and cron schedules.
- Runnable examples: `examples/quickstart` and `examples/triage`.
- Builds with `go install` or Bazel; release archives include third-party license notices.

### Changed

- The repository root is now the full `wolveflow` binary. The client commands from before this release (`add`, `chain`, `run`, `trace`, `ls`, `apply`, `login`, `whoami`, `logout`) are unchanged and run alongside `wolveflow serve`.

[Unreleased]: https://github.com/wolveflake/wolveflow/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/wolveflake/wolveflow/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/wolveflake/wolveflow/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/wolveflake/wolveflow/releases/tag/v0.1.0
