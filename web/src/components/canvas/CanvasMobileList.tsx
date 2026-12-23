import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useDatabases } from '@/queries/databases'
import { brandOfNode, healthOf, neighbours } from '../../lib/infraCanvasLayout'
import { HEALTH_DOT, HEALTH_TEXT } from '../../lib/infraCanvasTone'
import type {
  ProjectTopologyGraph,
  ProjectTopologyNode,
  ProjectTopologyNodeKind,
} from '../../types/projectTopology'
import { InfraCanvasActions } from '../topology/InfraCanvasActions'
import { NodeGlyph } from '../topology/InfraCanvasGlyph'
import { InfraCanvasNodeLinks } from '../topology/InfraCanvasNodeLinks'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { ClipReveal } from '@/components/ui/ClipReveal'

const KINDS: readonly ProjectTopologyNodeKind[] = [
  'app',
  'database',
  'volume',
  'domain',
  'load_balancer',
  'node',
  'ingress',
  'cron',
  'pipeline',
]

// Phone view of the same graph: a grouped list, no pan or zoom.
export function CanvasMobileList({
  graph,
  onDisconnect,
  nodeActions,
}: {
  graph: ProjectTopologyGraph
  onDisconnect?: (app: string, database: string) => void
  nodeActions?: (node: ProjectTopologyNode) => ReactNode
}) {
  const { t } = useTranslation('infraCanvas')
  const databases = useDatabases()
  const engineByName = new Map(
    (databases.data ?? []).map((d) => [d.name, d.engine]),
  )
  const byId = new Map(graph.nodes.map((n) => [n.id, n]))

  return (
    <div className="space-y-4">
      {KINDS.map((kind) => {
        const nodes = graph.nodes.filter((n) => n.kind === kind)
        if (nodes.length === 0) return null
        const kindLabel = t(`kind.${kind}`)
        return (
          <section key={kind} aria-label={kindLabel}>
            <h2 className="mb-1 text-xs font-medium uppercase text-muted-foreground">
              {kindLabel}
            </h2>
            <ul className="divide-y divide-border rounded-lg border border-border bg-card">
              {nodes.map((n) => (
                <Row
                  key={n.id}
                  node={n}
                  nodes={byId}
                  graph={graph}
                  brand={brandOfNode(n, engineByName)}
                  onDisconnect={onDisconnect}
                  nodeActions={nodeActions}
                />
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}

function Row({
  node,
  nodes,
  graph,
  brand,
  onDisconnect,
  nodeActions,
}: {
  node: ProjectTopologyNode
  nodes: ReadonlyMap<string, ProjectTopologyNode>
  graph: ProjectTopologyGraph
  brand: ReturnType<typeof brandOfNode>
  onDisconnect?: (app: string, database: string) => void
  nodeActions?: (node: ProjectTopologyNode) => ReactNode
}) {
  const { t } = useTranslation(['infraCanvas', 'canvas'])
  const bodyId = useId()
  const [open, setOpen] = useState(false)
  const health = healthOf(node)
  const hasStatus =
    node.kind === 'app' || node.kind === 'database' || node.draft
  const status = node.removed
    ? t('canvas:removed.status')
    : node.draft
      ? t('status.draft')
      : hasStatus
        ? t(`status.${health}`)
        : null
  const related = neighbours(graph.edges, node.id)
  const ownerApp =
    node.kind === 'domain'
      ? related.map((r) => nodes.get(r.id)).find((n) => n?.kind === 'app')
      : undefined

  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? bodyId : undefined}
        onClick={() => setOpen((v) => !v)}
        className={cn(
          'flex min-h-12 w-full items-center gap-2 px-3 py-2 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          node.removed && TONE.warning.soft,
        )}
      >
        <NodeGlyph kind={node.kind} brand={brand} />
        <span
          className={cn(
            'min-w-0 flex-1 truncate font-medium',
            node.removed && 'line-through',
          )}
        >
          <ClipReveal text={node.label} />
          {node.label}
        </span>
        {status ? (
          <span
            className={cn(
              'shrink-0 text-xs',
              node.removed ? TONE.warning.text : HEALTH_TEXT[health],
            )}
          >
            {status}
          </span>
        ) : null}
        {hasStatus ? (
          <span
            aria-hidden="true"
            className={cn(
              'size-2.5 shrink-0 rounded-full',
              node.removed ? TONE.warning.solid : HEALTH_DOT[health],
            )}
          />
        ) : null}
      </button>
      {open ? (
        <div id={bodyId} className="space-y-3 border-t border-border p-3">
          {node.kind === 'app' && !node.draft ? (
            <InfraCanvasActions appName={node.label} />
          ) : null}
          {nodeActions?.(node)}
          <InfraCanvasNodeLinks node={node} ownerApp={ownerApp} />
          {related.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('panel.noConnections')}
            </p>
          ) : (
            <ul className="space-y-1">
              {related.map((r) => {
                const other = nodes.get(r.id)
                if (!other) return null
                const removable =
                  r.kind === 'database_binding' &&
                  node.kind === 'app' &&
                  onDisconnect !== undefined
                return (
                  <li
                    key={`${r.id}:${r.kind}:${r.outgoing}`}
                    className="flex min-h-11 items-center gap-2 text-sm"
                  >
                    <span className="min-w-0 flex-1 truncate">
                      {other.label}{' '}
                      <span className="text-xs text-muted-foreground">
                        {t(`edge.${r.kind}`)}
                      </span>
                    </span>
                    {removable ? (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="size-11"
                        aria-label={t('canvas:connections.remove', {
                          app: node.label,
                          database: other.label,
                        })}
                        onClick={() => onDisconnect?.(node.label, other.label)}
                      >
                        <XGlassIcon size="1.4em" aria-hidden="true" />
                      </Button>
                    ) : null}
                  </li>
                )
              })}
            </ul>
          )}
        </div>
      ) : null}
    </li>
  )
}

// ref: 3d34600854e1
