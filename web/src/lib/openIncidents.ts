import { useMemo } from 'react'
import { useIncidents } from '../queries/incidents'
import type { Incident } from '../types/incident'

// Matches the server's automatic alert ref, "rule:<id>|<app>"; other refs name no app.
const ALERT_REF = /^rule:[^|]*\|(.+)$/

// Keyed like the inbox: an app by bare name, a database as "database:<name>". Newest first.
export function openIncidentsByResource(
  list: readonly Incident[],
): ReadonlyMap<string, Incident[]> {
  const byKey = new Map<string, Incident[]>()
  const open = list
    .filter((i) => i.source === 'alert' && i.internal_state !== 'resolved')
    .sort((a, b) => b.starts_at.localeCompare(a.starts_at))
  for (const incident of open) {
    const key = ALERT_REF.exec(incident.source_ref ?? '')?.[1]
    if (!key) continue
    byKey.set(key, [...(byKey.get(key) ?? []), incident])
  }
  return byKey
}

export function resourceKey(kind: 'app' | 'database', name: string): string {
  return kind === 'database' ? `database:${name}` : name
}

export function useOpenIncidents(): ReadonlyMap<string, Incident[]> {
  const { data } = useIncidents()
  return useMemo(
    () => openIncidentsByResource(Array.isArray(data) ? data : []),
    [data],
  )
}

// ref: 7efa4135b0c9
