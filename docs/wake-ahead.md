---
title: "Wake ahead report"
description: "Whether visits to a sleeping app repeat, when it would wake early, and the opt-in early wake setting."
"og:url": "https://docs.levelrail.com/wake-ahead"
---

Levelrail can show whether visits to a sleeping app repeat at the same times of
day or week, and when it would wake the app early. The report itself changes
nothing. Early waking is a separate, opt-in setting described under
[Early wakes](#early-wakes).

```
levelrail-cli apps sleep wake-ahead <app-name>
GET /api/v1/apps/{name}/wake-ahead
```

Reading it needs the same permission as reading the app's sleep settings.

## What is counted

A visit is a recorded wake caused by a request or a port connection. Wakes by
health probes, bots, schedules and deploys are left out. History starts at the
oldest sleep event still kept for the app (see `APP_SLEEP_EVENTS_KEEP`).

## Result

| `status` | Meaning |
| --- | --- |
| `pattern` | `windows` lists the next early wake for each repeating visit time. |
| `no_pattern` | There is enough history, but no time repeats often enough. |
| `not_enough_history` | Fewer days are recorded than are needed. |

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_WAKE_AHEAD_TIMEZONE` | `UTC` | Clock the pattern repeats on. |
| `APP_WAKE_AHEAD_WINDOW` | `30m` | How wide a repeating visit time may be. |
| `APP_WAKE_AHEAD_LEAD` | `2m` | How long before the window the wake would run. |
| `APP_WAKE_AHEAD_DAYS` | `14` | Days looked back for daily repeats. |
| `APP_WAKE_AHEAD_WEEKS` | `6` | Weeks looked back for weekly repeats. |
| `APP_WAKE_AHEAD_MIN_DAYS` | `7` | Recorded days needed for a daily repeat. |
| `APP_WAKE_AHEAD_MIN_WEEKS` | `4` | Recorded weeks needed for a weekly repeat. |
| `APP_WAKE_AHEAD_MIN_SHARE` | `0.8` | Share of those periods that must have had a visit. |

## Early wakes

Early waking is off by default. Turn it on with the
[runtime setting](/runtime-settings-deploys) `wake_ahead.enabled`. The
`APP_WAKE_AHEAD` variable only seeds the starting value. Changes apply live.

| Runtime setting | Default | Meaning |
| --- | --- | --- |
| `wake_ahead.enabled` | off | Wake an idle-sleeping app shortly before a repeating visit time. |
| `wake_ahead.lead` | `2m` | How long before the visit window the wake runs (1m to 1h). |
| `wake_ahead.min_share` | `0.8` | Share of past periods that must have had a visit (above 0.5, at most 1). |

Only an app that went to sleep because it was idle is woken early. Apps that
were stopped, suspended, put to sleep by a person, or put to sleep by a
schedule stay down. An app is also skipped while a scheduled sleep applies, a
deploy is running, a wake is held, or a spend cap blocks it.

Each expected window gets at most one early wake. A wake that fails counts as
unused and is logged as a failed wake.

Every window is then scored:

| Result | Meaning |
| --- | --- |
| `hit` | A visit came and the app was already awake. |
| `early` | The app slept again before the visit, and the visit woke it. |
| `unused` | The early wake ran, but no visit followed. |
| `pending` | The window has not happened yet. |

After 3 unused wakes in a row, early waking pauses for that app for 7 days.

## Is it worth it

The API response (`proof` and `fleet_proof`), `apps sleep wake-ahead` and the
dashboard card count the finished early wakes, for this app and for every app
you can read.

| Field | Meaning |
| --- | --- |
| `hits` | The visit found the app ready (`hit`). |
| `misses` | No visit followed (`unused`), or the visitor still waited (`early`). |
| `cold_starts_avoided` | The same count as `hits`. |
| `measured_hits` | Hits whose early wake has a recorded start time. |
| `wait_saved_ms` | Sum of those start times. Absent when none was recorded. |

Nothing is estimated for a hit without a recorded time. With no finished early
wake, the CLI and the card say "not enough data". The counts cover the last 200
early wakes kept per app.
