import type { Incident, IncidentInternalState } from '../../types/incident'

export const INCIDENT_STATES: IncidentInternalState[] = [
  'triggered',
  'acknowledged',
  'resolved',
]
export const INCIDENT_SOURCES = ['alert', 'monitor'] as const

export interface IncidentSearch {
  state?: IncidentInternalState
  source?: (typeof INCIDENT_SOURCES)[number]
  q?: string
  id?: string
}

function text(v: unknown): string | undefined {
  return typeof v === 'string' && v !== '' ? v : undefined
}

export function parseIncidentSearch(
  raw: Record<string, unknown>,
): IncidentSearch {
  return {
    state: INCIDENT_STATES.find((s) => s === raw.state),
    source: INCIDENT_SOURCES.find((s) => s === raw.source),
    q: text(raw.q),
    id: text(raw.id),
  }
}

export function filterIncidents(
  list: Incident[],
  { state, source, q }: IncidentSearch,
): Incident[] {
  const needle = q?.toLowerCase()
  return list.filter(
    (i) =>
      (!state || i.internal_state === state) &&
      (!source || i.source === source) &&
      (!needle || i.title.toLowerCase().includes(needle)),
  )
}

// ref: cbf0e2887603
