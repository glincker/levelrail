---
title: "Runtime options"
description: The allowlisted container options a service can set under runtime, with their bounds, and how compose keys map onto them.
"og:url": "https://docs.levelrail.com/runtime-options"
---

`runtime:` on a service sets an allowlisted subset of `docker run` options. A change recreates the container.

| Key | Meaning |
| --- | --- |
| `shm_size` | Size of `/dev/shm`, such as `256m` |
| `read_only` | Read-only root filesystem (same as `security.read_only_rootfs`) |
| `tmpfs` | `/path:size=64m[,mode=1777,uid=,gid=,exec,noexec,nosuid,nodev]`; size is required |
| `ulimits` | `nofile`, `nproc`, `cpu`, `core`, `stack`, `memlock`, `fsize`; an integer or `{soft, hard}` |
| `init` | Run a minimal init as PID 1 |
| `stop_timeout` | Seconds between SIGTERM and SIGKILL; the app may hold a stop (and so a redeploy) this long, up to the operator ceiling |
| `extra_hosts` | `hostname:ip` entries; `host-gateway` is refused |
| `dns` | Up to 3 resolver IPs, used after the mesh resolver |
| `sysctls` | `net.core.somaxconn`, `net.ipv4.ip_local_port_range`, `net.ipv4.ip_unprivileged_port_start`, `net.ipv4.ping_group_range`, `net.ipv4.tcp_fin_timeout`, `net.ipv4.tcp_keepalive_{time,intvl,probes}`, `net.ipv4.tcp_max_syn_backlog`, `net.ipv4.tcp_syncookies`, `net.ipv4.tcp_tw_reuse`; not with `egress` |
| `cap_drop` | Capability names such as `NET_RAW`, or `ALL`. The `CAP_` prefix is optional. |
| `cap_add` | `NET_RAW`, `SYS_CHROOT`, `AUDIT_WRITE`, `MKNOD`, `SETFCAP`, `SETPCAP`. Refused unless the `runtime.cap_add_enabled` setting is 1. Dangerous capabilities are never accepted. |
| `no_new_privileges` | `false` needs the `runtime.no_new_privileges_off_enabled` setting; `true` is always accepted. |
| `volume_overlap` | `true` lets the old and new release overlap on a writable volume during a deploy (no downtime). Unset follows the `deploy.stop_first_default` setting. Never use it for a database or broker. In compose it is `x-levelrail-volume-overlap`. |
| `stop_signal`, `tty`, `stdin_open` | Signal that asks the app to stop, a terminal, and an open stdin. Local server only. |
| `logging` | `driver` (`json-file` or `local`), `max_size`, `max_files`. They can tighten the platform log rotation, not widen it. Local server only. |
| `mem_reservation`, `cpu_shares` | Soft memory floor (at least 6m) and CPU weight from 2 to 1024. Local server only. Compose `cpuset` sets the app's CPU pinning. |
| `pids_limit` | Process cap, at most the `runtime.pids_limit_max` setting (default 32768). Unset, the container keeps the platform default, `APP_CONTAINER_PIDS_LIMIT` (4096). |

If an app is killed on its stops, [Clean stops](clean-stops.md) says why and can set `init` or `stop_timeout` for you.

Counts and sizes are bounded by the `runtime.*` [runtime settings](/runtime-settings#deploys), for example `runtime.dns_max`, `runtime.ulimit_count_max` and `runtime.tmpfs_max`. Change them in Settings, with the CLI or the API and they apply to the next deploy or edit without a restart. The `APP_RUNTIME_*` variables only seed the defaults.

## Disk and network limits

`resources.io_read_bps` and `resources.io_write_bps` cap an app's disk read and write rate in bytes per second, and `resources.net_mbit` records a bandwidth cap in megabits per second. `0` or unset is unlimited, and an operator ceiling may apply (`APP_RESOURCES_MAX_IO_BPS`, `APP_RESOURCES_MAX_NET_MBIT`).

The disk caps apply to the block device behind the Docker data root, on the node that runs the container (local and agent nodes alike), when the container is created, so changing a cap recreates the container on the next reconcile (a brief restart for a single replica, whatever the deploy strategy; the old container is stopped gracefully first). Containers created by an earlier release keep their current caps until their next recreate. If the device cannot be resolved, such as on network or overlay storage, the caps are skipped and the app still starts. Docker has no bandwidth control, so `net_mbit` is stored and shown but not enforced yet. Set them with `levelrail-cli apps scale <app> --io-read 50Mi --io-write 20Mi --net-mbit 100`.

## Change them without editing the spec

`GET /api/v1/apps/{name}/services/{service}/runtime` returns the options, the keys that can be changed this way, the live limits and a `revision`. `PUT` to the same path takes an object with any of `tmpfs`, `ulimits`, `init`, `stop_timeout`, `extra_hosts`, `dns`, `sysctls` and `pids_limit`; a key left out or set to `null` is cleared. Send the revision as `If-Match`: a missing header gets 428 and a stale one 412. A bad value gets 422 with an `errors` object naming each bad key. `{service}` is the app name, or a compose service name. Reading needs the read ability, writing the sensitive-write ability, and a change is recorded in the app timeline and recreates the container.

In the dashboard, the app's Services tab has a Runtime options card for the same keys. It reads the editable keys and limits from the API, shows a server error at its field, and sends the revision with the save. It is read-only without the sensitive-write ability.

From the CLI: `levelrail-cli apps runtime show <app>` and `apps runtime set <app> --dns 1.1.1.1 --stop-timeout 30`. `shm_size`, `read_only` and `cap_drop` are set in the spec only and are kept as they are.

Refused: `cap_add`, `privileged`, `devices`, `security_opt`, host `pid`, `ipc`, `uts`, `network_mode` and `userns_mode`, and host bind mounts. Each fails validation with the key named.

```yaml
version: 1
services:
  web:
    build: {type: image, image: nginx:1}
    port: 80
    runtime:
      init: true
      stop_timeout: 30
      tmpfs: ["/run:size=16m"]
      ulimits:
        nofile: 65536
```

Compose files map `tmpfs`, `ulimits`, `init`, `stop_grace_period` (to `stop_timeout`), `extra_hosts`, `dns`, `sysctls`, `cap_drop`, `pids_limit` and `read_only` onto the same keys. A compose file can also set [networks](/compose-apps#networks). An invalid `cap_drop` or `read_only` fails the deploy. Any other invalid set is skipped with a warning that names it, and the rest of the block still applies. Nodes with an older agent refuse the deploy until upgraded.

A `tmpfs` entry in a compose file with no `size=` gets a default size of 64 MiB. Change it with the `runtime.tmpfs_default_bytes` setting, up to `runtime.tmpfs_max_bytes` (1 GiB by default). The `runtime:` block still requires `size=` on every entry.
