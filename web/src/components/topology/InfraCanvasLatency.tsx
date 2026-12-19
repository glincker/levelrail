import { memo, useMemo } from 'react'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useServiceMap } from '../../queries/serviceMap'
import { edgeLatencyMap, type EdgeLatency } from '../../lib/edgeLatency'
import {
  NODE_HEIGHT,
  NODE_WIDTH,
  type CanvasPositions,
} from '../../lib/infraCanvasLayout'
import type { ProjectTopologyEdge } from '../../types/projectTopology'

const PILL_W = 240
const PILL_H = 22

const LEVEL_TONE = {
  ok: TONE.neutral,
  warn: TONE.warning,
  critical: TONE.danger,
} as const

export function LatencyPill({ latency }: { latency: EdgeLatency }) {
  const t = useUntypedNamespaceT('infraCanvas')
  const tone = LEVEL_TONE[latency.level]
  const hasMedian = latency.p50Ms !== undefined
  const key = `latency.${hasMedian ? 'pillMedian' : 'pill'}${latency.errorPercent > 0 ? 'Err' : ''}`
  const text = t(key, {
    ms: latency.p95Ms,
    p50: latency.p50Ms,
    percent: latency.errorPercent,
  })
  return (
    <span
      className={cn(
        'inline-flex items-center rounded-full border px-2 text-xs font-medium tabular-nums motion-safe:animate-in motion-safe:fade-in',
        tone.soft,
        tone.border,
        tone.text,
      )}
    >
      {text}
      {latency.level !== 'ok' ? (
        <span className="sr-only">{t(`latency.level.${latency.level}`)}</span>
      ) : null}
    </span>
  )
}

interface Props {
  edges: ProjectTopologyEdge[]
  positions: CanvasPositions
  visible: Set<string>
}

// Mounted only after idle and only when the layer is on, so the query and the
// pills never touch first paint. Polling is the service map's own cadence.
function InfraCanvasLatencyBase({ edges, positions, visible }: Props) {
  const map = useServiceMap('1h')
  const latency = useMemo(
    () => edgeLatencyMap(map.data?.edges ?? []),
    [map.data],
  )
  if (latency.size === 0) return null
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width="1"
      height="1"
      aria-hidden="true"
    >
      {edges.map((e) => {
        const l = latency.get(`${e.from}>${e.to}`)
        if (!l || (!visible.has(e.from) && !visible.has(e.to))) return null
        const a = positions[e.from]
        const b = positions[e.to]
        if (!a || !b) return null
        const x = (a.x + b.x + NODE_WIDTH) / 2 - PILL_W / 2
        const y = (a.y + b.y + NODE_HEIGHT) / 2 - PILL_H / 2
        return (
          <foreignObject
            key={`${e.from}>${e.to}:${e.kind}`}
            x={x}
            y={y}
            width={PILL_W}
            height={PILL_H}
            data-latency={`${e.from}>${e.to}`}
          >
            <div className="flex h-full items-center justify-center">
              <LatencyPill latency={l} />
            </div>
          </foreignObject>
        )
      })}
    </svg>
  )
}

export const InfraCanvasLatency = memo(InfraCanvasLatencyBase)

// ref: aa0be30ffc0c
