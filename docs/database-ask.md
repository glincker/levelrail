---
title: "Ask a database a question"
tag: "Beta"
description: Turn a plain language question into one read-only SQL statement that you check and run yourself.
"og:url": "https://docs.levelrail.com/database-ask"
---

Type a question and get SQL back. The SQL is never run for you: it is put in the
editor, or printed, for you to check and run.

This feature is in beta. It has not been run on a real host yet. It works on
managed databases with a SQL console, not on key value stores or MongoDB.

## What is sent to the AI provider

Table names, column names, column types and your question. Row values are not
sent. Names can themselves be sensitive. In the question, only text shaped like
a secret is masked.

## Turn it on

Three things are needed:

1. An AI provider. See
   [configure a provider key](/ai-assistant-chat#enabling-it).
2. The instance switch, `ai.database_ask.enabled`, which is off by default.
3. The toggle for each database you want to allow.

## Dashboard

Open the database, go to **SQL Console** and turn on **Allow for this
database**. Type a question under **Ask in plain language** and click **Write
SQL**.

## CLI

```bash
levelrail-cli databases ask enable shop
levelrail-cli databases ask status shop
levelrail-cli databases ask shop "How many orders were placed last week?"
levelrail-cli databases ask disable shop
```

A refusal or no answer exits non-zero with the server's message.

## Permissions

Reading the status and asking a question need `read:sensitive`, and asking also
needs permission to query the database. Changing the toggle needs `root`.

## Limits

| Setting | Default |
| --- | --- |
| `ai.database_ask.max_tables` | 200 |
| `ai.database_ask.max_columns` | 2000 |
| `ai.database_ask.max_question_chars` | 1000 |
| `ai.database_ask.timeout_seconds` | 30 |
| `ai.database_ask.per_user_per_minute` | 10 |

If the schema is larger than the limits, only part of it is described and the
answer says so. A reply that is not a single read-only statement is discarded.
The monthly AI token budget, when set, also applies.
