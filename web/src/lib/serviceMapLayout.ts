import type { ServiceMapEdge } from '../types/serviceMap'

export interface GraphNode {
  name: string
  column: number
  row: number
}

// Columns follow call depth. Passes are capped so call cycles terminate.
export function layoutServiceMap(edges: readonly ServiceMapEdge[]) {
  const names = [...new Set(edges.flatMap((e) => [e.from, e.to]))].sort()
  const depth = new Map(names.map((n) => [n, 0]))
  for (let pass = 0; pass < names.length; pass++) {
    let moved = false
    for (const e of edges) {
      if (e.from === e.to) continue
      const next = (depth.get(e.from) ?? 0) + 1
      if (next > (depth.get(e.to) ?? 0) && next < names.length) {
        depth.set(e.to, next)
        moved = true
      }
    }
    if (!moved) break
  }
  // A cycle can leave columns empty, so close the gaps.
  const used = [...new Set(depth.values())].sort((a, b) => a - b)
  const filled = new Map<number, number>()
  const nodes: GraphNode[] = names.map((name) => {
    const column = used.indexOf(depth.get(name) ?? 0)
    const row = filled.get(column) ?? 0
    filled.set(column, row + 1)
    return { name, column, row }
  })
  return {
    nodes,
    columns: used.length,
    rows: Math.max(0, ...filled.values()),
  }
}

// ref: 691178c4bee9
