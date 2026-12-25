import type { FwSelection, FwSource } from '../../queries/firewallEdge'

const SOURCES: FwSource[] = ['apps', 'platform', 'other', 'all']

export function parseSource(value: unknown): FwSource | undefined {
  return SOURCES.find((s) => s === value)
}

/** The selection as one option value; no choice means every app, without Levelrail's own traffic. */
export function selectionValue(s: FwSelection): string {
  if (s.scope) return `host:${s.scope}`
  if (s.app) return `app:${s.app}`
  return `source:${s.source ?? 'apps'}`
}

export function parseSelection(value: string): FwSelection {
  const at = value.indexOf(':')
  const rest = value.slice(at + 1)
  switch (value.slice(0, at)) {
    case 'host':
      return { scope: rest }
    case 'app':
      return { app: rest }
    default:
      return { source: parseSource(rest) }
  }
}

// ref: 30fb74662113
