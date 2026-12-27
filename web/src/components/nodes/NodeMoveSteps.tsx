import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import type {
  NodeMove,
  NodeMoveOutcome,
  NodeMoveStatus,
} from '../../types/nodeMoves'
import { formatSize } from '../../lib/format'
import { formatDuration } from '../../lib/goDuration'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { OldCopyNotice } from './OldCopyNotice'

const MOVE_STATUS_VARIANT: Record<
  NodeMoveStatus,
  'muted' | 'success' | 'destructive' | 'warning'
> = {
  running: 'muted',
  succeeded: 'success',
  failed: 'destructive',
  rolled_back: 'warning',
}

function OutcomeIcon({ outcome }: { outcome: NodeMoveOutcome }) {
  switch (outcome) {
    case 'ok':
      return (
        <CircleCheckGlassIcon
          className="size-5 shrink-0 text-primary"
          aria-hidden="true"
        />
      )
    case 'failed':
      return (
        <CircleXGlassIcon
          className="size-5 shrink-0 text-destructive"
          aria-hidden="true"
        />
      )
    case 'retry':
      return (
        <TriangleAlertGlassIcon
          className="size-6 shrink-0 text-amber-500"
          aria-hidden="true"
        />
      )
    default:
      return (
        <ClockGlassIcon
          className="size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
      )
  }
}

export function MoveStatusBadge({ status }: { status: NodeMoveStatus }) {
  const { t } = useTranslation('nodeMove')
  return (
    <Badge variant={MOVE_STATUS_VARIANT[status]}>
      {t(`move.status.${status}`)}
    </Badge>
  )
}

function CopyProgress({
  progress,
}: {
  progress: NonNullable<NodeMove['progress']>
}) {
  const { t, i18n } = useTranslation('nodeMove')
  const { bytes_copied, total_bytes, seconds_left } = progress
  const copied = formatSize(bytes_copied)
  return (
    <p className="text-xs text-muted-foreground tabular-nums">
      {total_bytes
        ? t('move.copiedOfTotal', { copied, total: formatSize(total_bytes) })
        : t('move.copied', { copied })}
      {seconds_left
        ? `, ${t('move.timeLeft', { time: formatDuration(seconds_left * 1000, i18n.language) })}`
        : null}
    </p>
  )
}

// Step log of one move, plus a live row for the phase in flight.
export function NodeMoveSteps({ move }: { move: NodeMove }) {
  const { t } = useTranslation('nodes')
  // One row per phase with its latest state, in the order phases first ran.
  const steps = [...new Map(move.steps.map((s) => [s.phase, s])).values()]
  const live =
    move.status === 'running' && !steps.some((s) => s.phase === move.phase)
  const list = (
    <ul className="space-y-1" aria-live="polite">
      {steps.map((step) => (
        <li
          key={step.phase}
          className="flex items-start gap-1.5 text-xs text-foreground"
        >
          <span className="mt-0.5">
            <OutcomeIcon outcome={step.outcome} />
          </span>
          <span className="min-w-0">
            <span className="font-medium">{t(`phase.${step.phase}`)}</span>
            {step.outcome === 'ok' ? null : (
              <span className="text-muted-foreground">
                {' '}
                ({t(`outcome.${step.outcome}`)})
              </span>
            )}
            {step.message ? (
              <span className="block break-words text-muted-foreground">
                {step.message}
              </span>
            ) : null}
          </span>
        </li>
      ))}
      {live ? (
        <li className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <LevelrailLoader size="row" className="shrink-0" decorative />
          {t(`phase.${move.phase}`)}
        </li>
      ) : null}
    </ul>
  )
  return (
    <>
      {list}
      {move.status === 'running' && move.progress ? (
        <CopyProgress progress={move.progress} />
      ) : null}
      <OldCopyNotice move={move} />
    </>
  )
}
