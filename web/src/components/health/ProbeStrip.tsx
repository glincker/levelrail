import { useTranslation } from 'react-i18next'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { LoadError } from '@/components/LoadError'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import { useAppProbes, type ProbeSample } from '../../queries/selfHeal'

// Height differs per outcome so the strip does not rely on colour alone.
const MARK: Record<ProbeSample['outcome'], string> = {
  pass: 'h-5 bg-tone-success-solid',
  timeout: 'h-3.5 bg-tone-warning-solid',
  fail: 'h-2 bg-tone-danger-solid',
}

/** Recent liveness and startup probe results, one mark each, oldest first. */
export function ProbeStrip({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('settingsKit')
  const { data, error, refetch } = useAppProbes(app)
  if (!data) {
    if (!error || isHiddenError(error)) return null
    return (
      <LoadError
        title={t('healthPage.probeStrip.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  const label = (p: ProbeSample) =>
    t('healthPage.probeStrip.sample', {
      outcome: t(`healthPage.probeStrip.outcome.${p.outcome}`),
      time: formatTime(p.at),
      latency: p.latency_ms,
    })
  const latest = data.results.at(-1)
  // A later pass from the same target means the skipped restart no longer matters.
  const skipped = data.results.some(
    (p, i) =>
      p.restart_skipped &&
      !data.results
        .slice(i + 1)
        .some((n) => n.target === p.target && n.outcome === 'pass'),
  )
  return (
    <section
      aria-labelledby="health-probe-strip"
      className="rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <h2 id="health-probe-strip" className="text-sm font-semibold">
          {t('healthPage.probeStrip.title')}
        </h2>
        {latest ? (
          <p className="text-xs text-muted-foreground">{label(latest)}</p>
        ) : null}
      </div>
      {skipped ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('healthPage.probeStrip.restartSkipped')}
        </p>
      ) : null}
      {data.results.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('healthPage.probeStrip.empty')}
        </p>
      ) : (
        <TooltipProvider>
          <ul className="mt-2 flex flex-wrap items-end gap-0.5">
            {data.results.map((p) => (
              <li key={`${p.at}-${p.target}-${p.kind}`}>
                <Tooltip>
                  <TooltipTrigger
                    aria-label={label(p)}
                    className="flex h-6 w-2 items-end rounded-sm focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    <span
                      className={cn('w-full rounded-sm', MARK[p.outcome])}
                    />
                  </TooltipTrigger>
                  <TooltipContent>{label(p)}</TooltipContent>
                </Tooltip>
              </li>
            ))}
          </ul>
        </TooltipProvider>
      )}
    </section>
  )
}

// ref: e755f65ff84d
