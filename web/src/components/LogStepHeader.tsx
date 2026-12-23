import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, ChevronRightGlassIcon } from '@thesvg/ui-react'
import { formatStepDuration } from '../lib/buildLogPhases'
import type { LogStepGroup } from '../lib/logSteps'
import { ClipReveal } from '@/components/ui/ClipReveal'

/** One foldable step row inside the virtualized terminal. */
export function LogStepHeader({
  group,
  open,
  hits,
  index,
  start,
  measure,
  onToggle,
}: {
  group: LogStepGroup
  open: boolean
  hits?: number
  index: number
  start: number
  measure: (el: HTMLDivElement | null) => void
  onToggle: () => void
}) {
  const { t } = useTranslation('common')
  const Caret = open ? ChevronDownGlassIcon : ChevronRightGlassIcon
  const failed = group.status === 'failed'
  return (
    <div
      data-index={index}
      ref={measure}
      style={{
        position: 'absolute',
        top: 0,
        left: 0,
        width: '100%',
        transform: `translateY(${start}px)`,
      }}
    >
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className={`flex min-h-7 w-full items-center gap-2 border-y border-glinr-code-border px-2 text-left font-medium pointer-coarse:min-h-10 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset hover:bg-glinr-code-line-highlight ${
          failed
            ? 'bg-glinr-code-log-error-bg text-glinr-code-log-error'
            : 'text-glinr-code-fg'
        }`}
      >
        <Caret className="size-4 shrink-0" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate">
          <ClipReveal text={group.label ?? ''} />
          {group.label ?? ''}
        </span>
        {hits !== undefined ? (
          <span className="shrink-0 text-glinr-code-muted">
            {t('logs.step.matches', { count: hits })}
          </span>
        ) : null}
        {group.status !== 'unknown' ? (
          <span
            className={`shrink-0 ${failed ? '' : 'text-glinr-code-muted'}`}
            data-testid="step-status"
          >
            {t(`logs.step.status.${group.status}`)}
          </span>
        ) : null}
        <span className="w-14 shrink-0 text-right text-glinr-code-muted tabular-nums">
          {group.durationSec !== undefined
            ? formatStepDuration(group.durationSec)
            : ''}
        </span>
      </button>
    </div>
  )
}

// ref: 54d0789a9f14
