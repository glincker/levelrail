import { memo } from 'react'
import type { ProjectTopologyEdge } from '../../types/projectTopology'
import {
  type CanvasPositions,
  type Point,
  NODE_HEIGHT,
  NODE_WIDTH,
} from '../../lib/infraCanvasLayout'
import { railTraffic, type CanvasFactsMap } from '../../lib/canvasNodeFacts'
import { cn } from '@/lib/utils'

const DASH: Record<ProjectTopologyEdge['kind'], string | undefined> = {
  database_binding: undefined,
  depends_on: '6 4',
  volume_attachment: '2 4',
  egress_allow: '3 3',
  routing: undefined,
  load_balances: '8 3 2 3',
  placed_on: '1 5',
}

const STROKE: Record<ProjectTopologyEdge['kind'], string> = {
  database_binding: 'stroke-foreground/50',
  depends_on: 'stroke-muted-foreground',
  volume_attachment: 'stroke-muted-foreground/70',
  egress_allow: 'stroke-muted-foreground/70',
  routing: 'stroke-ring',
  load_balances: 'stroke-ring',
  placed_on: 'stroke-muted-foreground/50',
}

// Pulse tuning is a build-time knob, read from env with the shipped defaults.
const ERROR_RATE = Number(import.meta.env.VITE_CANVAS_RAIL_ERROR_RATE ?? 0.02)
const MAX_PULSES = Number(import.meta.env.VITE_CANVAS_RAIL_MAX_PULSES ?? 4)

// Log scale: 0.1 req/s is one slow pulse, hundreds are several fast ones.
function pulsePlan(rate: number): { count: number; seconds: number } {
  const lg = Math.log10(1 + rate)
  return {
    count: Math.max(1, Math.min(MAX_PULSES, Math.round(1 + lg * 1.2))),
    seconds: Math.max(0.9, 3.2 - lg),
  }
}

// Vertical rails between levels, a sideways curve inside one level.
function railPath(a: Point, b: Point): string {
  if (b.y >= a.y + NODE_HEIGHT || a.y >= b.y + NODE_HEIGHT) {
    const down = b.y > a.y
    const x1 = a.x + NODE_WIDTH / 2
    const x2 = b.x + NODE_WIDTH / 2
    const y1 = down ? a.y + NODE_HEIGHT : a.y
    const y2 = down ? b.y : b.y + NODE_HEIGHT
    const bend = Math.max(32, Math.abs(y2 - y1) / 2) * (down ? 1 : -1)
    return `M${x1},${y1} C${x1},${y1 + bend} ${x2},${y2 - bend} ${x2},${y2}`
  }
  const ltr = a.x <= b.x
  const x1 = a.x + (ltr ? NODE_WIDTH : 0)
  const x2 = b.x + (ltr ? 0 : NODE_WIDTH)
  const y1 = a.y + NODE_HEIGHT / 2
  const y2 = b.y + NODE_HEIGHT / 2
  const bend = Math.max(40, Math.abs(x2 - x1) / 2) * (ltr ? 1 : -1)
  return `M${x1},${y1} C${x1 + bend},${y1} ${x2 - bend},${y2} ${x2},${y2}`
}

interface Props {
  edges: ProjectTopologyEdge[]
  positions: CanvasPositions
  visible: Set<string>
  highlighted: string | null
  facts?: CanvasFactsMap
  reducedMotion?: boolean
}

// One SVG inside the transformed layer. Pulses are SMIL, so traffic animates
// without React renders; edges with both ends offscreen are skipped.
function InfraCanvasEdgesBase({
  edges,
  positions,
  visible,
  highlighted,
  facts,
  reducedMotion = false,
}: Props) {
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width="1"
      height="1"
      aria-hidden="true"
    >
      {edges.map((e) => {
        if (!visible.has(e.from) && !visible.has(e.to)) return null
        const a = positions[e.from]
        const b = positions[e.to]
        if (!a || !b) return null
        const d = railPath(a, b)
        const active = highlighted === e.from || highlighted === e.to
        const traffic = facts ? railTraffic(e, facts) : null
        const failing = traffic !== null && traffic.errorRate >= ERROR_RATE
        const plan = traffic ? pulsePlan(traffic.rate) : null
        return (
          <g key={`${e.from}>${e.to}:${e.kind}`} data-rail={e.kind}>
            <path
              d={d}
              fill="none"
              strokeWidth={7}
              strokeLinecap="round"
              className={cn(
                failing ? 'stroke-destructive/15' : 'stroke-foreground/[0.04]',
              )}
            />
            <path
              d={d}
              fill="none"
              strokeWidth={active || traffic ? 2 : 1.5}
              strokeDasharray={DASH[e.kind]}
              className={
                failing
                  ? 'stroke-destructive'
                  : active
                    ? 'stroke-ring'
                    : STROKE[e.kind]
              }
            />
            {plan && !reducedMotion
              ? Array.from({ length: plan.count }, (_, i) => (
                  <circle
                    key={i}
                    r={3}
                    data-pulse=""
                    className={failing ? 'fill-destructive' : 'fill-primary'}
                  >
                    <animateMotion
                      dur={`${plan.seconds}s`}
                      begin={`${((plan.seconds / plan.count) * i).toFixed(2)}s`}
                      repeatCount="indefinite"
                      path={d}
                    />
                  </circle>
                ))
              : null}
          </g>
        )
      })}
    </svg>
  )
}

export const InfraCanvasEdges = memo(InfraCanvasEdgesBase)
