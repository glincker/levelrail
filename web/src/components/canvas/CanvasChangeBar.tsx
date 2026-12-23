import { useId, useRef, useState } from 'react'
import { type UntypedT, useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { DRAFT_NOTE_MAX, type DraftOp } from '../../lib/canvasDraft'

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
    case 'restart-app':
      return t('ops.restartApp', { name: op.app })
    case 'redeploy-app':
      return t('ops.redeployApp', { name: op.app })
    case 'remove-app':
      return t('ops.removeApp', { name: op.name })
    case 'remove-database':
      return t('ops.removeDatabase', { name: op.name })
  }
}

// Before and after state keys per op, so each row shows what changes without a server round trip.
function opStates(op: DraftOp): { before: string; after: string } {
  switch (op.type) {
    case 'add-app':
    case 'add-database':
    case 'add-template':
      return { before: 'absent', after: 'added' }
    case 'remove-app':
    case 'remove-database':
      return { before: 'running', after: 'removed' }
    case 'restart-app':
      return { before: 'running', after: 'restarted' }
    case 'redeploy-app':
      return { before: 'running', after: 'redeployed' }
    case 'connect':
      return { before: 'disconnected', after: 'connected' }
    case 'disconnect':
      return { before: 'connected', after: 'disconnected' }
    case 'add-service-ref':
      return { before: 'unlinked', after: 'linked' }
    case 'route-domain':
      return {
        before: op.fromApp ? 'routedElsewhere' : 'unrouted',
        after: 'routed',
      }
  }
}

export function CanvasChangeBar({
  ops,
  canReview,
  onRemoveOp,
  onDiscard,
  onReview,
  restored = false,
  note = '',
  onNote,
}: {
  ops: readonly DraftOp[]
  canReview: boolean
  onRemoveOp: (id: string) => void
  onDiscard: () => void
  onReview: () => void
  restored?: boolean
  note?: string
  onNote?: (note: string) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const listId = useId()
  const noteId = useId()
  const [expanded, setExpanded] = useState(false)
  const detailsRef = useRef<HTMLButtonElement>(null)
  if (ops.length === 0) return null

  return (
    <section
      aria-label={t('draft.title')}
      className="rounded-xl border border-border bg-card p-2 text-sm"
      onKeyDown={(e) => {
        // Esc folds the open list back and keeps focus on its toggle, like the sheets.
        if (e.key !== 'Escape' || !expanded) return
        e.stopPropagation()
        setExpanded(false)
        detailsRef.current?.focus()
      }}
    >
      {expanded ? (
        <ul
          id={listId}
          className="mb-2 max-h-48 space-y-1 overflow-y-auto border-b border-border pb-2"
        >
          {ops.map((op) => {
            const label = opLabel(t, op)
            const removing =
              op.type === 'remove-app' ||
              op.type === 'remove-database' ||
              op.type === 'restart-app'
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
                <span className="shrink-0 text-xs text-muted-foreground">
                  {t(`draft.state.${opStates(op).before}`)}
                  <span aria-hidden="true">{' > '}</span>
                  <span className="sr-only">{t('draft.becomes')}</span>
                  <span
                    className={removing ? TONE.warning.text : 'text-foreground'}
                  >
                    {t(`draft.state.${opStates(op).after}`)}
                  </span>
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
        {onNote ? (
          <span className="flex min-w-40 flex-1 items-center gap-2 sm:max-w-sm">
            <Label htmlFor={noteId} className="sr-only">
              {t('draft.noteLabel')}
            </Label>
            <Input
              id={noteId}
              value={note}
              maxLength={DRAFT_NOTE_MAX}
              placeholder={t('draft.notePlaceholder')}
              autoComplete="off"
              className="h-8 max-sm:h-11"
              onChange={(e) => onNote(e.target.value.replace(/[\r\n]+/g, ' '))}
            />
          </span>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="max-sm:h-11"
          ref={detailsRef}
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
