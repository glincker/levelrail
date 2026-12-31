---
title: "Disaster recovery"
description: Encrypted off-box backups of the control plane database, master key escrow, offline restore and scheduled restore drills, with the threat model.
"og:url": "https://docs.levelrail.com/disaster-recovery"
---

If the machine running the control plane dies, your apps keep running but you lose the thing that manages them: apps, domains, users, tokens, deploy history and every stored secret. Local [snapshots](/control-plane-backup) sit on the same disk, so they do not help. This page covers the off-box path: encrypted backups in an S3 compatible bucket, an escrow copy of the master key, a tested restore, and a drill that keeps proving it works.

```mermaid
flowchart LR
  subgraph Backup["Scheduled, on the server"]
    S["Cron schedule<br/>(APP_CONTROL_PLANE_OFFBOX_SCHEDULE)"] --> V["VACUUM INTO snapshot<br/>+ integrity_check"]
    V --> E["Encrypt to your age<br/>public keys"]
    E --> U["Upload .db.age + manifest<br/>to S3 / R2 / B2 / MinIO"]
  end
  subgraph Escrow["Set up once, kept offline"]
    MK["Master key +<br/>agent CA key"] --> EB["escrow.age<br/>(encrypted to your keys)"]
  end
  subgraph Drill["Weekly, proves it works"]
    U --> D["Restore drill:<br/>download, decrypt, integrity_check"]
    D --> R1{"Drill identity set?"}
    R1 -->|yes| Full["Full check: pass or fail"]
    R1 -->|no| Partial["Partial: checksum + manifest only"]
  end
  subgraph Restore["When you actually need it"]
    EB -.->|recover offline| MK2["Master key + agent CA<br/>on new machine"]
    U --> Dl["Download newest<br/>complete backup"]
    Dl --> Dec["Verify + decrypt<br/>(needs backup-identity.txt)"]
    MK2 --> Dec
    Dec --> Rs["levelrail restore"]
    Rs --> Rec["Control plane starts,<br/>reconciler converges"]
  end
```

Two things are needed to recover, and they are deliberately kept apart:

| Piece | What it is | Where it lives |
| --- | --- | --- |
| The backup | The control plane database, gzipped and encrypted with [age](https://age-encryption.org) to your public keys | Your storage destination (S3, R2, B2, MinIO, Wasabi) |
| The master key | Decrypts every stored secret. It is not in the database or in a backup | Your escrow bundle, stored offline |
| The agent CA key | Signs node agent certificates. It lives in the data directory (`agent-ca.crt.pem`, `agent-ca.key.pem`), not in the database | Your escrow bundle, stored offline |

The database alone restores your apps and users but leaves every secret unreadable. The master key alone restores nothing. Without the agent CA key a restored control plane generates a new CA, so every node agent has to be re-enrolled; the escrow bundle carries it so they reconnect on their own.

```mermaid
graph LR
    A["Control plane<br/>database"] -->|encrypted with age| B["Backup file<br/>in your bucket"]
    C["Master key +<br/>agent CA key"] -->|encrypted with age| D["Escrow bundle<br/>stored offline"]
    B --> E["Restore"]
    D --> E
    E --> F["New control plane,<br/>fully recovered"]
    style B fill:#bbf
    style D fill:#fcf
    style F fill:#9f9
```

## Threat model

| Threat | Outcome |
| --- | --- |
| The bucket is read by someone else (leaked keys, provider breach, curious admin) | They get ciphertext. Backups are encrypted to your public keys, so they need your private key. The bucket never holds a key that opens them. |
| The bucket is deleted or ransomwared | You lose off-box copies. Enable object versioning or object lock on the bucket, and keep the last backup you verified with a drill. |
| The server is compromised | The attacker already has the database and the master key. Off-box backups do not change that, but they let you rebuild on a clean machine. |
| Your private key is lost | Backups cannot be decrypted. Keep it in at least two offline places, and add a second person's key as a recipient. |
| Backup and escrow sit in the same bucket | Whoever reads the bucket gets the data and the key to it, which defeats the point. The UI and CLI refuse to upload escrow to the backup bucket and warn when the two destinations are the same. |
| A backup is tampered with | The manifest carries a SHA-256 of the ciphertext and of the plaintext, and age is authenticated encryption, so a flipped bit fails before anything is installed. |
| Someone restores another install's backup onto this server | Refused unless you pass `--force-install-id`. |

What the drill identity changes: if you set `APP_CONTROL_PLANE_DRILL_IDENTITY_FILE`, the server holds a private key that can decrypt backups so it can prove a full restore. Anyone who can read that key file on the server could already read the database, so the exposure is the same as a compromised server. Without it, drills verify only checksums and the manifest and say so ("partial").

## Set it up

The dashboard has a guided checklist under **Settings, Control plane backup**. The same steps on the CLI:

<Steps>
<Step title="Add a storage destination">

Connect a bucket under **Settings, Storage destinations** (see [object storage](/object-storage)). Use a bucket with versioning enabled.

</Step>
<Step title="Make a key pair on your own machine, not the server">

```bash
levelrail-cli control-plane-backups keys generate --out backup-identity.txt
```

The public key (starts with `age1`) is printed. The private key is written to the file with mode `0600` and never overwritten. Store it offline: a password manager, a hardware token, or a printed copy in a safe. Repeat on a second person's machine and add both public keys, so either can restore.

</Step>
<Step title="Point backups at the destination and your keys">

```bash
levelrail-cli control-plane-backups schedule set --enable --destination bkt_123 \
  --recipient age1yourkey... --recipient age1secondkey...
```

</Step>
<Step title="Take the first backup and look at it">

```bash
levelrail-cli control-plane-backups run-now
levelrail-cli control-plane-backups list --offbox
```

</Step>
<Step title="Write the escrow bundle and store it offline">

```bash
levelrail-cli control-plane-backups escrow --out escrow.age --ack
```

This writes `escrow.age` (the master key, the agent CA files and, if any target uses [incremental volume backups](/backups#incremental-volume-backups), their repository passwords in `restic-keys.json`, encrypted to your recipients) and `escrow.age.instructions.txt`. Do not put them in the backup bucket.

</Step>
<Step title="Run a drill">

```bash
levelrail-cli control-plane-backups drill run
```

</Step>
</Steps>

`levelrail-cli doctor` then reports `control_plane_dr` as ok.

### Schedule, retention and env defaults

| Setting | CLI flag | Env default | Default |
| --- | --- | --- | --- |
| Backup schedule (cron) | `--schedule` | `APP_CONTROL_PLANE_OFFBOX_SCHEDULE` | `0 2 * * *` |
| Drill schedule (cron) | `--drill-schedule` | `APP_CONTROL_PLANE_DRILL_SCHEDULE` | `0 5 * * 0` |
| Keep daily / weekly / monthly | `--retain-daily` etc. | `APP_CONTROL_PLANE_OFFBOX_RETAIN_DAILY`, `_WEEKLY`, `_MONTHLY` | 7 / 4 / 6 |
| Objects pruned per run | none | `APP_CONTROL_PLANE_OFFBOX_MAX_PRUNE_PER_RUN` | 50 |
| Scheduler tick | none | `APP_CONTROL_PLANE_OFFBOX_TICK` | `1m` |
| Wait before retrying a failed run | none | `APP_CONTROL_PLANE_OFFBOX_RETRY_AFTER` | `30m` |
| Lateness before "overdue" | none | `APP_CONTROL_PLANE_DR_GRACE` | `6h` |
| Drill identity file | none | `APP_CONTROL_PLANE_DRILL_IDENTITY_FILE` | unset (partial drills) |

All recipients (and the drill identity) must be the same kind of key: age refuses to mix classic `age1...` keys with post-quantum `age1pq1...` keys, and the settings form and CLI reject the combination. `keys generate` makes classic keys by default and post-quantum ones with `--hybrid` (decrypting those outside this tool needs age 1.3 or newer).

A per-install setting wins over the env default. Retention keeps the newest backup of each of the last N days, ISO weeks and months, the union of the three, and always the newest backup. Pruning removes at most the configured number of objects per run, oldest first, and also cleans up upload leftovers older than a day.

## What is stored

Objects go under the destination as:

```
cp-backups/<install-id>/2026/09/25/20260925T020000Z.db.age
cp-backups/<install-id>/2026/09/25/20260925T020000Z.json
```

The `.db.age` file is the gzipped SQLite snapshot (taken with `VACUUM INTO`, integrity checked) encrypted to your recipients. The `.json` manifest is written last, so a backup without a manifest is an incomplete upload and is ignored. It holds no key material:

| Field | Meaning |
| --- | --- |
| `install_id`, `key`, `created_at`, `binary_version` | Which install, when, and which release |
| `schema_version`, `migrations_applied` | Database schema at backup time |
| `sha256`, `size_bytes` | Of the encrypted object |
| `plain_sha256`, `plain_size_bytes` | Of the decrypted database |
| `recipient_count` | How many keys it is encrypted to |
| `contains_wrapped_secrets` | Always `true`: the database holds secret ciphertexts and wrapped data keys |
| `includes_master_key` | Always `false` |

A run is idempotent per schedule tick: if the manifest for that tick already exists nothing is uploaded again, and a run cut short (crash, network) is redone over the same keys on the next tick.

Secrets are bound to their storage slot (table, row and column), not to the machine, so a backup restored onto a new server decrypts as long as it has the same master key.

## Restore

Restore is an offline command on the server, because a database cannot be swapped under a running control plane. It refuses to run while another process has the database open. The full sequence for a lost machine (recover the key, rehearse, restore, start) is in the [runbook](#runbook-the-control-plane-machine-is-gone) below.

```bash
levelrail restore --from s3://my-bucket/cp-backups/<install-id>/ --identity backup-identity.txt
```

`--from` ending in `/` picks the newest complete backup under that prefix. A full key restores that one, and a local `.db.age` file (with its `.json` beside it) works too. Add `--dry-run` to download, verify, and decrypt the backup and run `integrity_check` without touching the live database.

The command checks, in order: the manifest, the ciphertext SHA-256 and size against the manifest, decryption, the plaintext SHA-256, SQLite `integrity_check`, that the schema is not newer than this binary (otherwise it refuses, run a newer release), and that the backup's Backup set ID (the `install_id` field) matches (this server's, if it has a database, and the one recorded inside the backup). It then writes the new database to a temporary file in the data directory, syncs it, keeps the current database as `levelrail.db.pre-restore` (and its `-wal` and `-shm` files) using hard links, and renames the new file over the live name in one step. A crash at any earlier point leaves the old database untouched. An earlier `.pre-restore` copy is kept under a timestamped name.

`--force-install-id` accepts a backup from a different install (moving to a new Backup set ID on purpose). `--endpoint`, `--region` and `--path-style` describe the bucket; credentials come from `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`.

Every step above, and the failure cases (an interrupted restore, a tampered backup, a wrong key, a newer schema, a mismatched install), is exercised by a test that runs in CI against an in-memory S3 server and generated keys.

<Accordion title="For contributors: which test covers which step">
| Step | Command | Covered by |
| --- | --- | --- |
| Make a key pair | `control-plane-backups keys generate` | `TestCLI_ControlPlaneDR_KeysGenerateAndEscrowRoundTrip` |
| Configure | `control-plane-backups schedule set ...` | `TestCLI_ControlPlaneDR_ScheduleShowAndSet`, `TestUpdateConfig_Validation` |
| Back up | `control-plane-backups run-now` | `TestRunBackup_LayoutManifestAndRoundTrip`, `TestRunBackup_ResumesAfterFailedUpload` |
| Write escrow | `control-plane-backups escrow --ack` | `TestBuildEscrow_RoundTripMultiRecipient` |
| Recover the key | `control-plane-backups escrow open` | `TestCLI_ControlPlaneDR_KeysGenerateAndEscrowRoundTrip` |
| Rehearse | `levelrail restore --dry-run` | `TestRunRestore_FromFileAndDryRun`, `TestRestore_DryRunLeavesLiveUntouched` |
| Restore from a bucket | `levelrail restore --from s3://...` | `TestRunRestore_FromS3PrefixAndKey` |
| Crash safety | interrupted restore | `TestRestore_CrashBetweenTempWriteAndRenameKeepsOldDatabase` |
| Tampering and wrong key | bit flip, other identity | `TestRestore_TamperAndWrongIdentity`, `TestRestore_TamperWithMatchingManifestStillFailsDecrypt` |
| Newer schema, other install | refusal | `TestRestore_NewerSchemaRefused`, `TestRestore_InstallIDGuard` |
</Accordion>

The dashboard shows the same steps as a Restore plan under Disaster recovery (`GET /api/v1/system/control-plane-dr/restore-plan`), and can generate a recipient key pair in the settings form. The private key is shown once and never stored on the server.

## Runbook: the control plane machine is gone

Moving to a new server while the old one still answers? `levelrail-cli control-plane-backups move --to-host <host> --dns-name <name>` takes a fresh backup, writes the key bundle and prints these steps with your values filled in, plus the DNS cutover checklist.

This is the exact sequence that was run, end to end, against a real S3 server
(SeaweedFS) with generated keys, restoring into an empty second data directory
after stopping the original control plane. Replace the placeholders.

What you need before the disaster: the age private key (`backup-identity.txt`),
`escrow.age`, the bucket name, endpoint and access keys of the backup bucket,
and the Backup set ID (the `cp-backups/<install-id>/` prefix in the bucket;
`levelrail-cli control-plane-backups list --offbox` shows it while the old server
still answers).

### Check the backups from a fresh server first

On a new server that has no admin yet, the setup screen offers "I am restoring a lost server". The CLI equivalent:

```bash
export APP_SETUP_TOKEN=... AWS_ACCESS_KEY_ID=... AWS_SECRET_ACCESS_KEY=...
levelrail-cli setup restore-preflight --api-url https://new-server \
  --endpoint https://s3.example.com --bucket my-backups --identity backup-identity.txt
```

What this step does:

- Lists complete control plane backups with age, size and whether this binary supports their schema version (read from the unencrypted manifest).
- Checks that the identity key opens the newest one by decrypting its age header only.
- Prints the offline `levelrail restore` command for the newest backup.

What it does not do:

- It restores nothing, and writes nothing to the server or the bucket.
- It does not download or verify the backup payload. Run the printed command with `--dry-run` for that.
- It does not recover the master key or agent CA, and does not restore app, database or volume data. Follow the steps below.

The API behind it needs the setup token and stops working for good once an admin exists. The identity key and bucket credentials are held in memory for that one request and are not stored or logged. They do travel to the server, so use HTTPS or an SSH tunnel. Private network object stores are allowed; loopback, link-local and cloud metadata addresses are refused. Limits: `APP_RESTORE_PREFLIGHT_TIMEOUT` (30s), `APP_RESTORE_PREFLIGHT_MAX_OBJECTS` (10000), `APP_RESTORE_PREFLIGHT_MAX_SNAPSHOTS` (25).

<Steps>
<Step title="Provision the new machine">

Install the same release (or a newer one). Do not start the control plane. Docker must be installed.

</Step>
<Step title="Recover the master key and agent CA">

This needs no running server and no network, and can run on your own machine or the new one:

```bash
levelrail-cli control-plane-backups escrow open escrow.age \
  --identity backup-identity.txt --extract ./recovered
mkdir -p /var/lib/levelrail-data
cp ./recovered/* /var/lib/levelrail-data/
```

You get `master.key`, `agent-ca.crt.pem`, and `agent-ca.key.pem`, mode `0600`, and an existing file is never overwritten. Delete `./recovered` afterwards. Alternatively set `APP_MASTER_KEY` instead of using the file. Without `--extract`, `escrow open` prints only the master key to stdout.

</Step>
<Step title="Rehearse">

A dry run touches nothing and checks the manifest, checksum, decryption, `integrity_check`, schema, and Backup set ID:

```bash
export AWS_ACCESS_KEY_ID=... AWS_SECRET_ACCESS_KEY=...
APP_DATA_DIR=/var/lib/levelrail-data levelrail restore --dry-run \
  --from s3://<bucket>/cp-backups/<install-id>/ --identity backup-identity.txt \
  --endpoint https://<endpoint> --region <region> --path-style
```

</Step>
<Step title="Restore">

Run the same command without `--dry-run`. It writes `/var/lib/levelrail-data/levelrail.db` and keeps any database that was already there as `levelrail.db.pre-restore`.

</Step>
<Step title="Start the control plane">

Use the same environment as before (the same `APP_*` settings, in particular `APP_DATA_DIR`). It applies any newer migrations (taking a pre-upgrade snapshot first), and the reconciler converges the containers toward the restored desired state.

</Step>
<Step title="Check it worked">

`levelrail-cli databases list` and `levelrail-cli apps list` show everything. `levelrail-cli backups trigger <database> --target <id>` succeeds, which proves the restored secrets decrypt with the recovered master key. `levelrail-cli control-plane-backups run-now` uploads a new backup. Then run `levelrail-cli control-plane-backups drill run`.

</Step>
</Steps>

What came back in the real run: all databases, backup targets and storage
destinations, tokens and settings. Containers that were already running on the
machine were left alone (not recreated), TLS databases kept their TLS state, and a
new backup through the restored backup target succeeded.

Things this runbook cannot do, because they are not in the backup:

- Anything that changed after the last backup (new apps, tokens, deploys): the
  restored state is the backup's.
- Managed database data and app volumes. They live on the node's disks and have
  their own [database backups](/managing-databases) and
  [volume backups](/backups-and-storage). On a truly new machine, restore them
  from those backups (`backups restore-as-new`) after the control plane is up.
- Without the escrow bundle or `APP_MASTER_KEY`, no stored secret can be read.
- Without the agent CA files the restored control plane makes a new CA and every
  node agent must be re-enrolled with a new [join token](/multi-node).

### Local snapshots

A local snapshot is on the dead machine's disk and never contains the master key. For a snapshot you still have (for example one downloaded earlier, or the pre-upgrade copy after a bad upgrade), `levelrail restore-snapshot` (`--list`, `--dry-run latest`, `--yes latest`) and `levelrail restore-db <file>` do the same offline swap and keep the old database as `.before-restore`. See [Control plane backup](/control-plane-backup#restoring).

## After a restore: containers the backup does not know

An app or database created after the backup was taken still runs, but the restored database does not know it. Every restore path (`restore`, `restore-db`, `restore-snapshot`, a restore staged in the dashboard, `rebuild` and a release rollback that puts the database back) leaves a marker, `after-restore.json`, in the data directory. While it is open, nothing is cleaned up on any server: not by the leftover check, not by automatic or manual disk clean up (only build cache and old log rows go), and no leftover networks or plugins. Deletes that were still waiting when the backup was taken are dropped, so what they would have removed shows up in this list instead, and a move between servers that was running then is marked as failed.

Decide under **Settings, Containers**, or in the terminal:

```bash
levelrail-cli containers after-restore list
levelrail-cli containers after-restore keep <name>                    # or keep --all
levelrail-cli containers after-restore take-back <name>               # shows the plan, --yes creates the app
levelrail-cli containers after-restore remove <name> --confirm <name>
levelrail-cli containers after-restore done
```

- **Keep** leaves the container alone for good, also when it is created again under the same name.
- **Take back** creates the app again with its name, image and port, only for an instance admin. Values of variables are never read out, so enter them: in the dashboard form, together with the listed volumes, or with `--env KEY=VALUE` and `--secret KEY=VALUE` in the terminal, which adds the volumes itself. The new app replaces the running container.
- **Remove** deletes the container for good. Named volumes stay.
- **Done** closes the review and normal clean up starts again. It is refused while a container is undecided, a server does not answer, or the volumes on the control plane server cannot be listed.

While the review is open, and for everything you kept also afterwards, nobody else can create an app or database under a name that is still in use on the server. Moves between servers that the restore ended are listed too, with whether the app stays stopped until somebody starts it.

A database cannot be taken back this way. Keep its container, save the data from the volume shown in the list, then create a new database under another name and load it there.

The `after_restore` doctor check warns while the review is open. Replacing the database file by hand leaves no marker: use one of the commands above.

## What has and has not been verified

The runbook above was run end to end on one machine: a control plane built from the release branch, real Docker, and a SeaweedFS S3 bucket, restoring into a second data directory. Off-box backups, escrow, a passing drill, `restore --dry-run`, the real restore from `s3://`, `restore-snapshot`, and `restore-db` were all exercised.

Not verified:

- A restore onto a physically different machine, and re-enrolling node agents with a restored or regenerated CA.
- Public ingress certificates and DNS after the move (the new machine has a new address; update DNS yourself).
- Provider specifics for AWS S3, R2, and B2. They use the same code path with a different endpoint, but only an S3-compatible server on localhost was used.
- Restoring a backup made by an older release into a newer one across many migrations. The schema check refuses a newer backup on an older binary.

## Restore drills

A backup nobody has restored is a hope. The drill runs on its own schedule (weekly by default, and once right after the first backup), and on demand with `drill run` or the Run drill button. It downloads the newest complete backup and restores it into a temporary directory through the same code path as a real restore, then runs `integrity_check`, compares the applied migrations with the manifest, and counts tables and rows. It never touches the live database.

- With `APP_CONTROL_PLANE_DRILL_IDENTITY_FILE` set, its public key is added as a recipient of every backup, so the drill can decrypt and do the full check.
- Without it the drill is partial: it downloads and verifies the ciphertext checksum and manifest only. The dashboard, `drill status` and doctor all say so.

The result (time, pass or fail, partial, duration) is stored and shown in the dashboard, `drill status` (exit code 1 when the last drill failed or none has run) and `doctor`.

## Game day

A game day, called **Recovery rehearsal** in the dashboard, answers one question: could you get this server back, and how long would it take? It is one timed pass over three steps:

1. A restore preflight against the destination: it lists the restorable backups and tries the drill key on the newest one.
2. The restore drill, which downloads the newest full backup into scratch space and checks it.
3. The rehydrate plan, which checks that every database and volume has a usable backup.

Live data and running apps are not touched, and the scratch copy is deleted when the drill ends. Only a root user can start a run, and only one runs at a time.

### In the dashboard

Open **Settings > Control plane backup > Disaster recovery** and choose **Run a rehearsal**. The confirmation says how large the download is when that is known. You can leave the page, the run continues on the server.

The result shows each step with its time and, when a step failed, the reason and one action that fixes it, such as **Back up now**. A step that was skipped or only checked in part is marked as such and does not count as a full pass. Below it are the recovery time and data loss window against your targets, and the last runs.

If the control plane restarts during a run, that run is shown as interrupted. It has no result, the next start deletes any scratch copy it left, and nothing starts again on its own.

### In the terminal

```bash
levelrail-cli control-plane gameday              # run one and wait for the result
levelrail-cli control-plane gameday --last       # show the last finished run
levelrail-cli control-plane gameday --history 10 # list the last runs
```

A failed step prints the next command under it. Exit code 1 means a step failed or a target was missed. All three need a root token.

### Targets and reminders

The measured recovery time is the elapsed time plus the rehydrate estimate. The data loss window is the oldest backup a recovery would use. Set `backups.target_rto_minutes` and `backups.target_rpo_hours` to compare them with a target.

Root users get one inbox item when the last run failed, missed a target, or is older than `cp_dr.rehearsal_max_age_days` (default 90, 0 turns the reminder off).

API: `POST /api/v1/system/control-plane-dr/gameday` starts a run, `GET` returns the last report, the run in progress and, with `?history=N` (1 to 100), past runs. `APP_GAMEDAY_TIMEOUT` (default 30m) bounds one run.

## Second destination

`levelrail-cli control-plane-backups schedule set --copy-destination ID` sends every new encrypted backup, with its manifest, to a second destination, ideally another provider or region, and applies the same retention there. A failed copy never fails the backup: it is recorded, shown in `schedule show` and `backups health`, and raises the `control_plane_backup_stale` alert. A copy that lags past `APP_BACKUP_COPY_LAG_ALERT` (default 1h, shared with app backup copies) does the same. Pass an empty value to turn it off. The second destination must be a different bucket from the first.

## Alerts and the doctor check

Off-box failures and failed or overdue drills fire the existing `control_plane_backup_stale` alert rule, so if you already created that rule you are covered. Create it if you have not:

```bash
levelrail-cli apps alerts create <app> --name "Control plane backup" --kind control_plane_backup_stale --channel-id CHANNEL
```

`levelrail-cli doctor` has a `control_plane_dr` check. It warns, with a fix, when off-box backups are off, no recipient is set, the last run failed, a run is overdue, escrow was never generated or confirmed, no drill has run, the last drill failed or is overdue, or the escrow destination is the backup bucket.

## After rotating the master key

[Rotating the master key](/master-key-rotation) makes your escrow bundle stale: it still holds the old key. Run `escrow` again and replace the stored copy. If the key comes from `APP_MASTER_KEY`, update that variable first, because the server can only read the key from its file or that variable, not from memory.

## API and MCP

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/system/control-plane-dr` | read |
| `PUT` | `/api/v1/system/control-plane-dr/settings` | write:sensitive |
| `GET` | `/api/v1/system/control-plane-dr/backups` | read |
| `POST` | `/api/v1/system/control-plane-dr/run` | write:sensitive |
| `POST` | `/api/v1/system/control-plane-dr/drill` | write:sensitive |
| `POST` | `/api/v1/system/control-plane-dr/escrow` | root |
| `POST` | `/api/v1/system/control-plane-dr/escrow/ack` | write:sensitive |

Restore is intentionally not an API call. The escrow endpoint returns the bundle already encrypted to your public keys; the plaintext master key never leaves the server process. The read-only MCP tools are `get_control_plane_dr_status`, `list_control_plane_offbox_backups` and `get_control_plane_drill_status`. None returns key material. With a root token, `get_data_recovery_report` reads the last data recovery run and what came back.

## Next steps

<CardGroup cols={2}>
<Card title="Control plane backup" href="/control-plane-backup">

Local snapshots, verification, and the offline restore commands.

</Card>
<Card title="Master key rotation" href="/master-key-rotation">

Rotate the key, then refresh your escrow bundle.

</Card>
<Card title="Restore by hand" href="/manual-restore">

Load app and database backups with standard tools.

</Card>
</CardGroup>
