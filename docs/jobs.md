---
title: "Jobs"
description: Run a command once, to completion, with N completions, a parallelism cap, retries with exponential backoff and a final Succeeded or Failed status.
"og:url": "https://docs.levelrail.com/jobs"
---

For commands that run on a schedule, see [Scheduled jobs](/scheduled-jobs). This page covers the other kind: a command you run once and want to know finished.

## One-shot jobs

A one-shot job runs a command in a fresh container built from an app's current image, with the app's env, secrets, volumes and network, the same way a scheduled job does in its default mode. It can run the command several times, some of them side by side, retry failures, and report one final status.

```bash
levelrail-cli jobs run web --command "node scripts/backfill.js" \
  --completions 10 --parallelism 3 --backoff-limit 4 --timeout 15m --wait
```

| Flag | Meaning |
| --- | --- |
| `--command` | The command. Quotes group words; no shell is involved, so use `sh -c '...'` for a pipeline. You can also pass the argv after `--`. |
| `--completions N` | Runs that must succeed. Default 1. |
| `--parallelism P` | Most runs in flight at once. Default 1. |
| `--backoff-limit B` | Failed attempts tolerated across the whole job before it is declared Failed. |
| `--timeout D` | Timeout of each attempt. |
| `--wait` | Block until the job settles. The exit code is 5 when it failed. Ctrl-C or SIGTERM cancels the job on the server and exits 130. |
| `--keep-running-on-interrupt` | With `--wait`, leave the job running when interrupted and print its id and the `jobs cancel <job-id>` command. |

`jobs run` is the way to run a one-off command today, for example a migration or a console task. The shorter form below is the usual way.

A failed attempt is retried after an exponentially growing delay (first delay `APP_JOBS_RETRY_BACKOFF`, capped by `APP_JOBS_RETRY_BACKOFF_MAX`). Every attempt is a normal run: it appears in `jobs history <app>` with its output and exit code. An attempt that has to wait because the app already has `APP_JOBS_MAX_CONCURRENT_PER_APP` jobs running is not a failure and spends none of the backoff budget.

The job ends `Succeeded` when all completions succeeded, or `Failed` once more than `backoff-limit` attempts have failed. The status carries the counts: completions succeeded, failed attempts, runs in flight and the IDs of the runs.

### Run a command with `apps run`

```bash
levelrail-cli apps run web -- bin/rails db:migrate
levelrail-cli apps run shop --service worker --timeout 5m -- node scripts/backfill.js
```

`apps run` starts a one-shot job, waits for it, prints the output and exits with the command's own exit code, so it works in scripts and CI. No terminal is needed. The output is printed when the command finishes, not line by line. Ctrl-C cancels the run on the server: the container is killed and removed. A timeout exits 124, and a job that failed without a command exit code (the container could not start) exits 5. Secret values are redacted from the output, and the command line is never echoed. `--service S` targets one service of a multi-service app. `--json` prints the finished job, output included, and nothing else. `apps run` sends a backoff limit of 0, so a failed command runs once; `--retries N` allows N more attempts. Use `apps exec` instead to run inside the live container.

The dashboard has the same thing on an app's **Exec** tab, in the **Run in a fresh container** card. It splits the line into arguments without a shell, always sends a backoff limit of 0, polls the job once a second and shows the output and exit code when it ends. While a run is active it offers Cancel, it takes an optional timeout in seconds, and it lists the last 10 runs of this page view (kept in memory only). The Exec tab's first card, by contrast, runs inside the live container.

### API

`POST /api/v1/jobs/runs` starts a job and answers 202 with its status. `GET /api/v1/jobs/runs/{id}` returns the status. One-off runs and scheduled jobs follow console exec access rules: starting a one-off run, and creating, updating or running a scheduled job now, needs the root ability on the app and exec enabled for that app (`PUT /api/v1/apps/{name}/exec-access`). Reading needs read. The `GET` answer also carries the newest attempt's `exit_code`, `run_status` and `output` (at most `APP_JOBS_MAX_OUTPUT_BYTES` bytes, default 65536, the same limit a run keeps; `output_truncated` is set when the output was cut), so one call is enough to see what the command printed. The `output` field (and a job's `last_run_output`) is only returned to callers with the read_sensitive ability, since a command can print values that redaction does not know about; a read-only caller gets the status and exit code plus `output_withheld: true`.

