---
title: "Usage modes"
description: Tell Levelrail how you use it so the sidebar, dashboard, settings and templates put the relevant things first.
"og:url": "https://docs.levelrail.com/usage-modes"
---

A usage mode changes what comes first. Nothing is removed, permissions do not change, and search and the command palette stay the same.

| Mode | Value | For |
|------|-------|-----|
| Server | `server` | Apps and sites that people reach |
| Home lab | `home` | Media, files and tools at home |
| Everything | `hybrid` | A bit of each. This is the default |
| This computer | `computer` | Building and trying things on your own machine |

## What a mode does

- Orders the sidebar and tucks pages you are less likely to need under **More**.
- Orders dashboard cards, with the rest under a closed **More** section.
- Orders settings areas and template categories.
- On **This computer** only, an administrator applying it for everyone also fills a few low resource settings. They are listed before you apply, and settings you already saved are left alone.

Values from older releases (`laptop`, `homelab`, `vps-single`, `vps-multi`, `team-k8s`, `iac`) are still accepted and behave like `hybrid`.

## Choosing a mode

- Dashboard: the setup flow asks once. Later, use **Settings, General**.
- For everyone: `levelrail-cli settings runtime set ui.mode home`, or the `APP_UI_MODE` environment variable as the starting value.
- For yourself: `levelrail-cli auth ui mode set home`.

## Your own changes

Moving a page or a card to **More**, or back, wins over the mode. These changes are saved to your account.

```sh
levelrail-cli auth ui layout get --json
levelrail-cli auth ui layout reset
```
