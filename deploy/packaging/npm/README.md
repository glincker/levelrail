# levelrail-cli

<p align="center"><img src="https://raw.githubusercontent.com/glincker/levelrail/main/docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: a lightweight, self-hosted deployment platform" width="720"></p>

[![npm](https://img.shields.io/npm/v/levelrail-cli?label=npm)](https://www.npmjs.com/package/levelrail-cli)
[![npm downloads](https://img.shields.io/npm/dm/levelrail-cli)](https://www.npmjs.com/package/levelrail-cli)
[![License](https://img.shields.io/npm/l/levelrail-cli)](https://github.com/glincker/levelrail/blob/main/LICENSE)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/glincker/levelrail/badge)](https://scorecard.dev/viewer/?uri=github.com/glincker/levelrail)
[![GitHub stars](https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github)](https://github.com/glincker/levelrail)

Levelrail CLI: deploy, roll back and inspect apps from your terminal with [Levelrail](https://levelrail.com), an open source self-hosted PaaS and Vercel and Coolify alternative for your own servers. Git push deploys, preview environments, rollbacks, free HTTPS and managed databases, on your own VPS or home server.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com)

The package also installs `lrail`, the short name for `levelrail-cli`. Both run the same program. This package installs the CLI client only. It never installs or starts the Levelrail server; to run the platform itself, follow the [install guide](https://docs.levelrail.com/installing).

## Quickstart

```
npx levelrail-cli help
npm install --global levelrail-cli
yarn dlx levelrail-cli help
pnpm dlx levelrail-cli help
```

Point it at your instance and log in:

```
export APP_API_URL=https://your-dashboard-domain
levelrail-cli auth login --device
```

## Commands

`levelrail-cli help` lists the everyday verbs and `levelrail-cli help advanced` lists the rest:

- `login`, `status`, `open`: sign in, check the instance, print an app's URLs
- `up`, `deploy`, `rollback`: ship a directory or an image, go back one deploy
- `logs`, `env`, `domains`: inspect and configure an app
- `db`, `backup`, `restore`: databases and their backups
- `apps`: everything else about apps
- `time-machine`, `drift`, `backups readiness`: what changed, what is out of sync, and whether you could restore today

Full reference: [CLI reference](https://docs.levelrail.com/cli-reference).

## Verify what you install

The package installs a prebuilt binary for your platform (Linux, macOS or Windows, x64 or arm64) through optional dependencies. It has no install scripts. Published with npm provenance from GitHub Actions, so you can check where it was built:

```
npm audit signatures
```

Release binaries are also checksummed and signed; see [Installing](https://docs.levelrail.com/installing).

## Links

- Website: [levelrail.com](https://levelrail.com)
- Live demo: [demo.levelrail.com](https://demo.levelrail.com)
- Docs: [docs.levelrail.com](https://docs.levelrail.com)
- Source: [github.com/glincker/levelrail](https://github.com/glincker/levelrail)
- Issues: [github.com/glincker/levelrail/issues](https://github.com/glincker/levelrail/issues)

Apache 2.0.
