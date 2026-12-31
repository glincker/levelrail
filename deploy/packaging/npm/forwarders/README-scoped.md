# @levelrail/cli

<p align="center"><img src="https://raw.githubusercontent.com/glincker/levelrail/main/docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: a lightweight, self-hosted deployment platform" width="720"></p>

Levelrail CLI (@levelrail/cli): deploy apps from your terminal with [Levelrail](https://levelrail.com), an open source self-hosted PaaS and Vercel and Coolify alternative for your own servers. Git push deploys, preview environments, rollbacks, free HTTPS and managed databases, on your own VPS or home server.

```
npx @levelrail/cli help
npm install --global @levelrail/cli
levelrail-scoped auth login --device
```

This package is the scoped alias of the canonical [`levelrail-cli`](https://www.npmjs.com/package/levelrail-cli) package, pinned to the same version. It installs the client only, never the server.

Binary name: `levelrail-scoped`. It is deliberately not `levelrail-cli` (owned by the canonical package) or `levelrail` (owned by the unscoped `levelrail` package), so installing several of these globally never fails with EEXIST. `npx @levelrail/cli` works because the package has a single bin.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com) &middot; [CLI reference](https://docs.levelrail.com/cli-reference)

Apache 2.0.
