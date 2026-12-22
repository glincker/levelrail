import { memo, useCallback, useLayoutEffect, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  RotateCcwGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { COARSE_HIT } from '../../lib/canvasHitArea'
import { TONE } from '@/components/kit/tone'
import { deployPhasesQueryOptions } from '../../queries/deployPhases'
import { useDeploymentMutations } from '../../queries/deployments'
import { isPendingApproval } from '../../queries/deploys'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { StepUpDialog } from '../env/StepUpDialog'
import { formatDateTime } from '@/lib/formatDate'
import {
  foldStages,
  stripVisible,
  STAGES,
  type CanvasDeployState,
  type StageStatus,
} from '../../lib/canvasFlows'
import {
  NODE_HEIGHT,
  NODE_WIDTH,
  type Point,
} from '../../lib/infraCanvasLayout'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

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
      className="flex min-w-0 items-center gap-2 overflow-hidden whitespace-nowrap text-xs text-muted-foreground"
    >
      {STAGES.map((key) => (
        <li key={key} className="flex shrink-0 items-center gap-1">
          {stages[key] === 'done' ? (
            <CheckGlassIcon
              aria-hidden="true"
              className={cn('size-3', TONE.success.text)}
            />
          ) : stages[key] === 'failed' ? (
            <XGlassIcon
              aria-hidden="true"
              className={cn('size-3', TONE.danger.text)}
            />
          ) : (
            <span
              aria-hidden="true"
              className={cn('size-1.5 rounded-full', DOT[stages[key]])}
            />
          )}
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
  const canDeploy = useCanDeploy()
  const { rollback } = useDeploymentMutations()
  const [armed, setArmed] = useState(false)
  const [failed, setFailed] = useState(false)
  const [held, setHeld] = useState(false)
  const waiting = useRef<((e: unknown) => void) | null>(null)
  const gate = useStepUpGate(
    useCallback((e: unknown) => waiting.current?.(e), []),
  )

  // Runs the rollback; a step_up_required answer opens the sign-in prompt and retries once.
  function run() {
    setFailed(false)
    const attempt = async () => {
      const result = await rollback.mutateAsync({ app, id: to })
      if (isPendingApproval(result)) {
        setHeld(true)
        return
      }
      toast.add({
        title: t('stages.rolledBack', { name: app }),
        type: 'success',
      })
    }
    waiting.current = (err) => {
      setFailed(true)
      toast.add({
        title: t('stages.rollbackFailed'),
        description: err instanceof Error ? err.message : undefined,
        type: 'error',
      })
    }
    void gate.guard({ action: 'manage', app }, attempt, app).finally(() => {
      setArmed(false)
    })
  }

  if (held) {
    return (
      <Link
        to="/approvals"
        className={cn(
          'ml-auto text-xs font-medium underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          TONE.warning.text,
        )}
      >
        {t('stages.pendingApproval')}
      </Link>
    )
  }
  const reason = t('stages.noPermission')
  return (
    <>
      <button
        type="button"
        disabled={rollback.isPending}
        aria-disabled={!canDeploy}
        title={canDeploy ? undefined : reason}
        onBlur={() => setArmed(false)}
        onClick={() => {
          if (!canDeploy) return
          if (!armed && !failed) {
            setArmed(true)
            return
          }
          run()
        }}
        className={cn(
          COARSE_HIT,
          'relative ml-auto flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring aria-disabled:opacity-50',
          armed
            ? 'bg-destructive text-white'
            : 'text-foreground hover:bg-muted',
        )}
      >
        <RotateCcwGlassIcon className="size-3" aria-hidden="true" />
        {rollback.isPending
          ? t('stages.rollingBack')
          : failed
            ? t('stages.retryRollback')
            : armed
              ? t('stages.confirmRollback')
              : t('stages.rollback')}
      </button>
      {canDeploy ? null : <span className="sr-only">{reason}</span>}
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        subject={app}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={() => {
          gate.cancel()
          setArmed(false)
        }}
      />
    </>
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
  const shown = stripVisible(state)
  // World coordinates are dynamic per node, so the transform goes through the ref.
  useLayoutEffect(() => {
    const el = ref.current
    if (el) {
      el.style.width = `${NODE_WIDTH}px`
      el.style.transform = `translate3d(${position.x}px, ${position.y + NODE_HEIGHT + 4 + below}px, 0)`
    }
  }, [position.x, position.y, shown, below])
  if (!shown) return null
  const stripTitle = state.failed
    ? t('stages.failed')
    : state.awaitingApproval
      ? t('stages.pendingApproval')
      : undefined
  return (
    <div
      ref={ref}
      role="status"
      title={stripTitle}
      onPointerDown={(e) => e.stopPropagation()}
      className={cn(
        'absolute left-0 top-0 flex min-h-6 min-w-0 flex-wrap items-center gap-x-2 gap-y-0 rounded-lg py-0.5 border bg-card/95 px-2 shadow-sm',
        state.runningId
          ? 'border-state-selected-border'
          : state.failed
            ? TONE.danger.border
            : TONE.warning.border,
      )}
    >
      {state.runningId ? (
        <Stages deployId={state.runningId} />
      ) : state.failed ? (
        <>
          <span
            className={cn('shrink-0 text-xs font-medium', TONE.danger.text)}
          >
            {t('stages.failed')}
          </span>
          {state.cause ? (
            <span className="order-last min-w-0 basis-full truncate text-xs text-foreground">
              <ClipReveal text={state.cause} />
              {state.cause}
            </span>
          ) : null}
          {state.lastDeployAt ? (
            <TruncatedText
              as="span"
              text={t('stages.lastGood', {
                time: formatDateTime(state.lastDeployAt),
              })}
              className="order-last min-w-0 basis-full truncate text-xs text-muted-foreground"
            />
          ) : null}
          {state.rollbackTo ? (
            <Rollback app={app} to={state.rollbackTo} />
          ) : null}
        </>
      ) : (
        <>
          <span
            className={cn('shrink-0 text-xs font-medium', TONE.warning.text)}
          >
            {t('stages.pendingApproval')}
          </span>
          <Link
            to="/approvals"
            className="ml-auto text-xs text-foreground underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {t('stages.viewApproval')}
          </Link>
        </>
      )}
    </div>
  )
}

export const InfraCanvasDeployStrip = memo(InfraCanvasDeployStripBase)

// ref: a5a9f93bd911
