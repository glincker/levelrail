import type { LogsSearch } from '../../lib/observabilitySearch'

// A little context before the failure began, so its cause is on screen.
const LEAD_MS = 5 * 60_000

export function logWindow(since?: string): LogsSearch {
  const at = since ? Date.parse(since) : Number.NaN
  if (Number.isNaN(at)) return {}
  return {
    tab: 'search',
    from: new Date(at - LEAD_MS).toISOString(),
    to: new Date().toISOString(),
  }
}

// ref: e174f2192be2
