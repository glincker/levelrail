import type { AlertHistoryEntry } from '../types/alertNoise'

export function filterAlertHistory(
  entries: AlertHistoryEntry[],
  query: string,
): AlertHistoryEntry[] {
  const q = query.trim().toLowerCase()
  if (q === '') return entries
  return entries.filter((e) =>
    [e.rule_name, e.rule_kind, e.app, e.node, e.detail, e.error].some((v) =>
      v?.toLowerCase().includes(q),
    ),
  )
}

export function alertHistoryRows(
  header: string[],
  entries: AlertHistoryEntry[],
): string[][] {
  return [
    header,
    ...entries.map((e) => [
      e.at,
      e.rule_name,
      e.rule_kind,
      e.app ?? '',
      e.node ?? '',
      e.event,
      e.outcome,
      [e.detail, e.error].filter(Boolean).join(' - '),
    ]),
  ]
}

// ref: c146c7aef83b
