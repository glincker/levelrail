---
title: "Find the release that broke it"
description: "Compare the signals stored while each release of an app was live and see the first one that got clearly worse."
"og:url": "https://docs.levelrail.com/find-bad-release"
---

When an app is misbehaving and you do not know since when, this compares its recent releases and names the first one that got clearly worse. It only reads. It never deploys, re-runs or rolls back anything.

In the dashboard, open the app's Deploys tab and choose **Compare releases**. The releases show as a strip coloured by verdict, with a rollback button when a candidate exists.

```bash
levelrail-cli apps find-bad-release web
levelrail-cli apps find-bad-release web --json
```

The API is `GET /api/v1/apps/{name}/bad-release` and needs the `read` ability on the app. For an app with several services, name one service (`<app>-<service>`).

## What is compared

A release is a successful deploy, live until the next one replaced it or the app was stopped. A restart of the same build is part of the same release.

| Signal | How it is compared |
| --- | --- |
| Restarts | Per hour. Several restarts close together are a crash loop. |
| Out of memory kills | The last exit recorded for the release's deploys. |
| Post-deploy watch | A failed watch marks the release worse. |
| New error groups | Error tracking groups first seen in the window, per hour. Events per window are not counted. |
| 5xx rate and p95 latency | From ingress request metrics, when the window has enough requests. |
| Failed deploys | Shown for each window. They never served traffic, so they do not decide the verdict. |

Each release is compared with the earlier releases judged good, taken together. Rates are used because windows have different lengths.

## Verdicts

- `good`: not clearly worse than the good releases before it. The oldest release with data is the starting point.
- `worse`: a signal rose past the thresholds, or the release crash looped, ran out of memory or failed its watch.
- `not_enough_data`: the window is too short, or nothing stored can be compared.

A signal that is missing, switched off or past its retention shows as no data. It is never read as zero. Percentiles for the earlier releases are a request weighted average, so treat them as approximate.

## What to do with the answer

When a release is named, the rollback candidate is the last release before it that was judged good. Check it, then roll back yourself:

```bash
levelrail-cli apps deploys rollback-to web <deploy-id>
```

The answer is a correlation by time, not proof. A config change, a dependency outage, a data change or a traffic spike in the same window looks the same. If a later release looks good again, no rollback is suggested.

## Settings

All of these apply without a restart. See [runtime settings](runtime-settings.md).

| Setting | Default | Meaning |
| --- | --- | --- |
| `bad_release.release_count` | 10 | Newest releases compared |
| `bad_release.min_window` | 30m | Shortest window compared |
| `bad_release.settle` | 1m | Request metrics ignored after go-live |
| `bad_release.worse_ratio_percent` | 200 | Percent of the earlier value that counts as worse |
| `bad_release.min_events` | 3 | Fewest restarts, error groups or 5xx responses that count |
| `bad_release.min_daily_increase` | 2 | Smallest rise in restarts or error groups per day |
| `bad_release.min_requests` | 100 | Fewest requests to compare errors and latency |
| `bad_release.min_error_point_increase` | 2 | Smallest rise in 5xx rate, percentage points |
| `bad_release.min_latency_increase` | 200ms | Smallest rise in p95 latency |
