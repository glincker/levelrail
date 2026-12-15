---
title: "Rehearse a control plane restore"
sidebarTitle: "Rehearse a restore"
description: Take a control plane snapshot, verify it with a dry run against the live instance, then restore it into a throwaway data directory and boot a second copy to prove your apps and settings come back.
"og:url": "https://docs.levelrail.com/tutorials/rehearse-a-control-plane-restore"
---

A snapshot you have never restored is a guess. In this tutorial you take a local snapshot, check it against the live instance without changing anything, restore it into a scratch data directory, and start a second control plane from it on another port. The live instance keeps serving the whole time. The drill below took about a minute of typing and the restore itself under half a second.

## Before you start

- A running Levelrail instance and shell access to the server it runs on.
- A root token for the CLI, to take the snapshot ([control plane backup](/control-plane-backup)).
- Free disk for one extra copy of the database (the one used here was 20 MB).

<Steps>
<Step title="Take a snapshot">

```bash
levelrail-cli control-plane-backups create
levelrail-cli control-plane-backups list
```

Note the newest name, for example `levelrail-20261215T095127Z.db`. Snapshots live in `<data dir>/control-plane-backups/` and hold the database only, never the master key.

</Step>
<Step title="List and dry run against the live instance">

```bash
export APP_DATA_DIR=/var/lib/levelrail-data
levelrail restore-snapshot --list
levelrail restore-snapshot --dry-run latest
```

```text
levelrail-20261215T095127Z.db	20348928 bytes	2026-12-15 09:51:27Z
levelrail-20261214T223434Z.db	19640320 bytes	2026-12-14 22:34:34Z
snapshot levelrail-20261215T095127Z.db (schema version 3913, 20348928 bytes, taken 2026-12-15 09:51:27Z)
dry run: snapshot verified, nothing changed. Re-run without --dry-run to restore it.
```

`--dry-run` checks the file and prints what would change. The live database and the running server are untouched, so it is safe to run any time.

</Step>
<Step title="Copy the snapshot and key into a scratch directory">

The scratch directory is a normal data directory with the snapshot inside `control-plane-backups/` and the same master key beside it:

```bash
SNAP=levelrail-20261215T095127Z.db
D=/root/drill/cp
mkdir -p $D/control-plane-backups
cp -p /var/lib/levelrail-data/control-plane-backups/$SNAP* $D/control-plane-backups/
cp -p /var/lib/levelrail-data/master.key $D/master.key
chmod 600 $D/master.key
```

Without the master key the stored secrets in the copy cannot be read, which is exactly what you would hit in a real recovery if the key was not escrowed. See [disaster recovery](/disaster-recovery).

</Step>
<Step title="Restore into the scratch directory">

```bash
APP_DATA_DIR=$D levelrail restore-snapshot --yes latest
```

```text
restored /root/drill/cp/control-plane-backups/levelrail-20261215T095127Z.db (schema version 3913) to /root/drill/cp/levelrail.db
The master key is not part of a backup: secrets stay readable only with the master key that encrypted them.
```

Measured: 0.44 s for a 20 MB database.

</Step>
<Step title="Start a second copy on other ports">

The copy must not manage the live containers, so give it its own private view of the Docker socket (an empty file bind mounted over it) and move every listener to localhost:

```bash
cat > /root/drill/run.sh <<'SCRIPT'
#!/bin/sh
mount --bind /dev/null /var/run/docker.sock
export APP_DATA_DIR=/root/drill/cp
export APP_HTTP_ADDR=127.0.0.1:18090
export APP_INGRESS_HTTP_ADDR=127.0.0.1:18091
export APP_INGRESS_HTTPS_ADDR=127.0.0.1:18092
export APP_AGENT_ADDR=127.0.0.1:18093
exec nice -n 10 /usr/local/bin/levelrail
SCRIPT
chmod +x /root/drill/run.sh
unshare -m /root/drill/run.sh > /root/drill/copy.log 2>&1 &
```

The `unshare -m` mount namespace keeps the bind mount invisible to the live server. The copy logs that Docker is not reachable and boots degraded, which is what you want here.

</Step>
<Step title="Verify the copy">

```bash
sleep 10
APP_HTTP_ADDR=127.0.0.1:18090 levelrail healthcheck --ready
curl -s -o /dev/null -w "%{http_code}\n" 127.0.0.1:18090/readyz
grep -c "reconciled controller" /root/drill/copy.log
```

```text
ok
200
8
```

The log also shows the restored domains being loaded, for example `names":["shop.example.com"]` for each certificate that came back, and the migration step bringing the snapshot (schema 3913) up to the binary (schema 3915) after taking its own pre-migration snapshot. Each app name from `levelrail-cli apps list` on the live instance is present in the copy's database. To see the apps in a browser, tunnel to port 18090 and sign in with an account from the snapshot.

Measured: ready about 10 s after the start command.

</Step>
<Step title="Clean up">

Stop only the copy, by finding the process whose data directory is the scratch one, then delete the directory:

```bash
for p in $(pgrep -x levelrail); do
  tr '\0' '\n' < /proc/$p/environ | grep -q '^APP_DATA_DIR=/root/drill/cp$' && kill -TERM $p
done
rm -rf /root/drill
```

Check the live instance is untouched: `systemctl is-active levelrail` still says `active` and `levelrail-cli apps list` shows the same apps.

</Step>
</Steps>

## Where to go next

- [Control plane backup](/control-plane-backup): schedules, retention and verification.
- [Disaster recovery](/disaster-recovery): the off-box, encrypted path for a machine that is gone.
- [Recover an app after losing its volume](/tutorials/recover-an-app-after-losing-its-volume): the same drill for app data.