Limits are runtime settings (Settings, `levelrail-cli settings` or the API), seeded from env: `apps_run.max_concurrent_per_app` (`APP_RUN_MAX_CONCURRENT_PER_APP`, default 3, a run past it gets 429), `apps_run.max_timeout_seconds` (`APP_RUN_MAX_TIMEOUT_SECONDS`, default 3600, a longer requested timeout is lowered), `apps_run.memory_limit_mb` and `apps_run.cpu_limit_millis` (default 0, the app's own limits). The run container gets the app's image, env, secrets, volumes and network, with no published ports, no restart policy and no healthcheck, and it is removed after the run, on cancel, and by the restart sweep. The `GET` answer also carries the newest attempt's `exit_code`, `run_status` and `output` (at most `APP_JOBS_MAX_OUTPUT_BYTES` bytes, default 65536, the same limit a run keeps; `output_truncated` is set when the output was cut), so one call is enough to see what the command printed.

```json
{ "app": "web", "command": ["node", "scripts/backfill.js"], "completions": 10, "parallelism": 3, "backoff_limit": 4, "timeout_seconds": 900 }
```

### Override a variable for one job

`--env K=V` (repeatable) on `jobs run <app>` or `apps run`, or `env` in the body of `POST /api/v1/jobs/runs`, sets a variable for that job only. It wins over the app's own value and is not saved. Values of 8 characters or more (4 when the name looks secret) are hidden in the output; `APP_JOBS_ENV_MASK_MIN_LENGTH` changes that. Keep real secrets as app secrets, which are hidden at any length.

### Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_JOB_DEFAULT_BACKOFF_LIMIT` | `3` | Backoff limit when the request gives none. `0` means no retries. |
| `APP_JOB_DEFAULT_TIMEOUT` | `10m` | Per-attempt timeout when the request gives none. |
| `APP_JOB_MAX_COMPLETIONS` | `100` | Largest `completions` accepted. |
| `APP_JOB_MAX_PARALLELISM` | `10` | Largest `parallelism` accepted. |
| `APP_JOB_ONESHOT_KEEP` | `100` | Finished jobs whose status is kept. Older ones are pruned together with their hidden task row. |

### Limits today

- Job status is stored, so `GET` keeps answering after a restart. A job that was still running when the control plane restarted is marked `Failed` with a message saying so, and its progress counts are kept. It is not resumed, because that could run the command twice: start a new job to redo the remaining work.
- These jobs run against an app. To run an image that has no app, see [Run an image without an app](#run-an-image-without-an-app).
- Each job leaves a hidden, disabled task row so its runs have a history to live in. It is named `oneshot-<job id>`, shows in `jobs list` and is removed when the job is pruned.

## Run an image without an app

An image job runs any image once in a project. There is no app to create and delete: you see the output while it runs, get the exit code, and the container is removed when it ends. The project keeps the history.

```bash
levelrail-cli jobs run --image curlimages/curl:8.10.1 --project shop -- curl -sS https://example.com
levelrail-cli jobs run --image ghcr.io/acme/tools:3 --project shop --environment staging \
  --env REGION=eu --secret API_TOKEN=env:API_TOKEN --memory 256 --timeout 5m -- ./sync-orders
```

The CLI waits and exits with the command's own exit code. A timeout exits 124, and a job that ended without an exit code exits 5. Ctrl-C cancels the job on the server. `--detach` returns at once. See earlier jobs with `jobs image list --project shop`, one job with its output with `jobs image get <job-id> --project shop`, and stop one with `jobs image cancel <job-id> --project shop`.

In the dashboard, open **Schedules** and choose **Run an image**. The same page lists the image jobs of a project with their output.

| Flag | Meaning |
| --- | --- |
| `--image` | The image. It is always pulled from its registry, never taken from the server's own copy, and it runs pinned to the digest the tag had at the start. |
| `--project` | The project the job belongs to, by id or name. |
| `-- <command>` | Exact words that replace the entrypoint and command of the image. No shell is involved. Leave it out to run the image as it is. |
| `--environment` | The environment whose rules and limits apply. Without it the project's default environment is used. |
| `--env K=V` | A variable. Repeatable. |
| `--secret K=env:VAR` | A secret from a local variable, or `K=file:PATH` from a file. Its value is hidden in the output, so it must have at least 8 characters. |
| `--memory`, `--cpu`, `--timeout` | Limits of the job. Without them the environment's defaults apply, then the settings below. |
| `--registry-credential` | A saved registry credential, for a private image. |

What to know:

- **Access.** Starting and cancelling a job needs write on the project, like creating an app. The history needs read, and the output needs `read_sensitive`.
- **Same rules as a deploy.** Deploy policies, image signature rules, project and environment quotas, deploy freezes and the emergency lock all apply. An environment that is protected or needs approval refuses image jobs, because a job cannot wait for one. For a linked agent, each job counts as one deploy of its daily cap.
- **Isolated.** The container gets a network of its own, and no volumes, host paths, published ports, devices or Docker socket.
- **Values are not stored.** The history keeps the names of the variables, never their values.
- **Where it runs.** Image jobs run on the control plane server.
- **Restarts.** A job that was running when the control plane restarted is marked `interrupted` and its container is removed. It is not started again, because that could run the command twice.
- **Output.** The last `APP_JOBS_MAX_OUTPUT_BYTES` bytes are kept.

### Image jobs in the API

`POST /api/v1/projects/{id}/image-jobs` answers 202 with the job once every check passed. Poll `GET /api/v1/projects/{id}/image-jobs/{jobId}` for the status and output. `output_start` says how many bytes of output came before `output`, so a client can print only what is new. `GET /api/v1/projects/{id}/image-jobs` lists the jobs without output, and `POST /api/v1/projects/{id}/image-jobs/{jobId}/cancel` stops one.

```json
{ "image": "ghcr.io/acme/tools:3", "command": ["./sync-orders"], "env": { "REGION": "eu" }, "memory_limit_mb": 256, "timeout_seconds": 300 }
```

The status is `starting`, `running`, `succeeded`, `failed`, `timed_out`, `cancelled` or `interrupted`.

The limits are live settings under `image_jobs` in [Deploys runtime settings](/runtime-settings-deploys#image_jobs): how many jobs a project may run at once (default 3), the default and longest timeout (10 minutes and 1 hour), the pull timeout, the default and highest memory (512 MB and 4096 MB) and CPU (1 and 4 cores), and how many jobs the history keeps (50 per project).

**Run again** on an image job reopens the form. Values are not kept, so enter each variable again and pick the registry credential.

## Run history, logs and overlap

A one-off run keeps its history under its job ID: `jobs history <app> <job-id>` and `jobs logs <app> <job-id>` work with the same access as scheduled job history. Starting a one-off job while others of the same app are running lists them (`other_running` in the API answer). A one-off Spark job that sets no `--backoff-limit` uses the `jobs.spark_backoff_limit` setting, 0 by default, so a failed submit is not repeated.

### Run a scheduled run again

`jobs rerun` starts a past run of a scheduled job as a new one-off job. It needs the same access as running the job: the root ability on the app, with exec enabled for it.

```bash
levelrail-cli jobs rerun web <job-id> <run-id>
levelrail-cli jobs rerun web <job-id> <run-id> --env DRY_RUN=1 -- ./report --month 11
```

`--env KEY=VALUE` (repeatable) sets a variable for this run only and the job is not changed. The audit log records the variable names, not their values. Arguments after `--` (or `--command`) replace the command. Do not pass secrets this way.

## Run a Spark job on one small server

Install the `spark-local` template, then give a job a `spark` block instead of a command. Levelrail builds the `spark-submit` line, runs it in a fresh container of the app, and caps its memory. The job runs in local mode, with no Docker socket and no privileged flags.

```bash
levelrail-cli jobs create spark-local wordcount --schedule "0 3 * * *" \
  --spark /opt/spark/work-dir/jobs/wordcount.py
```

For a one-shot run use `levelrail-cli jobs run spark-local --spark /opt/spark/work-dir/jobs/wordcount.py --wait`. Repeat `--spark-arg` for job arguments, and set `--spark-master` or `--spark-log-dir` to change the defaults. The same preset is the `spark` block on `POST /api/v1/apps/<app>/jobs` and `POST /api/v1/jobs/runs`.

- `spark.application` is the job file, `spark.args` its arguments, `spark.master` is `local`, `local[N]` or `local[*]` (default `local[2]`).
- The full driver log is written to a file under `spark.log_dir` (default `/opt/spark/work-dir/logs`, a folder of the template volume), one file per run. The same text is shown in the run output, which is cut to the usual output limit.
- The container memory cap is `memory_limit_mb` on the job, or the live setting `jobs.spark_memory_limit_mb` (default 1024). The driver heap is `jobs.spark_driver_memory_percent` of it (default 60). The template proof of the word count job peaked at 616 to 707 MiB, so the default fits a server with about 1 GB to spare for the job.
- The timeout is `timeout_seconds` on the job, or `jobs.spark_timeout_seconds` (default 3600). A run that passes it is killed.

### Spark jobs in the dashboard

The Jobs tab of a Spark app has a Spark section with the run history, a driver log viewer, a schedule editor and a resource preset picker (memory cap and driver share). The `spark-local` template runs a job and exits, and the `spark-notebook` template starts JupyterLab with PySpark in local mode behind a generated access token. Everything runs in local mode on one server, so a job is limited by that server's memory and CPU, not spread over a cluster.

**Status and limits.** The preset and both templates ran on an arm64 server. The Spark section of the Jobs tab is covered by unit tests and has not been checked in a browser against a real run. The Kafka example below has not run against a live cluster. Tracked in [issue 1846](https://github.com/glincker/levelrail/issues/1846).

## Read a Kafka topic from a Spark job

This example reads a topic from the `kafka-cluster` template, counts messages per key and writes the result as Parquet. It has not been run to the end against a live cluster yet, so treat it as a starting point. The Spark app and the Kafka brokers are separate apps on separate Docker networks, so put them on one private network first (`levelrail-cli private-networks create data --members <kafka-app>,<spark-app>`, see [Private networks](/private-networks)). On that shared network each broker also answers to its stack service name (`kafka-1`, `kafka-2`, `kafka-3`), which is what the brokers advertise to clients, as long as no other member claims those names (see [names members resolve](/private-networks#names-members-resolve)). A job container joins the private network just after it starts, and name resolution from a job has not been proven yet. The first run downloads the Kafka connector from Maven, so the server needs outbound internet, and the 4.3.0 connector pulls about 60 MB of jars into the ivy folder.

Save this as `/opt/spark/work-dir/jobs/kafka_counts.py` in the Spark app volume:

```python
import os
from pyspark.sql import SparkSession
from pyspark.sql.functions import col

user = os.environ["KAFKA_USER"]
password = os.environ["KAFKA_PASSWORD"]
jaas = (
    "org.apache.kafka.common.security.scram.ScramLoginModule required "
    f'username="{user}" password="{password}";'
)

spark = (
    SparkSession.builder.appName("kafka-counts")
    .getOrCreate()
)

events = (
    spark.read.format("kafka")
    .option("kafka.bootstrap.servers", "kafka-1:9092,kafka-2:9092,kafka-3:9092")
    .option("kafka.security.protocol", "SASL_PLAINTEXT")
    .option("kafka.sasl.mechanism", "SCRAM-SHA-512")
    .option("kafka.sasl.jaas.config", jaas)
    .option("subscribe", "events")
    .option("startingOffsets", "earliest")
    .load()
)

counts = events.select(col("key").cast("string").alias("key")).groupBy("key").count()
counts.show()
counts.write.mode("overwrite").parquet("/opt/spark/work-dir/out/kafka_counts")
spark.stop()
```

`spark-submit` starts the JVM before the script runs, so `spark.jars.packages` set inside the script is ignored and the read fails with `KAFKA_DATA_SOURCE_NOT_ENABLED`. Put the connector in a Spark conf folder on the volume instead: create `/opt/spark/work-dir/conf/spark-defaults.conf` with the two lines `spark.jars.packages org.apache.spark:spark-sql-kafka-0-10_2.13:4.3.0` and `spark.jars.ivy /opt/spark/work-dir/.ivy2` (the container user has no home, so Ivy needs that folder), copy the files of `/opt/spark/conf` next to it, and set `SPARK_CONF_DIR=/opt/spark/work-dir/conf` on the Spark app.

Set `KAFKA_USER` to `admin` and `KAFKA_PASSWORD` to the generated Kafka password as environment values on the Spark app (a template app is named `<name>-spark`, for example `levelrail-cli env set spark-local-spark KAFKA_USER=admin ...`), create the `events` topic first (the cluster does not create topics on its own), then run it:

```bash
levelrail-cli jobs run spark-local --spark /opt/spark/work-dir/jobs/kafka_counts.py --wait
```

With TLS turned on in the Kafka template, use `SASL_SSL` as the protocol and add `kafka.ssl.truststore.location` and `kafka.ssl.truststore.password` options that point at a copy of the template's `truststore.p12`.
