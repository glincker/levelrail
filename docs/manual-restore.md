---
title: "Get your data back without Levelrail"
description: Decrypt and load Postgres, MySQL and volume backups from your storage bucket with psql, mysql, tar and age, with no control plane running.
"og:url": "https://docs.levelrail.com/manual-restore"
---

Backups are ordinary database dumps and tar files. You can load them with standard tools on any machine, with no control plane. For the normal way, see [Backups and storage](/backups-and-storage).

## What you need

- The backup object, downloaded with any S3, SFTP or other client for your storage.
- For encrypted objects, the key file `backup-encryption.key` from the data directory (or from `APP_BACKUP_ENCRYPTION_KEY_FILE`). Keep a copy off the server. Without it an encrypted backup cannot be opened.
- [age](https://age-encryption.org), `zstd`, and the client tools for your engine.

## Find the object

| Backup | Object name |
| --- | --- |
| Database | `<database>/<database>-<time>-<id>.dump` |
| App volume | `volumes/<app>/<volume>/<time>-<id>.tar` |
| SQLite file in a volume | `volumes/<app>/<volume>/<time>-<id>.db` |

Your storage target may put these under its own folder.

## Decrypt and decompress

The end of the name says how the object is stored.

| Name ends with | Command |
| --- | --- |
| `.zst.age` | `age -d -i backup-encryption.key OBJECT \| zstd -d -o OUTPUT` |
| `.zst` | `zstd -d OBJECT -o OUTPUT` |
| neither | Use the file as it is. |

Database dumps are only encrypted when the storage target has dump encryption turned on. New volume backups are compressed and encrypted.

## Postgres

The dump is plain SQL, so load it with `psql`. `pg_restore` does not read it. Load into an empty database:

```bash
createdb -U postgres restored
psql -v ON_ERROR_STOP=1 -U postgres -d restored -f shop.sql
```

The main database is dumped without owners or grants.

## MySQL and MariaDB

The dump is plain SQL for one database, so create it first:

```bash
mysql -u root -p -e 'CREATE DATABASE restored'
mysql -u root -p restored < shop.sql
```

For MariaDB use the `mariadb` client in place of `mysql`.

## Dumps with several databases

When the server held more than one database, the file starts with `-- levelrail-multi`. It has one section per part, and each must be loaded in the right place, so split it first:

```bash
awk '/^-- levelrail-multi /{n=$3; next}
  n && $1=="--" && $2=="levelrail:" n {i++; out=sprintf("part%02d-%s.sql", i, $3); print out, $4 > "parts.txt"; next}
  out {print > out}' shop.sql
```

`parts.txt` lists each part with its database name in base64 (`echo NAME | base64 -d`). Load the parts in number order:

| Part | Load into |
| --- | --- |
| `globals` (logins and grants) | The server's default database |
| `database` | A new database with that name, created first |
| `after` (Postgres only, database owner and grants) | The server's default database |
| `main` | An empty database, as above |

Logins that were superusers come back unable to log in.

## App volumes

A volume backup is a tar of the volume's contents. Stop whatever uses the volume, then unpack into a new one:

```bash
docker volume create restored-data
docker run --rm -v restored-data:/data -v "$PWD":/in:ro alpine tar -xf /in/data.tar -C /data
```

A `.db` object is a single SQLite database file. Copy it to the path the app expects.

Incremental volume backups use a different format and are not covered here.

## Check the result

Count rows or open the files before you point an app at the copy. A backup you have never loaded is not proven, so try this once before you need it, or use [restore drills](/prove-your-backups-work).
