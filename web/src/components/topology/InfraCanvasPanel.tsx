import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { AsleepStatus } from '../apps/AsleepStatus'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import { InfraCanvasActions } from './InfraCanvasActions'
import { InfraCanvasNodeLinks } from './InfraCanvasNodeLinks'
import { type CanvasHealth, neighbours } from '../../lib/infraCanvasLayout'

interface Props {
  node: ProjectTopologyNode
  health: CanvasHealth
  nodes: Map<string, ProjectTopologyNode>
  edges: ProjectTopologyEdge[]
  onClose: () => void
  onSelect: (id: string) => void
  actions?: ReactNode
}

export function InfraCanvasPanel({
  node,
  health,
  nodes,
  edges,
  onClose,
  onSelect,
  actions,
}: Props) {
  const { t } = useTranslation('infraCanvas')
  const related = neighbours(edges, node.id)
  const ownerApp =
    node.kind === 'domain'
      ? related.map((r) => nodes.get(r.id)).find((n) => n?.kind === 'app')
      : undefined

  return (
    <aside
      aria-label={t('panel.label', { name: node.label })}
      className="absolute inset-y-0 right-0 z-10 flex w-72 max-w-full flex-col gap-4 overflow-y-auto border-l border-border bg-card p-4"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="truncate font-medium text-foreground">{node.label}</p>
          <p className="text-xs text-muted-foreground">
            {t(`kind.${node.kind}`)}
            {node.status && health !== 'asleep'
              ? ` · ${t(`status.${health}`)}`
              : ''}
          </p>
          {health === 'asleep' ? <AsleepStatus /> : null}
        </div>
        <Button
          variant="ghost"
          size="icon"
          className="max-sm:size-11"
          onClick={onClose}
          aria-label={t('panel.close')}
        >
          <XGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      </div>

      {node.kind === 'app' && !node.draft ? (
        <InfraCanvasActions appName={node.label} />
      ) : null}

      {actions}

      <InfraCanvasNodeLinks node={node} ownerApp={ownerApp} />

      <section>
        <h2 className="mb-1 text-xs font-medium uppercase text-muted-foreground">
          {t('panel.connections')}
        </h2>
        {related.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('panel.noConnections')}
          </p>
        ) : (
          <ul className="flex flex-col">
            {related.map((r) => {
              const other = nodes.get(r.id)
              if (!other) return null
              return (
                <li key={`${r.id}:${r.kind}:${r.outgoing}`}>
                  <button
                    type="button"
                    onClick={() => onSelect(r.id)}
                    className="flex w-full flex-col rounded-md px-2 py-1.5 text-left hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <span className="truncate text-sm text-foreground">
                      {other.label}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t(`edge.${r.kind}`)}
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
        )}
      </section>
    </aside>
  )
}
