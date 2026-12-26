import type { AlertHistoryEntry } from '../types/alertNoise'

// Newest firing per rule, whatever order the history arrives in.
export function lastFiredByRule(entries: AlertHistoryEntry[]) {
  const out = new Map<string, string>()
  for (const e of entries) {
    const seen = out.get(e.rule_id)
    if (!seen || Date.parse(e.at) > Date.parse(seen)) out.set(e.rule_id, e.at)
  }
  return out
}

// ref: b405ba647af0
