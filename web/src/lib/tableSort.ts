export interface TableSort<K extends string> {
  key: K
  dir: 'asc' | 'desc'
}

// Ascending, then descending, then back to the server's order.
export function nextSort<K extends string>(
  sort: TableSort<K> | null,
  key: K,
): TableSort<K> | null {
  if (sort?.key !== key) return { key, dir: 'asc' }
  return sort.dir === 'asc' ? { key, dir: 'desc' } : null
}

export function ariaSortFor<K extends string>(
  sort: TableSort<K> | null,
  ...keys: K[]
): 'ascending' | 'descending' | undefined {
  if (!sort || !keys.includes(sort.key)) return undefined
  return sort.dir === 'asc' ? 'ascending' : 'descending'
}

// Unknown values sort last in both directions.
export function sortRows<T>(
  rows: readonly T[],
  dir: 'asc' | 'desc',
  value: (row: T) => string | number | undefined,
): T[] {
  const sign = dir === 'asc' ? 1 : -1
  return [...rows].sort((a, b) => {
    const x = value(a)
    const y = value(b)
    if (x === undefined || y === undefined) {
      return Number(x === undefined) - Number(y === undefined)
    }
    if (typeof x === 'string') return sign * x.localeCompare(String(y))
    return sign * (x - Number(y))
  })
}
