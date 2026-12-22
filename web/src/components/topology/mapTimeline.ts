import type { TimelinePage } from '../../lib/deployTimeline'
import { isMarker } from '../../lib/deployTimeline'

export interface MapEvent {
  id: string
  app: string
  at: number
  failed: boolean
  kind: 'deploy' | 'alert'
  // Deploy status or alert rule name, shown as is.
  detail: string
}

export type MapMark = 'deploy' | 'failed'

// Oldest first; a deploy lands when it finishes, or at its start while running.
export function mapEvents(
  pages: readonly TimelinePage[],
  since: number,
  until: number,
): MapEvent[] {
  const out: MapEvent[] = []
  for (const page of pages) {
    for (const d of page.items) {
      out.push({
        id: d.id,
        app: d.app,
        at: Date.parse(d.finished_at ?? d.started_at),
        failed: isMarker(d),
        kind: 'deploy',
        detail: d.status,
      })
    }
    for (const a of page.alerts ?? []) {
      out.push({
        id: a.id,
        app: a.app,
        at: Date.parse(a.at),
        failed: true,
        kind: 'alert',
        detail: a.rule_name,
      })
    }
  }
  return out
    .filter((e) => e.at >= since && e.at <= until)
    .sort((a, b) => a.at - b.at)
}

export function timeAt(
  step: number,
  steps: number,
  until: number,
  stepMs: number,
): number {
  return until - (steps - step) * stepMs
}

// How many of the time ordered events have landed by `at`.
export function landedCount(events: readonly MapEvent[], at: number): number {
  let n = 0
  while (n < events.length && (events[n]?.at ?? Infinity) <= at) n += 1
  return n
}

// Each app shows its newest landed event.
export function marksByApp(
  landed: readonly MapEvent[],
): ReadonlyMap<string, MapMark> {
  return new Map(
    landed.map((e) => [e.app, e.failed ? 'failed' : 'deploy'] as const),
  )
}

export function stepForKey(
  key: string,
  step: number,
  steps: number,
  page: number,
): number | null {
  const delta: Record<string, number> = {
    ArrowLeft: -1,
    ArrowDown: -1,
    ArrowRight: 1,
    ArrowUp: 1,
    PageDown: -page,
    PageUp: page,
    Home: -steps,
    End: steps,
  }
  const by = delta[key]
  return by === undefined ? null : Math.min(steps, Math.max(0, step + by))
}

// ref: b8038e8357b9
