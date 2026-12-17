import { useId, useState } from 'react'
import { type UntypedT, useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import type { DraftOp } from '../../lib/canvasDraft'

function opLabel(t: UntypedT, op: DraftOp): string {
  switch (op.type) {
    case 'add-app':
      return t('ops.addApp', { name: op.name, image: op.image })
    case 'add-database':
      return t('ops.addDatabase', { name: op.name, engine: op.engine })
    case 'connect':
      return t('ops.connect', { app: op.app, database: op.database })
    case 'disconnect':
      return t('ops.disconnect', { app: op.app, database: op.database })
    case 'add-template':
      return t('ops.addTemplate', { name: op.name, template: op.templateId })
    case 'add-service-ref':
      return t('ops.addServiceRef', { app: op.app, target: op.target })
    case 'route-domain':
      return t('ops.routeDomain', { host: op.host, app: op.app })
    case 'remove-app':
      return t('ops.removeApp', { name: op.name })
    case 'remove-database':
      return t('ops.removeDatabase', { name: op.name })
  }
}

export function CanvasChangeBar({
  ops,
  canReview,
  onRemoveOp,
  onDiscard,
  onReview,
  restored = false,
}: {
  ops: readonly DraftOp[]
  canReview: boolean
  onRemoveOp: (id: string) => void
  onDiscard: () => void
  onReview: () => void
  restored?: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const listId = useId()
  const [expanded, setExpanded] = useState(false)
  if (ops.length === 0) return null

  return (
    <section
      aria-label={t('draft.title')}
      className="rounded-xl border border-border bg-card p-2 text-sm"
    >
      {expanded ? (
        <ul
          id={listId}
          className="mb-2 max-h-48 space-y-1 overflow-y-auto border-b border-border pb-2"
        >
          {ops.map((op) => {
            const label = opLabel(t, op)
            const removing =
              op.type === 'remove-app' || op.type === 'remove-database'
            return (
              <li key={op.id} className="flex items-center gap-2">
                <span
                  className={cn(
                    'min-w-0 flex-1 break-words',
                    removing && TONE.warning.text,
                  )}
                >
                  {label}
                </span>
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  className="max-sm:size-11"
                  aria-label={t('draft.remove', { label })}
                  onClick={() => onRemoveOp(op.id)}
                >
                  <XGlassIcon size="1.4em" aria-hidden="true" />
                </Button>
              </li>
            )
          })}
        </ul>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <p className="mr-auto px-1 font-medium" aria-live="polite">
          {t('draft.count', { count: ops.length })}
          {restored ? (
            <span className="ml-2 text-xs font-normal text-muted-foreground">
              {t('draft.restored')}
            </span>
          ) : null}
        </p>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="max-sm:h-11"
          aria-expanded={expanded}
          aria-controls={expanded ? listId : undefined}
          onClick={() => setExpanded((v) => !v)}
        >
          {t('draft.details')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="max-sm:h-11"
          onClick={onDiscard}
        >
          {t('draft.discard')}
        </Button>
        <Button
          type="button"
          size="sm"
          className="max-sm:h-11"
          disabled={!canReview}
          onClick={onReview}
        >
          {t('draft.review')}
        </Button>
      </div>
    </section>
  )
}

// ref: d6711df01882
