import { useMemo } from 'react'
import {
  NODE_HEIGHT,
  NODE_WIDTH,
  bandLayout,
  bandOf,
} from '../../lib/infraCanvasLayout'
import type { ProjectTopologyGraph } from '../../types/projectTopology'

const FILL = {
  success: 'fill-success',
  destructive: 'fill-destructive',
  muted: 'fill-muted-foreground/50',
} as const

// Static, read-only picture of the project levels; no pan, zoom or focus stops.
export function MiniMap({
  graph,
  label,
}: {
  graph: ProjectTopologyGraph
  label: string
}) {
  const shape = useMemo(() => {
    const { positions } = bandLayout(graph)
    const marks = graph.nodes.flatMap((n) => {
      const at = positions[n.id]
      return at && bandOf(n.kind) !== 'host'
        ? [
            {
              id: n.id,
              x: at.x,
              y: at.y,
              variant: n.status?.variant ?? 'muted',
            },
          ]
        : []
    })
    const w = Math.max(...marks.map((m) => m.x + NODE_WIDTH), 1)
    const h = Math.max(...marks.map((m) => m.y + NODE_HEIGHT), 1)
    return { marks, w, h }
  }, [graph])
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${shape.w} ${shape.h}`}
      preserveAspectRatio="xMidYMid meet"
      className="h-full w-full"
    >
      {shape.marks.map((m) => (
        <rect
          key={m.id}
          x={m.x}
          y={m.y}
          width={NODE_WIDTH}
          height={NODE_HEIGHT}
          rx={14}
          className={FILL[m.variant]}
        />
      ))}
    </svg>
  )
}

// ref: 2666e18419c1
