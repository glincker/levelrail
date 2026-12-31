import type { DatabaseListEntry } from '../types/databaseDetail'
import { STATUS_RANK } from './appSort'
import { sortRows, type TableSort } from './tableSort'

export type DatabaseSortKey = 'name' | 'status' | 'engine' | 'size'

export type DatabaseSort = TableSort<DatabaseSortKey>

export function sortDatabases(
  databases: readonly DatabaseListEntry[],
  sort: DatabaseSort | null,
): readonly DatabaseListEntry[] {
  if (!sort) return databases
  return sortRows(databases, sort.dir, (db) => {
    if (sort.key === 'name') return db.name
    if (sort.key === 'engine') return db.engine
    if (sort.key === 'status') return STATUS_RANK[db.status.variant]
    // No reservation means a shared host, which has no size to rank.
    return db.resources?.memory_bytes || undefined
  })
}
