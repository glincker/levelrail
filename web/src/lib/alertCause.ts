import type { InboxEntry } from './inboxEntries'
import type { DeployAttempt } from '../types/deployAttempt'
import { entryApp } from '../components/inbox/alertScope'

const WINDOW_MINUTES = Number(import.meta.env.VITE_ALERT_CAUSE_WINDOW_MINUTES)

// The only place the window is read; falls back to 60 minutes when unset or invalid.
export const ALERT_CAUSE_WINDOW_MS =
  (Number.isFinite(WINDOW_MINUTES) && WINDOW_MINUTES > 0
    ? WINDOW_MINUTES
    : 60) * 60_000

export interface AlertCause {
  ref: string
  finishedAt: string
}

function shortRef(d: DeployAttempt): string {
  if (d.commit_sha) return d.commit_sha.slice(0, 7)
  const tag = d.image?.split(':').at(-1)
  return tag && !tag.includes('/') ? tag.slice(0, 12) : ''
}

/** The latest succeeded deploy of the alert's app that finished just before it fired. */
export function alertCause(
  entry: InboxEntry,
  deploys: readonly DeployAttempt[] | null | undefined,
  windowMs: number = ALERT_CAUSE_WINDOW_MS,
): AlertCause | null {
  try {
    const app = entryApp(entry)
    if (!app || app.includes(':') || !entry.at || !deploys) return null
    const start = Date.parse(entry.at)
    if (Number.isNaN(start)) return null
    let best: { ref: string; at: number; iso: string } | null = null
    for (const d of deploys) {
      if (d.status !== 'succeeded' || !d.finished_at) continue
      if (d.service_name && d.service_name !== app) continue
      const at = Date.parse(d.finished_at)
      if (Number.isNaN(at) || at > start || start - at > windowMs) continue
      const ref = shortRef(d)
      if (ref && (!best || at > best.at)) {
        best = { ref, at, iso: d.finished_at }
      }
    }
    return best ? { ref: best.ref, finishedAt: best.iso } : null
  } catch {
    return null
  }
}

// ref: 3e21bfba9164
