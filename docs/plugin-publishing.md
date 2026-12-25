---
title: "Publishing plugins"
tag: "Experimental"
description: "Make a plugin, sign it and publish your own signed index with the CLI, all offline."
"og:url": "https://docs.levelrail.com/plugin-publishing"
---

This page is for plugin publishers and for whoever maintains a marketplace index. Everything runs offline with `levelrail-cli plugins dev`: no server, no login and nothing uploaded. Levelrail hosts no index. You host your files and publish your image.

There are two keys with two jobs. The publisher key signs each plugin manifest. The index root key signs the whole index, and the index lists the publisher keys it vouches for. Keep both private keys off the servers that host the files.

## 1. Create the folder

```bash
levelrail-cli plugins dev init my-plugin --kind notification_channel
```

`--kind` is `notification_channel`, `dns_provider`, `panel_provider` or `cloud_provider`. The folder holds `plugin.yaml`, a `README.md` with the next commands and a `Dockerfile` for a static binary named `plugin`. Existing files are never overwritten. The program itself is yours to write: see [Write a plugin](/plugins#write-a-plugin).

## 2. Check the manifest

```bash
levelrail-cli plugins dev validate my-plugin/plugin.yaml
```

It runs the server's own manifest rules and lists the problems it finds, each with the field and a fix. It warns about a placeholder image digest and about outbound hosts that are not one specific public hostname. Add `--json` for scripts.

## 3. Pin the image and sign

Build and push your image, then put its digest after `@` on the `image` line. Make the publisher key once, then sign:

```bash
levelrail-cli plugins dev keygen --out publisher.key
levelrail-cli plugins dev sign my-plugin/plugin.yaml --key publisher.key --out my-plugin/plugin.sig
levelrail-cli plugins dev verify my-plugin/plugin.yaml --public-key <publisher public key>
```

The key file holds a base64 ed25519 seed, is readable only by you and is never overwritten. `sign` shows the name, version, digest, abilities and hosts being signed, and refuses an invalid or unpinned manifest.

Anyone who trusts your public key can now install the package directly:

```bash
levelrail-cli plugins trust add --name "Example Org" --public-key <publisher public key>
levelrail-cli plugins inspect --manifest my-plugin/plugin.yaml --signature my-plugin/plugin.sig
```

## 4. Publish your own index

An index lets people find and install your plugins from the Marketplace tab.

```bash
levelrail-cli plugins dev keygen --out root.key
levelrail-cli plugins dev index build --out draft.json
levelrail-cli plugins dev index add draft.json --manifest my-plugin/plugin.yaml --signature my-plugin/plugin.sig \
  --public-key <publisher public key> --manifest-url https://plugins.example.com/my-plugin/plugin.yaml \
  --name "My plugin" --category chat --changelog "First release"
levelrail-cli plugins dev index sign draft.json --key root.key --out index.json
levelrail-cli plugins dev index verify index.json --public-key <root public key>
```

`add` refuses a signature that does not verify, and copies abilities, outbound hosts, version and digest from the manifest, so the listing cannot disagree with it. Run it again to add another plugin or to replace a listing with a new version. Several publishers can share one index.

Every index carries a sequence number, and control planes reject a lower one than they have seen. `sign` continues from the index already at `--out`, so keep that file, or pass `--sequence` yourself.

Serve `index.json` and each `plugin.yaml` from your own web server over https. Operators add your source with its URL and your root public key:

```bash
levelrail-cli plugins marketplace sources add --url https://plugins.example.com/index.json --root-key <root public key>
```

For a default source on a whole install, set `APP_MARKETPLACE_URL` and `APP_MARKETPLACE_ROOT_KEY` on the control plane.

The same commands are listed under Publish your own on the Marketplace tab of the Plugins page.

## What the control plane checks

Before it shows or installs anything it verifies the index signature, the size cap, the sequence, every entry's shape, that each entry's publisher key is one the index lists, the manifest signature under that key, and that the fetched manifest equals the listing. Tampering with an entry after signing, signing with another root key, replaying an older index, listing a root or write ability, or pointing a manifest at a different digest each fail a test in `internal/plugin/marketplace_test.go`.

A sample index and manifest signed with throwaway keys live in `internal/plugin/testdata/marketplace`. Regenerate them with `UPDATE_MARKETPLACE_SAMPLE=1 go test ./internal/plugin -run Sample`.

## What you must do yourself

- Protect the root and publisher keys.
- Host the index and manifests over https and publish the image to a registry.
- Keep the last signed index, and never reuse a root key you lost control of.
