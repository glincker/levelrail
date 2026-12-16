---
title: "Build patches"
description: "Two per-app build settings change what gets built from a git checkout without touching the repository: a Dockerfile override and an ordered list of source patches."
---

Two per-app build settings change what gets built from a git checkout without touching the repository: a Dockerfile override and an ordered list of source patches. They apply to Dockerfile builds of git-sourced apps.

## Dockerfile override

The override text replaces the Dockerfile at `build.path` (or the default `Dockerfile` in the build directory) for every later build. The repository stays unchanged.

```
levelrail-cli apps build-settings set my-app --dockerfile-file ./Dockerfile.prod
levelrail-cli apps build-settings set my-app --dockerfile-file ""   # remove it
```

## Source patches

Each patch is a unified diff (`git diff` output works). Patches apply in the order stored, to the checkout, before the build. File paths are relative to the repository root, with the usual `a/` and `b/` prefixes. A patch can edit, add (`--- /dev/null`) or delete (`+++ /dev/null`) files, and cannot reach outside the checkout.

```
levelrail-cli apps build-settings set my-app --patch-file fix-cors.diff --patch-file pin-node.diff
levelrail-cli apps build-settings set my-app --clear-patches
```

The list you pass replaces the stored one. The patch name is the file name.

If a hunk does not match, the build stops and the log names the patch and the hunk, for example `source patch failed: patch "fix-cors.diff": hunk 1 of "src/server.js": context does not match near line 12`.

## What shows in the build

The build log lists `dockerfile override in use, sha256 ...` and one `applied patch <name>, sha256 ...` line per patch. Texts are never logged. A changed override or patch list changes the build settings hash, so an earlier image is not reused.

## Limits and access

The limits are runtime settings: `builds.dockerfile_override_max_bytes`, `builds.patch_max_count` and `builds.patch_max_bytes`. Saving either field needs the write:sensitive ability and is recorded in the audit log by field name, not by content. The API is the existing `PUT /api/v1/apps/{name}/build-settings` with `dockerfile_override` and `patches`.

See also [build performance](build-performance.md) and the [build center](build-center.md).
