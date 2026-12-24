import { Summary } from '@/components/ui/summary'
import { ProgressBar } from '@/components/ui/progress-ring'
import { cn } from '@/lib/utils'
import type { DeployStepEvent } from '../../../hooks/useDeployStepStream'
import {
  FOLDED_STEPS,
  formatStepDuration,
  type RailStatus,
} from '../../../lib/deployRail'
import { useDeployDetailT } from '../useDeployDetailT'
import { RailStatusIcon } from './RailStatusIcon'

// Skips with a plain explanation of their own; any other reads "not needed".
const SKIP_NOTE: Record<string, string> = {
  Cached: 'cached',
  NoCredential: 'noCredential',
}

function pullPercent(ev: DeployStepEvent): number | null {
  if (ev.step !== 'image_pull' || ev.status !== 'running') return null
  const m = /^(\d{1,3})%/.exec(ev.detail ?? '')
  return m ? Math.min(100, Number(m[1])) : null
}

function useStepTitle() {
  const { t } = useDeployDetailT()
  return (ev: DeployStepEvent): string => {
    if (ev.step.startsWith('build:')) {
      return t(`buildStages.stage.${ev.step.slice('build:'.length)}`)
    }
    const id = ev.key ?? ev.step
    const suffix = id.startsWith(`${ev.step}.`)
      ? ` ${id.slice(ev.step.length + 1)}`
      : ''
    return `${t(`trace.step.${ev.step}`, { defaultValue: ev.step })}${suffix}`
  }
}

function StepLine({
  ev,
  showService,
  live,
  fix,
}: {
  ev: DeployStepEvent
  showService: boolean
  live: boolean
  fix?: string
}) {
  const { t } = useDeployDetailT()
  const title = useStepTitle()(ev)
  const status: RailStatus =
    ev.status === 'running' && !live ? 'canceled' : ev.status
  // Detail and retries only matter up front when something is wrong or in flight.
  const loud = status === 'failed' || status === 'warning'
  const retried = (ev.attempts ?? 0) > 1
  const percent = pullPercent(ev)
  const note =
    ev.status === 'skipped'
      ? t(`deployRail.skip.${SKIP_NOTE[ev.reason ?? ''] ?? 'other'}`)
      : null
  const retries = retried
    ? t('trace.attempts', { count: ev.attempts ?? 0 })
    : null
  const retriesUpFront = loud || status === 'running'
  const technical = [
    !loud && ev.detail,
    ev.reason && t('deployRail.reason', { reason: ev.reason }),
    !retriesUpFront && retries,
  ].filter((v): v is string => Boolean(v))

  const line = (
    <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
      <span className={cn(status === 'failed' && 'text-tone-danger')}>
        {title}
        {showService && ev.service ? ` (${ev.service})` : ''}
      </span>
      <span className="sr-only">{t(`deployRail.status.${status}`)}</span>
      {note ? (
        <span className="text-xs text-muted-foreground">{note}</span>
      ) : null}
      {retriesUpFront && retries ? (
        <span className="text-xs text-tone-warning">{retries}</span>
      ) : null}
      {ev.duration_ms ? (
        <span className="ml-auto text-xs text-muted-foreground tabular-nums">
          {formatStepDuration(ev.duration_ms)}
        </span>
      ) : null}
    </span>
  )

  return (
    <li
      className={cn(
        'py-0.5 text-sm text-foreground',
        status === 'failed' &&
          'rounded-md border border-tone-danger-border bg-tone-danger-soft px-2',
      )}
    >
      {technical.length > 0 ? (
        <details className="group/step">
          <Summary className="flex items-center gap-2 rounded-sm py-0.5 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
            <RailStatusIcon status={status} />
            {line}
          </Summary>
          <ul className="space-y-0.5 pt-1 pl-6 text-xs break-all text-muted-foreground">
            {technical.map((row) => (
              <li key={row}>{row}</li>
            ))}
          </ul>
        </details>
      ) : (
        <div className="flex items-center gap-2 py-0.5">
          <RailStatusIcon status={status} />
          {line}
          <span className="size-4 shrink-0" aria-hidden="true" />
        </div>
      )}
      {loud && ev.detail ? (
        <p
          className={cn(
            'pl-6 text-xs break-words',
            status === 'failed' ? 'text-tone-danger' : 'text-tone-warning',
          )}
        >
          {ev.detail}
        </p>
      ) : null}
      {status === 'failed' && fix ? (
        <p className="pl-6 text-xs break-words text-foreground">
          {t('deployRail.fix', { fix })}
        </p>
      ) : null}
      {percent !== null ? (
        <ProgressBar
          className="mt-1 ml-6 max-w-xs"
          value={percent}
          label={t('trace.pullProgress')}
        />
      ) : null}
    </li>
  )
}

/** A stage's steps as short lines; noisy kinds fold under a count. */
export function StepLines({
  events,
  showService,
  live,
  fix,
}: {
  events: DeployStepEvent[]
  showService: boolean
  live: boolean
  /** Suggested fix for the failed attempt, shown under the failed step. */
  fix?: string
}) {
  const { t } = useDeployDetailT()
  const plain = events.filter((e) => !FOLDED_STEPS.has(e.step))
  const folded = Array.from(
    new Set(events.filter((e) => FOLDED_STEPS.has(e.step)).map((e) => e.step)),
  )
  const row = (ev: DeployStepEvent) => (
    <StepLine
      key={ev.key ?? ev.step}
      ev={ev}
      showService={showService}
      live={live}
      fix={fix}
    />
  )
  return (
    <ol aria-label={t('deployRail.steps')}>
      {plain.map(row)}
      {folded.map((step) => {
        const items = events.filter((e) => e.step === step)
        return (
          <li key={step} className="py-0.5 pl-6">
            <details>
              <Summary className="text-xs text-muted-foreground">
                {t(`trace.folded.${step}`, { count: items.length })}
              </Summary>
              <ol>{items.map(row)}</ol>
            </details>
          </li>
        )
      })}
    </ol>
  )
}

// ref: e1a015c26b97
