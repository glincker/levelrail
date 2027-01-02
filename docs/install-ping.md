---
title: "Anonymous install ping: every field and how to turn it off"
description: "The optional anonymous install ping: the six fields it sends, when it sends nothing, and how to turn it off."
"og:url": "https://docs.levelrail.com/install-ping"
---

Levelrail can send a small anonymous ping so the project can count active installs and which versions they run. No endpoint is built in: **nothing is sent until an endpoint URL is set.**

## Every field

| Field | Example | Meaning |
| --- | --- | --- |
| `instance_id` | `3f9c0a...` (32 hex characters) | Random, made on the host, tied to nothing else. Delete `install-ping-id` in the data directory to reset it. |
| `event` | `install` | `install`, `upgrade`, `heartbeat` (daily) or `uninstall`. |
| `version` | `v1.4.0` | The Levelrail release. |
| `os` | `linux` | Operating system. |
| `arch` | `amd64` | CPU architecture. |
| `install_method` | `script` | `script`, `container` or `binary`. |

There is nothing else: no IP addresses in the payload, no host names, domains, user names, app names or counts. The collector in `deploy/telemetry-collector/` stores these fields and the day an instance was first and last seen, and does not store the source address.

## When nothing is sent

- No endpoint URL is set (the default).
- `DO_NOT_TRACK=1` or `LEVELRAIL_TELEMETRY=off`.
- The host or the settings switch has it turned off.
- CI, demo mode, development builds, and offline bundle installs.

A send has a 3 second limit and a failure is ignored. It never fails or delays an install.

## Turn it off

```sh
sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail telemetry off
```

Use the server's data directory. The command writes `install-ping-off` there; delete that file to allow the ping again. To opt out at install time:

```sh
sudo LEVELRAIL_TELEMETRY=off sh install.sh
```

The dashboard has the same switch under runtime settings (**Anonymous install ping**).

## See what is sent

```sh
sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail telemetry status
sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail telemetry show
```

`show` prints the exact JSON of the daily heartbeat.

## Set an endpoint

Set the runtime setting **Install ping URL**, or `LEVELRAIL_TELEMETRY_URL` in the environment of the control plane and of `install.sh`. It must be an `https` URL.
