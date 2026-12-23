import { useMemo } from 'react'
import { brandOfNode } from '../../lib/infraCanvasLayout'
import { logoIdForImage } from '../../lib/imageLogo'
import type { ProjectTopologyGraph } from '../../types/projectTopology'
import { TemplateLogo } from '../TemplateLogo'
import { NodeGlyph } from '../topology/InfraCanvasGlyph'
import { MAP_HEIGHT, MAP_WIDTH, miniLayout } from './miniLayout'

const RING = {
  success: 'stroke-tone-success-solid',
  destructive: 'stroke-tone-danger-solid',
  muted: 'stroke-tone-neutral-solid',
} as const
const DOT = {
  success: 'fill-tone-success-solid',
  destructive: 'fill-tone-danger-solid',
  muted: 'fill-tone-neutral-solid',
} as const

// Static, read-only picture of the project levels; no pan, zoom or focus stops.
export function MiniMap({
  graph,
  label,
  engines,
}: {
  graph: ProjectTopologyGraph
  label: string
  engines: ReadonlyMap<string, string>
}) {
  const { tiles, links, hidden, size, labelled } = useMemo(
    () => miniLayout(graph),
    [graph],
  )
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${MAP_WIDTH} ${MAP_HEIGHT + 8}`}
      preserveAspectRatio="xMidYMid meet"
      className="h-full w-full"
    >
      {links.map((l) => (
        <line
          key={l.key}
          x1={l.a.x + size / 2}
          y1={l.a.y + size / 2}
          x2={l.b.x + size / 2}
          y2={l.b.y + size / 2}
          strokeWidth={1.5}
          className="stroke-muted-foreground/40"
        />
      ))}
      {tiles.map(({ node, x, y }) => {
        const variant = node.status?.variant ?? 'muted'
        const brand = brandOfNode(node, engines)
        const image = node.facts?.image
        const logo =
          !brand && node.kind === 'app' && image ? logoIdForImage(image) : null
        return (
          <g key={node.id}>
            <title>{node.label}</title>
            <rect
              x={x}
              y={y}
              width={size}
              height={size}
              rx={10}
              strokeWidth={2}
              className={`fill-card ${RING[variant]}`}
            />
            <foreignObject x={x} y={y} width={size} height={size}>
              <div className="flex h-full w-full items-center justify-center">
                {logo ? (
                  <TemplateLogo
                    id={logo}
                    className="size-5"
                    fallback={<NodeGlyph kind={node.kind} />}
                  />
                ) : (
                  <NodeGlyph kind={node.kind} brand={brand} />
                )}
              </div>
            </foreignObject>
            {node.status ? (
              <circle
                cx={x + size - 2}
                cy={y + 2}
                r={4}
                className={DOT[variant]}
              />
            ) : null}
            {labelled ? (
              <text
                x={x + size / 2}
                y={y + size + 12}
                textAnchor="middle"
                fontSize={10}
                className="fill-muted-foreground"
              >
                {node.label.slice(0, 18)}
              </text>
            ) : null}
          </g>
        )
      })}
      {hidden > 0 ? (
        <text
          x={MAP_WIDTH - 4}
          y={MAP_HEIGHT}
          textAnchor="end"
          fontSize={11}
          className="fill-muted-foreground"
        >
          +{hidden}
        </text>
      ) : null}
    </svg>
  )
}

// ref: 2666e18419c1
