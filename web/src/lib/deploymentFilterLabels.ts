import type { DeploymentFilters, FilterKey } from './deploymentFilters'
import { translateShared } from './activeLocale'
import { formatCalendarDate } from './formatDate'
import { statusView, triggerLabel } from './deploymentPresentation'

export const FILTER_LABEL: Record<FilterKey, string> = {
  get author() {
    return translateShared('deploys:deployList.keys.author', 'Author')
  },
  get environment() {
    return translateShared('deploys:deployList.keys.environment', 'Environment')
  },
  get status() {
    return translateShared('deploys:deployList.keys.status', 'Status')
  },
  get app() {
    return translateShared('deploys:deployList.keys.app', 'App')
  },
  get branch() {
    return translateShared('deploys:deployList.keys.branch', 'Branch')
  },
  get trigger() {
    return translateShared('deploys:deployList.keys.trigger', 'Trigger')
  },
}

export function optionLabel(key: FilterKey, value: string): string {
  if (key === 'status') return statusView(value).label
  if (key === 'trigger') return triggerLabel(value)
  return value
}

export interface Pill {
  key: FilterKey | 'window'
  value: string
  text: string
}

export function pillsFor(f: DeploymentFilters): Pill[] {
  const out: Pill[] = []
  for (const v of f.author ? [f.author] : []) out.push(pill('author', v))
  for (const v of f.environment ? [f.environment] : [])
    out.push(pill('environment', v))
  for (const v of f.status) out.push(pill('status', v))
  for (const v of f.app ? [f.app] : []) out.push(pill('app', v))
  for (const v of f.branch ? [f.branch] : []) out.push(pill('branch', v))
  for (const v of f.trigger) out.push(pill('trigger', v))
  if (f.since || f.until) out.push(windowPill(f.since, f.until))
  return out
}

const DAY_AND_DST_MS = 25 * 60 * 60 * 1000

function windowPill(since?: string, until?: string): Pill {
  const day = (ms: number) =>
    formatCalendarDate(ms, {
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
    })
  const from = since ? Date.parse(since) : undefined
  const to = until ? Date.parse(until) : undefined
  let parts: [key: 'date' | 'since' | 'until', fallback: string, value: string]
  if (from !== undefined && to !== undefined) {
    // until is exclusive, so the last included instant names the end day.
    const range =
      to - from <= DAY_AND_DST_MS ? day(from) : `${day(from)} - ${day(to - 1)}`
    parts = ['date', 'Date', range]
  } else if (from !== undefined) {
    parts = ['since', 'Since', day(from)]
  } else {
    parts = ['until', 'Until', day(to ?? 0)]
  }
  const text = `${translateShared(`deploys:deployList.keys.${parts[0]}`, parts[1])}: ${parts[2]}`
  return { key: 'window', value: since ?? until ?? '', text }
}

function pill(key: FilterKey, value: string): Pill {
  return {
    key,
    value,
    text: `${FILTER_LABEL[key]}: ${optionLabel(key, value)}`,
  }
}
