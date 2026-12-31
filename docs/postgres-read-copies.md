---
title: "PostgreSQL read copies"
description: "Add a streaming read replica of a managed PostgreSQL database on a node in another zone, and point apps at it with read_url."
"og:url": "https://docs.levelrail.com/postgres-read-copies"
---

A read copy is a streaming replica of a managed PostgreSQL database on a node
in another zone. It serves reads only until you [promote it](#promote-a-copy). There is no automatic
failover.

## Before you start

- PostgreSQL 14 or newer.
- Mesh networking is on (`APP_MESH_ENABLED=1`) and secrets are configured.
- The primary's node and the target node carry a zone label.
- Both nodes have the same CPU type. A copy between `amd64` and `arm64`, or to a node whose CPU type is not known, is refused.

## Add, list, remove

```sh
levelrail-cli databases copies add orders
levelrail-cli databases copies add orders --zone eu-b
levelrail-cli databases copies list orders
levelrail-cli databases copies remove orders --node <node id>
```

Adding and removing needs database admin access. The primary restarts once if
it was not yet published on the mesh. A database with copies cannot be moved or
deleted until they are removed.

## Using the copy from an app

Set a database reference to `read_url`, `read_host` or `read_port`. The value
points at a healthy copy in the app node's zone, and otherwise at the primary.
`url` and `host` always name the primary.

While a database has a copy, `read_url` logs in as `lr_read`, which can read
every table and is not a superuser, also when it points at the primary. With no
copy it is the same as `url`. The `password` field and `url` stay the owner's
login, so give an app only `read_url` if it must not be able to write.

The value is resolved when the container is created. A running app does not
move between the copy and the primary: if the copy falls behind, fails or is
removed, the app keeps the old address and login until its next deploy. Deploy
apps that use `read_*` after adding the first copy and after removing the last
one, which also removes `lr_read`.

## States

| State | Meaning |
| --- | --- |
| pending, seeding | The primary's data is being copied. |
| streaming | Healthy, serves `read_*`. |
| lagging, disconnected, unreachable | Reads go to the primary. |
| seeding_failed, needs_reseed | Remove the copy and add it again. |

## Promote a copy

Promotion makes a copy the primary. You must first make sure the current primary
cannot write, and say which case applies: `holder-stopped` (you stopped it) or
`holder-lost` (it is gone).

```sh
levelrail-cli databases replica promote orders --node <node id> --fence holder-stopped --dry-run
levelrail-cli databases replica promote orders --node <node id> --fence holder-stopped
levelrail-cli databases replica run orders
levelrail-cli databases replica status orders
```

`promote` runs the checks and records the request: the copy is streaming, its lag
is known and within `databases.promote_max_lag_seconds` (default 30) and no other
promotion is waiting. `--dry-run` records nothing. `run` carries the request out
and needs the `databases.promote_execute` setting on (off by default).

On the dashboard, use **Promote** on the copy (root only) and choose **I stopped
the current primary** or **The current primary is lost**. The same setting must
be on.

## Settings

| Setting | Default | Environment seed |
| --- | --- | --- |
| `databases.copy_max_lag_seconds` | 30 | `LEVELRAIL_DB_COPY_MAX_LAG_SECONDS` |
| `databases.copy_slot_max_wal_mb` | 4096 | `LEVELRAIL_PG_SLOT_MAX_WAL_MB` |
| `databases.copy_slot_free_percent` | 50 | `LEVELRAIL_PG_SLOT_WAL_FREE_PERCENT` |

The slot cap is the smaller of the size setting and that share of the space the
primary's volume can still hold. Replication is accepted from the copy node's
mesh address only. Removing the last copy resets the cap, and releases the mesh
port if nothing else uses it, which restarts the primary once.

Removal waits while the primary is stopped, because the slot lives in its data.
`remove --force` forgets a copy whose node cannot be reached. Its container and
data stay on that node and must be removed by hand.
