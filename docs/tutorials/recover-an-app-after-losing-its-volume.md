---
title: "Recover an app after losing its volume"
sidebarTitle: "Recover a lost volume"
description: Deploy a small app with a volume, back the volume up, destroy it, and bring the data back, timing each step and proving the data matches.
"og:url": "https://docs.levelrail.com/tutorials/recover-an-app-after-losing-its-volume"
---

A disk or node loss takes the app's data with it. This drill proves you can get that data back before it happens for real. You deploy a tiny nginx app with a named volume, write a marker file, back the volume up, destroy the volume, restore, and compare the marker. Every step below finished in a few seconds.

## Before you start

- A running Levelrail instance with the CLI logged in ([installing](/installing)).
- Shell access to the server, to remove the volume the way a disk loss would.
- No bucket needed: a `local` backup target stores the archive on the server. It proves the steps but does not protect you if the server is lost, so use a bucket for real data ([backups and storage](/backups-and-storage)).

<Steps>
<Step title="Deploy an app with a volume">

```bash
cat > app.yaml <<'EOF2'
version: 1
services:
  web:
    image: nginx:1.29-alpine
    port: 80
    volumes:
      - name: data
        path: /data
EOF2
levelrail-cli apps create --name drill --file app.yaml
```

```text
app "drill" created
name:     drill
port:     80
volume:   data -> /data
```

It is healthy about 15 s later (`levelrail-cli apps list`).

</Step>
<Step title="Write a marker file">

```bash
echo "drill-marker-$(date +%s)" > marker.txt
levelrail-cli apps volumes cp drill data marker.txt :marker.txt
levelrail-cli apps volumes ls drill data
```

```text
uploaded 24 bytes to marker.txt
-rw-r--r--          24  2026-12-15T14:21:34Z  marker.txt
```

</Step>
<Step title="Back up the volume">

```bash
levelrail-cli backup-targets create --name drill-local --provider local --path drill
levelrail-cli app-volume-backups trigger drill data --target bkt_EXAMPLE
levelrail-cli app-volume-backups list drill data
levelrail-cli app-volume-backups verify drill data --backup bkh_EXAMPLE
```

```text
ID                LABEL  PINNED  TARGET            STATUS     SIZE  STARTED               FINISHED
bkh_3DoV8MuP0POR         -       bkt_EXAMPLE       succeeded  362   2026-12-15T14:21:34Z  2026-12-15T14:21:36Z
```

Measured: 2 s to a succeeded backup, and the verification passed instantly (checksum, size and format all `ok`, see `app-volume-backups verifications`). Also keep a portable copy you can restore without the backup history:

```bash
levelrail-cli apps volumes export drill data --out data.tar.gz
```

Measured: 1.3 s.

</Step>
<Step title="Lose the volume">

Stop the app and remove its Docker volume, which is what losing the disk does to the data:

```bash
levelrail-cli apps stop drill
docker volume rm app-drill-data
levelrail-cli apps volumes ls drill data
```

```text
list files in drill/data: server returned 404: no such file in this volume (not_found)
```

The marker is gone.

</Step>
<Step title="Restore">

With the volume lost and the backup history intact, restore from the backup (the volume name is typed again to confirm, and it needs a root token):

```bash
levelrail-cli app-volume-backups restore drill data --backup bkh_EXAMPLE --confirm drill/data
levelrail-cli app-volume-backups restores drill data
```

Or fill the stopped app's volume from the portable archive from step 3:

```bash
levelrail-cli apps volumes import drill data --in data.tar.gz
```

```text
imported 1 entries (548 bytes) into drill/data
```

Measured: 2.4 s for the import. Keep the archive as well as the backup history. Deleting an app for good (for example with `--delete-data`) keeps its volume backups, but a recreated app of the same name does not inherit them: only a root token lists them, marked unowned, and can restore them with `restore-as-new`. The archive file restores with any token that can import into the app.

</Step>
<Step title="Verify the data">

```bash
levelrail-cli apps start drill
levelrail-cli apps volumes cp drill data :marker.txt got.txt
diff got.txt marker.txt && echo MARKER_MATCH
```

```text
downloaded 24 bytes to got.txt
MARKER_MATCH
```

</Step>
<Step title="Clean up">

```bash
levelrail-cli app-volume-backups delete drill data bkh_EXAMPLE
levelrail-cli apps delete drill --delete-data --confirm drill --yes
levelrail-cli backup-targets delete bkt_EXAMPLE --yes
rm -f marker.txt got.txt data.tar.gz app.yaml
```

A deleted app stays restorable for the undo window. Run `levelrail-cli apps purge drill --confirm drill` as root to free the name at once.

</Step>
</Steps>

## Where to go next

- [Backups and storage](/backups-and-storage): schedules, retention and encryption for volume backups.
- [Rehearse a control plane restore](/tutorials/rehearse-a-control-plane-restore): the same drill for Levelrail's own state.
- [Prove your backups work](/prove-your-backups-work): automatic verification and restore tests.
