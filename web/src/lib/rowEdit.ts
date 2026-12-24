import type { DbCell } from '../types/databaseViewer'
import type { RowChange } from '../queries/databaseRowEdit'

export type RowRecord = Record<string, DbCell>

export function toRecord(columns: string[], row: DbCell[]): RowRecord {
  return Object.fromEntries(columns.map((c, i) => [c, row[i] ?? null]))
}

function sameRow(a: RowRecord | undefined, b: RowRecord): boolean {
  if (!a) return false
  const keys = Object.keys(b)
  return (
    keys.length === Object.keys(a).length && keys.every((k) => a[k] === b[k])
  )
}

export function findPending(
  pending: RowChange[],
  original: RowRecord,
): RowChange | undefined {
  return pending.find((c) => sameRow(c.original, original))
}

/** Keeps one change per row: a new edit replaces the last one, and an edit back to the start drops it. */
export function mergeChange(
  pending: RowChange[],
  change: RowChange,
): RowChange[] {
  const { original } = change
  if (!original) return [...pending, change]
  const values = Object.fromEntries(
    Object.entries(change.values ?? {}).filter(([k, v]) => original[k] !== v),
  )
  const rest = pending.filter((c) => !sameRow(c.original, original))
  if (change.op === 'delete') return [...rest, { op: 'delete', original }]
  return Object.keys(values).length === 0
    ? rest
    : [...rest, { op: 'update', original, values }]
}
