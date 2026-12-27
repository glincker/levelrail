import { Suspense, useState, type HTMLAttributes, type ReactNode } from 'react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AsleepStatus } from '../apps/AsleepStatus'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import { InfraCanvasActions } from './InfraCanvasActions'
import { InfraCanvasDependents } from './InfraCanvasDependents'
import { InfraCanvasNodeLinks } from './InfraCanvasNodeLinks'
import {
  InfraCanvasQuickActions,
  type QueueAppAction,
} from './InfraCanvasQuickActions'
import { type CanvasHealth, neighbours } from '../../lib/infraCanvasLayout'
import {
  NodeInspectorBody,
  NodeInspectorStrip,
} from '../canvas/inspector/NodeInspector'
import {
  inspectorTabFromContext,
  type InspectorTab,
} from '../canvas/inspector/inspectorTabs'
import type { ViewContext } from '../../lib/viewContext'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

interface Props {
  node: ProjectTopologyNode
  health: CanvasHealth
  nodes: Map<string, ProjectTopologyNode>
  edges: ProjectTopologyEdge[]
  onClose: () => void
  onSelect: (id: string) => void
  actions?: ReactNode
  onQueueAction?: (node: ProjectTopologyNode, action: QueueAppAction) => void
  queuedActions?: readonly QueueAppAction[]
  /** Controlled inspector tab (registry slug); local state when omitted. */
  inspectorTab?: InspectorTab | null
  /** Opens the tab named by ?tab= when no controlled tab is given. */
  viewContext?: ViewContext
  onInspectorTabChange?: (tab: InspectorTab | null) => void
  // Floating inspector: the host positions the panel and adds its own window controls.
  embedded?: boolean
  chrome?: ReactNode
  headerProps?: HTMLAttributes<HTMLDivElement>
}

export function InfraCanvasPanel({
  node,
  health,
  nodes,
  edges,
  onClose,
  onSelect,
  actions,
  onQueueAction,
  queuedActions,
  inspectorTab,
  viewContext,
  onInspectorTabChange,
  embedded = false,
  chrome,
  headerProps,
}: Props) {
  const t = useUntypedNamespaceT('infraCanvas')
  const [localTab, setLocalTab] = useState<InspectorTab | null>(() =>
    viewContext ? inspectorTabFromContext(viewContext) : null,
  )
  const isApp = node.kind === 'app' && !node.draft
  const tab = isApp
    ? inspectorTab !== undefined
      ? inspectorTab
      : localTab
    : null
  const setTab = (next: InspectorTab | null) => {
    setLocalTab(next)
    onInspectorTabChange?.(next)
  }
  const related = neighbours(edges, node.id)
  const ownerApp =
    node.kind === 'domain'
      ? related.map((r) => nodes.get(r.id)).find((n) => n?.kind === 'app')
      : undefined

  return (
    <aside
      aria-label={t('panel.label', { name: node.label })}
      className={cn(
        embedded
          ? 'flex h-full min-h-0 flex-col gap-4 overflow-y-auto p-4'
          : 'absolute inset-y-0 right-0 z-10 flex max-w-full flex-col gap-4 overflow-y-auto border-l border-border bg-card p-4',
        !embedded && (tab ? 'w-[min(48rem,100%)]' : 'w-72'),
      )}
    >
      <div
        {...headerProps}
        className={cn(
          'flex flex-wrap items-start justify-between gap-2',
          headerProps?.className,
        )}
      >
        <div className="min-w-0 flex-1 basis-32">
          <TruncatedText
            as="p"
            text={node.label}
            className="truncate font-medium text-foreground"
          />
          <p className="text-xs text-muted-foreground">
            {t(`kind.${node.kind}`)}
            {node.status && health !== 'asleep'
              ? ` · ${t(`status.${health}`)}`
              : ''}
          </p>
          {health === 'asleep' ? <AsleepStatus /> : null}
        </div>
        <div className="flex shrink-0 items-center gap-0.5">
          <InfraCanvasQuickActions
            node={node}
            onOpenTab={setTab}
            onQueueAction={onQueueAction}
            queued={queuedActions}
          />
          {chrome}
          <Button
            variant="ghost"
            size="icon-sm"
            className="size-8"
            onClick={onClose}
            aria-label={t('panel.close')}
            title={t('panel.close')}
          >
            <XGlassIcon className="size-4" aria-hidden="true" />
          </Button>
        </div>
      </div>

      {isApp ? <NodeInspectorStrip tab={tab} onTabChange={setTab} /> : null}

      {isApp && tab ? (
        <Suspense fallback={null}>
          <NodeInspectorBody appName={node.label} tab={tab} />
        </Suspense>
      ) : null}

      {isApp ? <InfraCanvasActions appName={node.label} /> : null}

      {actions}

      <InfraCanvasNodeLinks node={node} ownerApp={ownerApp} />

      <InfraCanvasDependents
        node={node}
        nodes={nodes}
        edges={edges}
        onSelect={onSelect}
      />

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
                      <ClipReveal text={other.label} />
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
