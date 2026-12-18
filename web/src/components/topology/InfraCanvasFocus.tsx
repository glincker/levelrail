import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { TONE } from '@/components/kit/tone'
import { useFocusRestore } from '@/hooks/useFocusRestore'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  NODE_HEIGHT,
  NODE_WIDTH,
  type Point,
} from '../../lib/infraCanvasLayout'
import { topologyStatus, type CanvasNodeFacts } from '../../lib/canvasNodeFacts'
import { NodeFactsLine } from './InfraCanvasNodeFacts'
import { InfraCanvasNodeLinks } from './InfraCanvasNodeLinks'

// Expands a focused app or database under its card: facts and the Open step.
export function InfraCanvasNodeExpand({
  node,
  position,
  offset,
  facts,
  actions,
  onOpen,
}: {
  node: ProjectTopologyNode
  position: Point
  // Clears the volume tray and deploy strip that already sit under the card.
  offset: number
  facts?: CanvasNodeFacts
  actions?: ReactNode
  onOpen: () => void
}) {
  const { t } = useTranslation('infraCanvas')
  return (
    <div
      role="group"
      aria-label={t('focus.panel', { name: node.label })}
      // Pan and select belong to the map: a press here is not a background press.
      onPointerDown={(e) => e.stopPropagation()}
      style={{
        width: NODE_WIDTH,
        transform: `translate3d(${position.x}px, ${position.y + NODE_HEIGHT + 6 + offset}px, 0)`,
      }}
      className="absolute left-0 top-0 flex flex-col gap-2 z-20 rounded-lg border border-border bg-card p-2 shadow-md ring-1 ring-inset ring-foreground/10 motion-safe:animate-in motion-safe:fade-in motion-safe:slide-in-from-top-1 motion-safe:duration-150"
    >
      <NodeFactsLine kind={node.kind} facts={facts ?? {}} topo={node.facts} />
      <div className="flex items-center gap-2">
        <Button size="sm" onClick={onOpen}>
          {t('focus.open')}
        </Button>
        {actions}
      </div>
    </div>
  )
}

// Small card next to a focused domain, ingress, cron or other kind that has no sheet.
export function InfraCanvasNodePopover({
  node,
  position,
  facts,
  nodes,
  edges,
  actions,
  onEscape,
}: {
  node: ProjectTopologyNode
  position: Point
  facts?: CanvasNodeFacts
  nodes: ReadonlyMap<string, ProjectTopologyNode>
  edges: readonly { from: string; to: string; kind: string }[]
  actions?: ReactNode
  onEscape: () => void
}) {
  const { t } = useTranslation(['infraCanvas', 'canvas'])
  const status = topologyStatus(node.kind, node.facts, t)
  useFocusRestore(true, {
    inside: (el) => el.closest('[data-slot="popover-content"]') !== null,
    // Pointer opens leave focus on the body, so closing lands on the card itself.
    fallback: `[data-node-id="${node.id.replace(/["\\]/g, '\\$&')}"]`,
  })
  let owner: ProjectTopologyNode | undefined
  if (node.kind === 'domain') {
    for (const e of edges) {
      if (e.kind !== 'routing') continue
      const other = e.from === node.id ? e.to : e.to === node.id ? e.from : null
      const n = other ? nodes.get(other) : undefined
      if (n?.kind === 'app') {
        owner = n
        break
      }
    }
  }
  return (
    <Popover
      open
      onOpenChange={(open, details) => {
        // Outside presses are map clicks and handle themselves.
        if (!open && details.reason === 'escape-key') onEscape()
      }}
    >
      <PopoverTrigger
        render={
          <span
            aria-hidden="true"
            tabIndex={-1}
            style={{
              width: NODE_WIDTH,
              height: NODE_HEIGHT,
              transform: `translate3d(${position.x}px, ${position.y}px, 0)`,
            }}
            className="pointer-events-none absolute left-0 top-0"
          />
        }
      />
      <PopoverContent
        scrim={false}
        side="right"
        align="start"
        sideOffset={12}
        className="w-64"
        // One guard for every link and button: the portal still bubbles into the map's background handler.
        onPointerDown={(e) => e.stopPropagation()}
        aria-label={t('focus.popover', { name: node.label })}
      >
        <PopoverTitle className="truncate">{node.label}</PopoverTitle>
        <p className="text-xs text-muted-foreground">
          {t(`kind.${node.kind}`)}
          {status ? (
            <>
              {' · '}
              <span className={TONE[status.tone].text}>{status.text}</span>
            </>
          ) : null}
        </p>
        <NodeFactsLine kind={node.kind} facts={facts ?? {}} topo={node.facts} />
        <InfraCanvasNodeLinks node={node} ownerApp={owner} />
        {actions}
      </PopoverContent>
    </Popover>
  )
}

// ref: 9aabe31d1d8b
