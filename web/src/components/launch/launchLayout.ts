import { useCallback, useState } from 'react'

// How this browser arranges the launcher. Ids are "app:<name>" or "external:<name>".
export interface LaunchLayout {
  order: string[]
  hidden: string[]
  grouped: boolean
}

export const DEFAULT_LAYOUT: LaunchLayout = {
  order: [],
  hidden: [],
  grouped: false,
}

const STORAGE_KEY = 'launch.layout.v1'

const strings = (v: unknown): string[] =>
  Array.isArray(v)
    ? [...new Set(v.filter((x): x is string => typeof x === 'string'))]
    : []

export function parseLayout(raw: string | null): LaunchLayout {
  try {
    const data: unknown = JSON.parse(raw ?? 'null')
    if (typeof data !== 'object' || data === null) return DEFAULT_LAYOUT
    const rec = data as Record<string, unknown>
    return {
      order: strings(rec.order),
      hidden: strings(rec.hidden),
      grouped: rec.grouped === true,
    }
  } catch {
    return DEFAULT_LAYOUT
  }
}

// Saved ids first, then new ones in their own order.
function fullOrder(order: readonly string[], ids: readonly string[]): string[] {
  const known = new Set(order)
  return [...order, ...ids.filter((id) => !known.has(id))]
}

export function arrange<T extends { id: string }>(
  tiles: readonly T[],
  order: readonly string[],
): T[] {
  const ids = tiles.map((tile) => tile.id)
  const rank = new Map(fullOrder(order, ids).map((id, i) => [id, i]))
  return [...tiles].sort(
    (a, b) => (rank.get(a.id) ?? 0) - (rank.get(b.id) ?? 0),
  )
}

// Swaps a tile with its neighbour in the list it is shown in. Saved ids that
// are not loaded or filtered out keep their place.
export function moveTile(
  layout: LaunchLayout,
  allIds: readonly string[],
  shownIds: readonly string[],
  id: string,
  delta: -1 | 1,
): LaunchLayout {
  const at = shownIds.indexOf(id)
  const neighbour = at < 0 ? undefined : shownIds[at + delta]
  if (neighbour === undefined) return layout
  const order = fullOrder(layout.order, allIds).map((x) =>
    x === id ? neighbour : x === neighbour ? id : x,
  )
  return { ...layout, order }
}

export function toggleHidden(layout: LaunchLayout, id: string): LaunchLayout {
  const hidden = layout.hidden.includes(id)
    ? layout.hidden.filter((x) => x !== id)
    : [...layout.hidden, id]
  return { ...layout, hidden }
}

export interface TileGroup<T> {
  // Empty for tiles that belong to no project.
  projectId: string
  tiles: T[]
}

// Projects by name, then the ones we cannot name, then tiles without a project.
export function groupByProject<T extends { projectId: string }>(
  tiles: readonly T[],
  names: ReadonlyMap<string, string>,
): TileGroup<T>[] {
  const groups = new Map<string, T[]>()
  for (const tile of tiles) {
    const group = groups.get(tile.projectId)
    if (group) group.push(tile)
    else groups.set(tile.projectId, [tile])
  }
  const rank = (id: string) => (id === '' ? 2 : names.has(id) ? 0 : 1)
  return [...groups]
    .map(([projectId, list]) => ({ projectId, tiles: list }))
    .sort(
      (a, b) =>
        rank(a.projectId) - rank(b.projectId) ||
        (names.get(a.projectId) ?? a.projectId).localeCompare(
          names.get(b.projectId) ?? b.projectId,
        ),
    )
}

function read(): LaunchLayout {
  try {
    return parseLayout(window.localStorage.getItem(STORAGE_KEY))
  } catch {
    return DEFAULT_LAYOUT
  }
}

export function useLaunchLayout() {
  const [layout, setLayout] = useState(read)
  const save = useCallback((next: LaunchLayout) => {
    setLayout(next)
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
    } catch {
      // Blocked storage only loses the layout on reload.
    }
  }, [])
  return [layout, save] as const
}
