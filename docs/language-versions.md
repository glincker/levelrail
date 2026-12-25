---
title: "Language versions"
description: Find apps on a language or base image past end of life and open the pull request that moves them.
"og:url": "https://docs.levelrail.com/language-versions"
---

A language version past its end of life gets no security fixes. Levelrail shows which apps use one, and opens a pull request that moves an app to a supported version.

## Where the version comes from

In this order, and the page always says which one was used:

1. A version variable of the running image (official Node.js, Python, Ruby, PHP, Go, Java and .NET images set one).
2. The base images recorded by the last Dockerfile build, or the image tag of the app.
3. Files in the repository: the Dockerfile (only for apps that build with it), `engines.node`, `.nvmrc`, `.python-version`, `runtime.txt`, `.ruby-version` and `go.mod`.

A version that cannot be told is shown as "not known". That is not a pass. A range such as `>=16` or a tag such as `latest` is not a version. Images of apps on another server are not read, the build record is used instead.

The list of all apps reads a repository only when the image and the build record name no language, and only for apps whose sensitive data you may read.

## Dates

The end of life dates ship with each release. No service is called. They come from the Node.js release schedule, the Python developer guide, the Ruby maintenance branches page, the PHP supported versions pages, the Go release history, the Eclipse Temurin support page (Java), the .NET support policy, the Debian releases page (end of long term support) and the Alpine releases page. Where a project publishes only a month, the version counts as supported to the end of that month. Java long term versions publish an "at least until" date: it is shown that way, warned about as it nears, and after it the version shows as not known.

## The pull request

On the app page, open the supply chain view and use **Review change**. In the update center, pick several apps and review them together. From the CLI:

```sh
levelrail-cli apps runtimes list --expired
levelrail-cli apps runtimes fix web api --dry-run
levelrail-cli apps runtimes fix web api --yes
```

`--to` picks another version, the default is the next supported one. `--product` picks which language or base system to move when an app has several.

- You see the exact lines first. If a file changes after that, the request is refused and you review the new change.
- Nothing is merged or deployed. A new major version can change behaviour, so the pull request and its build are the test.
- A move that can break the app is said before you open it. A .NET change is shown for you to make by hand, because the project file decides the version.
- One pull request per app. Apps that share a repository and need the same change share one.
- A digest pin, a build argument or an older image variant such as `-buster` is shown and left alone. `go.mod` is shown and never edited.
- Opening needs `write:sensitive` on the app, and a shared git connection needs it on the account. Agents cannot open it.
- GitHub and GitHub Enterprise Server only. Elsewhere the newer image tag is shown so you can change it by hand.
- An app from a template is moved with the template upgrade.

## Settings

| Runtime setting | Default | Meaning |
| --- | --- | --- |
| `language_versions.warn_days` | `90` | How long before the end date a version shows as ending soon. |
| `language_versions.stale_after_days` | `180` | Age after which the shipped dates are marked as possibly out of date. |
| `language_versions.cache_seconds` | `900` | How long detected versions are reused by the list. |
| `language_versions.repo_reads_per_hour` | `120` | Most repository lookups per hour. |
| `language_versions.pull_requests_per_hour` | `30` | Most pull requests per hour, and most attempts per app. 0 turns opening off. |
| `language_versions.list_timeout_seconds` | `20` | Time limit of the list of all apps. |
| `language_versions.list_concurrency` | `4` | Apps read at once by that list. |
| `language_versions.list_max_failures` | `3` | The list stops reading repositories after this many failures. |
| `language_versions.cache_max_bytes` | `262144` | Larger repository reads are not kept in memory. |
| `language_versions.failure_cache_seconds` | `60` | Wait before a failed repository read is tried again. |
