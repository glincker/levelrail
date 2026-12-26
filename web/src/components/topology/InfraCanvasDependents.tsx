import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { topologyDependents } from '../../lib/topologyDependents'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import { NodeGlyph } from './InfraCanvasGlyph'

export function InfraCanvasDependents({
  node,
  nodes,
  edges,
  onSelect,
}: {
  node: ProjectTopologyNode
  nodes: Map<string, ProjectTopologyNode>
  edges: ProjectTopologyEdge[]
  onSelect: (id: string) => void
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  if (
    node.draft ||
    !(node.kind === 'app' || node.kind === 'database' || node.kind === 'volume')
  ) {
    return null
  }
  const found = topologyDependents(nodes, edges, node.id)
  return (
    <section aria-label={t('dependents.title')} className="space-y-1.5">
      <h2 className="flex items-center gap-1.5 text-xs font-medium uppercase text-muted-foreground">
        {found.length > 0 ? (
          <TriangleAlertGlassIcon
            className="size-4 text-tone-warning"
            aria-hidden="true"
          />
        ) : (
          <CircleCheckGlassIcon className="size-4" aria-hidden="true" />
        )}
        {t('dependents.title')}
        {found.length > 0 ? (
          <span className="rounded-full bg-tone-warning/15 px-1.5 text-tone-warning">
            {found.length}
          </span>
        ) : null}
      </h2>
      {found.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('dependents.none')}</p>
      ) : (
        <>
          <ul className="flex flex-wrap gap-1.5">
            {found.map(({ node: other, direct }) => (
              <li key={other.id} className="min-w-0 max-w-full">
                <button
                  type="button"
                  onClick={() => onSelect(other.id)}
                  title={t(
                    direct ? 'dependents.direct' : 'dependents.indirect',
                  )}
                  className={cn(
                    'flex min-h-8 max-w-full items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs text-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    direct
                      ? 'border-tone-warning/50 bg-tone-warning/10'
                      : 'border-dashed border-border',
                  )}
                >
                  <NodeGlyph kind={other.kind} />
                  <span className="min-w-0 break-all text-left">
                    {other.label}
                  </span>
                  <span className="sr-only">
                    {t(direct ? 'dependents.direct' : 'dependents.indirect')}
                  </span>
                </button>
              </li>
            ))}
          </ul>
          <p className="text-xs text-muted-foreground">
            {t('dependents.scope')}
          </p>
        </>
      )}
    </section>
  )
}

// ref: bfbb8f4ff8ff
