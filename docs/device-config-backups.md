---
title: "Router and switch config backups"
description: "Export OPNsense, MikroTik and OpenWrt configurations on a schedule, keep encrypted versions, and see exactly what changed."
"og:url": "https://docs.levelrail.com/device-config-backups"
---

Levelrail exports your router and switch configurations on a schedule, stores a new version only when something differs, and raises an attention item when a configuration changes or an export fails.

## Supported devices

| Kind | How it is read | Sign-in |
| --- | --- | --- |
| `opnsense` | HTTPS configuration download | API key as username, API secret as credential |
| `mikrotik` | REST API `/export` (RouterOS 7) | User and password |
| `openwrt` | `uci export` over SSH | Password or a private key without a passphrase |

## Add a device

```bash
export APP_DEVICE_CREDENTIAL='...'
levelrail-cli device-configs add --name edge --kind mikrotik --address 192.168.1.1 --username backup
levelrail-cli device-configs list
levelrail-cli device-configs run <id>
levelrail-cli device-configs versions <id>
levelrail-cli device-configs diff <id> <version>
levelrail-cli device-configs download <id> <version> --out edge.conf
```

`--interval-hours` defaults to 24 (0 means manual only) and `--retain` to 30 versions. In the dashboard the same settings are on the **Homelab** page.

## Security

- Credentials and exported configurations are encrypted at rest. They need a master key.
- Self-signed HTTPS devices must be pinned: run once, check the fingerprint in the error against the device, then pass it as `--fingerprint`.
- OpenWrt needs its SSH host key pinned, in the form `<type> SHA256:<hash>`.
- Exports can contain passwords. Downloading and comparing versions needs a root token.

## Limits

One export is bounded by `device_config.fetch_timeout` (default 1m) and `device_config.max_bytes` (default 4 MiB). See [runtime settings](/runtime-settings).

Deleting a source (`device-configs delete <id> --confirm NAME`) also removes its stored versions and cannot be undone.
