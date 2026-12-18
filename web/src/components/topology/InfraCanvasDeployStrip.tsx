import { memo, useLayoutEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RotateCcwGlassIcon } from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import { deployPhasesQueryOptions } from '../../queries/deployPhases'
import { useDeploymentMutations } from '../../queries/deployments'
import {
  foldStages,
  STAGES,
  type CanvasDeployState,
  type StageStatus,
} from '../../lib/canvasFlows'
import {
  NODE_HEIGHT,
  NODE_WIDTH,
  type Point,
} from '../../lib/infraCanvasLayout'

const DOT: Record<StageStatus, string> = {
  pending: 'bg-muted-foreground/30',
  running: 'bg-primary motion-safe:animate-pulse',
  done: TONE.success.solid,
  failed: TONE.danger.solid,
  skipped: 'bg-muted-foreground/30',
}

function Stages({ deployId }: { deployId: string }) {
  const { t } = useTranslation('infraCanvas')
  const phases = useQuery(deployPhasesQueryOptions(deployId, true))
  const stages = foldStages(phases.data)
  return (
    <ol
      aria-label={t('stages.label')}
      className="flex items-center gap-2 text-xs text-muted-foreground"
    >
      {STAGES.map((key) => (
        <li key={key} className="flex items-center gap-1">
          <span
            aria-hidden="true"
            className={cn('size-1.5 rounded-full', DOT[stages[key]])}
          />
          <span className={stages[key] === 'running' ? 'text-foreground' : ''}>
            {t(`stages.${key}`)}
          </span>
          <span className="sr-only">{t(`stages.status.${stages[key]}`)}</span>
        </li>
      ))}
    </ol>
  )
}

function Rollback({ app, to }: { app: string; to: string }) {
  const { t } = useTranslation('infraCanvas')
  const { rollback } = useDeploymentMutations()
  const [armed, setArmed] = useState(false)
  return (
    <button
      type="button"
      disabled={rollback.isPending}
      onBlur={() => setArmed(false)}
      onClick={() => {
        if (!armed) {
          setArmed(true)
          return
        }
        rollback.mutate(
          { app, id: to },
          {
            onSuccess: () =>
              toast.add({
                title: t('stages.rolledBack', { name: app }),
                type: 'success',
              }),
            onError: (err) =>
              toast.add({
                title: t('stages.rollbackFailed'),
                description: err.message,
                type: 'error',
              }),
            onSettled: () => setArmed(false),
          },
        )
      }}
      className={cn(
        'ml-auto flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        armed ? 'bg-destructive text-white' : 'text-foreground hover:bg-muted',
      )}
    >
      <RotateCcwGlassIcon className="size-3" aria-hidden="true" />
      {armed ? t('stages.confirmRollback') : t('stages.rollback')}
    </button>
  )
}

// Sits just below an app card, clear of its title: live deploy steps, or a rollback after a failed deploy.
function InfraCanvasDeployStripBase({
  app,
  position,
  state,
  below = 0,
}: {
  app: string
  position: Point
  state: CanvasDeployState
  // Extra offset when a volume tray already sits under the card.
  below?: number
}) {
  const { t } = useTranslation('infraCanvas')
  const ref = useRef<HTMLDivElement>(null)
  const shown = !!state.runningId || !!state.failed
  // World coordinates are dynamic per node, so the transform goes through the ref.
  useLayoutEffect(() => {
    const el = ref.current
    if (el) {
      el.style.width = `${NODE_WIDTH}px`
      el.style.transform = `translate3d(${position.x}px, ${position.y + NODE_HEIGHT + 4 + below}px, 0)`
    }
  }, [position.x, position.y, shown, below])
  if (!shown) return null
  return (
    <div
      ref={ref}
      role="status"
      onPointerDown={(e) => e.stopPropagation()}
      className={cn(
        'absolute left-0 top-0 flex h-6 items-center gap-2 rounded-lg border bg-card/95 px-2 shadow-sm',
        state.runningId ? 'border-primary/40' : TONE.danger.border,
      )}
    >
      {state.runningId ? (
        <Stages deployId={state.runningId} />
      ) : (
        <>
          <span className={cn('text-xs font-medium', TONE.danger.text)}>
            {t('stages.failed')}
          </span>
          {state.rollbackTo ? (
            <Rollback app={app} to={state.rollbackTo} />
          ) : null}
        </>
      )}
    </div>
  )
}

export const InfraCanvasDeployStrip = memo(InfraCanvasDeployStripBase)

// ref: a5a9f93bd911
