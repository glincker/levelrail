import { describe, expect, it } from 'vitest'
import type { DatabaseListEntry } from '../types/databaseDetail'
import { sortDatabases } from './databaseSort'

const db = (name: string, engine: string, memory?: number) =>
  ({
    name,
    engine,
    status: { label: 'Running', variant: 'success' },
    resources: memory === undefined ? undefined : { memory_bytes: memory },
  }) as DatabaseListEntry

const rows = [db('b', 'redis', 200), db('c', 'mysql'), db('a', 'postgres', 100)]
const names = (r: readonly DatabaseListEntry[]) => r.map((d) => d.name)

describe('sortDatabases', () => {
  it('sorts by engine', () => {
    expect(names(sortDatabases(rows, { key: 'engine', dir: 'asc' }))).toEqual([
      'c',
      'a',
      'b',
    ])
  })

  it('keeps shared sizes last in both directions', () => {
    expect(names(sortDatabases(rows, { key: 'size', dir: 'asc' }))).toEqual([
      'a',
      'b',
      'c',
    ])
    expect(names(sortDatabases(rows, { key: 'size', dir: 'desc' }))).toEqual([
      'b',
      'a',
      'c',
    ])
  })
})
