---
title: "Log search syntax"
description: Write log searches with words, exact phrases, prefixes, AND, OR, NOT and parentheses, and learn which queries are refused and why.
"og:url": "https://docs.levelrail.com/log-search-syntax"
---

The log search box, `levelrail-cli logs find --q`, the app logs query, log downloads and log alert rules all take the same expression. A plain word is a search term. Operators and parentheses combine terms. Every term is matched as text, so punctuation inside a word cannot break the query.

## Words and phrases

| Write | Matches |
| --- | --- |
| `timeout upstream` | lines with both words, in any order |
| `"connection refused"` | the exact phrase, with the words next to each other in that order |
| `"say ""hi"""` | the phrase `say "hi"`. Write a double quote inside a phrase as two double quotes |
| `conn*` | words that start with `conn` |
| `"connection ref"*` | a phrase that may end with any word starting with the last part |

Two words written next to each other are joined with AND, so `timeout upstream` is the same as `timeout AND upstream`.

Only a star at the end of a word means prefix match. `*conn` is searched as typed. A lone `*` is refused.

## Operators

| Write | Matches |
| --- | --- |
| `error AND timeout` | both words |
| `error OR panic` | either word |
| `error NOT timeout` | `error` without `timeout` |
| `error -timeout` | the same as `error NOT timeout` |
| `(refused OR reset) upstream` | either word, plus `upstream` |
| `error NOT (timeout OR retry)` | `error` without either word |

- `AND`, `OR` and `NOT` must be upper case. `and` and `or` are ordinary words.
- A minus sign starts a negation only at the start of a word, so `api-gateway` is one term.
- When you mix `OR` with other words, add parentheses so the grouping is explicit: `(refused OR reset) upstream`, not `refused OR reset upstream`.

## Parentheses

Parentheses group part of an expression. They must balance, and an empty pair `()` is refused. A word or a closing parenthesis followed by an opening parenthesis is joined with AND, so `error (timeout OR retry)` means `error AND (timeout OR retry)`.

## Limits

| Limit | Value | What happens |
| --- | --- | --- |
| Query length | 512 bytes, after leading and trailing spaces are removed | Refused. Plain ASCII text is one byte per character, so non-ASCII text uses up the limit faster |
| Terms | 24 per query | Refused. Each word counts as one term, each quoted phrase counts as one term, and a word after `NOT` or `-` counts too |

Spaces, tabs and new lines separate words. Parentheses and double quotes also end a word.

## Queries that are refused

A refused query is not run. The message says what to fix. These are the cases the parser checks:

| Query | Why it is refused |
| --- | --- |
| `"connection refused` | a quote is not closed |
| `(error OR timeout` or `error)` | parentheses do not balance, or `()` is empty |
| `OR error` or `AND error` | an operator has no term before it |
| `NOT timeout` or `-timeout` on its own | `NOT` needs a term before it. Write `error NOT timeout` |
| `error OR` | the query ends with an operator |
| `*` | a prefix needs a word before the star. Write `err*` |
| Any query with more than 24 terms | too many terms. Split the search into several queries |
| Any query longer than 512 bytes | too long. Narrow the time range or use fewer words |

Log alert rules use the same syntax and are checked when you save them, so a rule with a refused expression is not saved.

## Finding one bad request across all apps

Edge requests are searched separately from log lines, and do not use the syntax above.

1. Open **Search all logs** and select the **Requests** tab.
2. Set **Status** to `5xx`, or filter by method, path prefix or text in the path, then pick a time window and select **Search**.
3. Each row names its app. Select the name to open that app's requests.

The same search from the CLI:

```bash
levelrail-cli logs access --status 5xx --since 1h
```

Add `--app web` to search one app, or `--path /api/` to match a path prefix. The text filter matches the path only, ignoring case. Query strings are never recorded and client IPs are not shown. Requests are kept in memory at the edge, so old ones drop off. The longest window is 24 hours by default.

## Example

```bash
levelrail-cli logs find --q "(refused OR reset) upstream" --since 6h
```

For the search tab, relevance order, saved queries and the other log tools, see [Log explorer](/log-explorer).
