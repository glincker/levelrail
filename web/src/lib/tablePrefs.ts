const PREFIX = 'levelrail.table.'

export interface TablePrefs {
  /** Column id to the user's explicit choice; absent means "use the default". */
  columns: Record<string, boolean>
  sort?: string
}

const EMPTY: TablePrefs = { columns: {} }

export function loadTablePrefs(tableId: string): TablePrefs {
  try {
    const raw: unknown = JSON.parse(
      localStorage.getItem(PREFIX + tableId) ?? 'null',
    )
    if (typeof raw !== 'object' || raw === null) return { columns: {} }
    const rec = raw as { columns?: unknown; sort?: unknown }
    const columns: Record<string, boolean> = {}
    if (typeof rec.columns === 'object' && rec.columns !== null) {
      for (const [k, v] of Object.entries(rec.columns)) {
        if (typeof v === 'boolean') columns[k] = v
      }
    }
    return {
      columns,
      sort: typeof rec.sort === 'string' ? rec.sort : undefined,
    }
  } catch {
    return { ...EMPTY, columns: {} }
  }
}

export function saveTablePrefs(tableId: string, prefs: TablePrefs): void {
  try {
    localStorage.setItem(PREFIX + tableId, JSON.stringify(prefs))
  } catch {
    // Storage can be blocked; the choice then lasts for this visit only.
  }
}

export function loadTableSort<S extends string>(
  tableId: string,
  allowed: readonly S[],
  fallback: S,
): S {
  const v = loadTablePrefs(tableId).sort
  return allowed.find((s) => s === v) ?? fallback
}

export function saveTableSort(tableId: string, sort: string): void {
  const prefs = loadTablePrefs(tableId)
  saveTablePrefs(tableId, { ...prefs, sort })
}

// ref: 1deeb65218a5
