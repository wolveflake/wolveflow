# Security policy

## Reporting a vulnerability

Please report security issues privately, not in a public issue or pull request.

Use GitHub's private vulnerability reporting: on this repository's **Security** tab, choose **Report a vulnerability**. Include what you found, how to reproduce it, and the version (`wolveflow --version`) or commit you tested.

We aim to acknowledge a report within three business days and to agree on a disclosure timeline with you. We credit reporters in the release notes unless you ask us not to.

## Supported versions

Wolveflow is before 1.0. Security fixes go into the latest release; upgrade to it to get them.

## Scope

The local runtime is designed to run on your own machine. By default it listens on `127.0.0.1`, blocks workflow calls to local and private-network addresses unless you pass `--allow-local-network`, and keeps all state in memory. [`docs/local-runtime.md`](docs/local-runtime.md) describes its security model. Reports about running it exposed to an untrusted network against that guidance are still welcome, but may be treated as hardening rather than as vulnerabilities.
