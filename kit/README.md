# kit

Small, dependency-free Go packages for infrastructure tooling: SSRF-safe outbound HTTP, cron schedules, health probes, log parsing, and similar building blocks. Extracted from, and used in production by, the Levelrail platform.

## Install

```
go get github.com/glincker/levelrail/kit@latest
```

Requires Go 1.24 or newer. Import a single package, for example `github.com/glincker/levelrail/kit/cronexpr`.

## Packages

| Package | What it does |
| --- | --- |
| `netguard` | HTTP client and URL validation that refuse loopback, private, and other internal addresses (SSRF protection). |
| `untrusted` | Cleans, redacts, truncates, and wraps untrusted text before it goes into an LLM prompt. |
| `cronexpr` | Parses 5-field cron expressions and computes the next run time, in UTC or a given time zone. |
| `pathfilter` | Doublestar-style include and ignore globs for deciding whether changed paths should trigger a build. |
| `probe` | Exec and HTTP health probe configuration, validation, and a runner with readiness polling. |
| `slowquery` | Parsers for Postgres and MySQL slow-query log lines. |
| `forecast` | Projects when a disk will fill using a least-squares fit over usage samples. |
| `diskspace` | Free and total bytes for a path on Unix and Windows, plus byte formatting. |
| `ticker` | Runs a function on an interval until its context is cancelled, logging errors. |
| `dockerhub` | Minimal client for Docker Hub repository search and tag listing. |
| `dockerlint` | Offline checks and safe fixes for common Dockerfile problems (root user, unpinned base image, missing `.dockerignore`). |
| `stackdetect` | Detects a project's framework and build method from its files. |
| `firewall` | Reconciles prefix-tagged ufw rules against a desired set, with lockout-safety checks. |
| `semver` | Compares release version strings by semantic-versioning precedence. |
| `upgrade` | Fetches the latest release for stable, beta and edge channels from a GitHub repo and compares versions. |

## Stability

Pin a version in `go.mod`. The API may change between minor releases.

## Dependencies

Every package uses the Go standard library only. The module has no third-party requirements, and that is kept as a rule.

## Contributing

See [CONTRIBUTING.md](../.github/CONTRIBUTING.md) in the repository root. Changes to `kit/` go through the same pull request flow as the rest of the repository.

## License

Apache-2.0. See [LICENSE](LICENSE).
