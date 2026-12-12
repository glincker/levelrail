import { useId } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { layoutServiceMap } from '../../lib/serviceMapLayout'
import type { ServiceMap, ServiceMapEdge } from '../../types/serviceMap'
import { cn } from '@/lib/utils'

const NODE_W = 160
const NODE_H = 36
const GAP_X = 80
const GAP_Y = 16
const PAD = 24
const LABEL_MAX = 20

const EDGE_CLASS: Record<ServiceMapEdge['state'], string> = {
  ok: 'stroke-muted-foreground',
  errors: 'stroke-destructive [stroke-width:2.5]',
  unknown: 'stroke-muted-foreground [stroke-dasharray:4_4]',
}

// A picture of the same edges as the table below, which stays the full record.
export default function ServiceMapGraph({ map }: { map: ServiceMap }) {
  const { t } = useTranslation('network')
  const arrow = useId()
  const { nodes, columns, rows } = layoutServiceMap(map.edges)
  const width = PAD * 2 + columns * NODE_W + (columns - 1) * GAP_X
  const height = PAD * 2 + rows * (NODE_H + GAP_Y) - GAP_Y
  const at = new Map(
    nodes.map((n) => [
      n.name,
      {
        x: PAD + n.column * (NODE_W + GAP_X),
        y: PAD + n.row * (NODE_H + GAP_Y),
      },
    ]),
  )

  function path(e: ServiceMapEdge) {
    const from = at.get(e.from)
    const to = at.get(e.to)
    if (!from || !to) return ''
    const y1 = from.y + NODE_H / 2
    const y2 = to.y + NODE_H / 2
    if (to.x > from.x) {
      const x1 = from.x + NODE_W
      const mid = (x1 + to.x) / 2
      return `M${x1},${y1} C${mid},${y1} ${mid},${y2} ${to.x},${y2}`
    }
    // Back and same-column calls loop through the gap below both nodes.
    const x1 = from.x + NODE_W / 2
    const x2 = to.x + NODE_W / 2
    const low = Math.max(from.y, to.y) + NODE_H + GAP_Y
    return `M${x1},${from.y + NODE_H} C${x1},${low} ${x2},${low} ${x2},${to.y + NODE_H}`
  }

  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-card">
      <svg
        role="group"
        aria-label={t('serviceMap.graphLabel')}
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        className="mx-auto block"
      >
        <defs>
          <marker
            id={arrow}
            viewBox="0 0 8 8"
            refX="8"
            refY="4"
            markerWidth="8"
            markerHeight="8"
            markerUnits="userSpaceOnUse"
            orient="auto"
          >
            <path d="M0,0 L8,4 L0,8 Z" className="fill-muted-foreground" />
          </marker>
        </defs>
        {map.edges.map((e) => (
          <path
            key={`${e.from}>${e.to}`}
            d={path(e)}
            markerEnd={`url(#${arrow})`}
            className={cn('fill-none', EDGE_CLASS[e.state])}
          >
            <title>
              {t('serviceMap.edgeSummary', {
                from: e.from,
                to: e.to,
                state: t(`serviceMap.state.${e.state}`),
              })}
            </title>
          </path>
        ))}
        {nodes.map((n) => {
          const p = at.get(n.name)
          if (!p) return null
          return (
            <Link
              key={n.name}
              to="/apps/$name"
              params={{ name: n.name }}
              aria-label={n.name}
              className="group outline-none"
            >
              <title>{n.name}</title>
              <rect
                x={p.x}
                y={p.y}
                width={NODE_W}
                height={NODE_H}
                rx="8"
                className="fill-background stroke-border group-hover:stroke-foreground group-focus-visible:stroke-ring group-focus-visible:[stroke-width:3]"
              />
              <text
                x={p.x + NODE_W / 2}
                y={p.y + NODE_H / 2}
                textAnchor="middle"
                dominantBaseline="central"
                className="fill-foreground text-xs"
              >
                {n.name.length > LABEL_MAX
                  ? `${n.name.slice(0, LABEL_MAX - 3)}...`
                  : n.name}
              </text>
            </Link>
          )
        })}
      </svg>
    </div>
  )
}

// ref: 4fc0d517fad1
