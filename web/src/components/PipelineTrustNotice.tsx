import { GitForkGlassIcon, ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { PipelineRun } from '../types/pipelines'
import { Summary } from '@/components/ui/summary'

const ISOLATED_REASONS = ['noSecrets', 'noSteps', 'hardened'] as const
const FORK_REASONS = ['noCache', 'offControlPlane'] as const

// Says how far a run is trusted, so a missing secret or failed step is explained.
export function PipelineTrustNotice({ run }: { run: PipelineRun }) {
  const { t } = useTranslation('pipelines')
  const fork = run.isolation === 'fork'
  const isPR = run.trigger === 'pull_request' || Boolean(run.pr_number)
  if (!run.isolation && !isPR) return null
  const reasons = run.isolation
    ? [...ISOLATED_REASONS, ...(fork ? FORK_REASONS : [])]
    : (['ownCache'] as const)
  const Icon = fork ? GitForkGlassIcon : ShieldAlertGlassIcon
  return (
    <section
      aria-label={t('trust.trustTitle')}
      className="rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <Icon className="size-5 text-muted-foreground" aria-hidden="true" />
        <h3 className="text-sm font-semibold text-foreground">
          {t('trust.trustTitle')}
        </h3>
        {fork ? <Badge variant="destructive">{t('trust.fork')}</Badge> : null}
        {isPR ? (
          <Badge variant="info">
            {run.pr_number
              ? t('trust.pr', { number: run.pr_number })
              : t('trust.prPlain')}
          </Badge>
        ) : null}
        {run.isolation ? (
          <Badge variant="warning">{t('trust.restricted')}</Badge>
        ) : (
          <Badge variant="muted">{t('trust.trusted')}</Badge>
        )}
      </div>
      <details className="mt-2 text-xs" open={Boolean(run.isolation)}>
        <Summary className="text-muted-foreground">{t('trust.why')}</Summary>
        <ul className="mt-1 grid list-disc gap-x-8 gap-y-1 pl-4 text-foreground lg:grid-cols-2">
          {reasons.map((key) => (
            <li key={key}>{t(`trust.${key}`)}</li>
          ))}
        </ul>
      </details>
    </section>
  )
}

export function PipelineRunTrustBadges({ run }: { run: PipelineRun }) {
  const { t } = useTranslation('pipelines')
  const isPR = run.trigger === 'pull_request' || Boolean(run.pr_number)
  return (
    <>
      {run.isolation === 'fork' ? (
        <Badge variant="destructive">{t('trust.fork')}</Badge>
      ) : null}
      {isPR ? (
        <Badge variant="info">
          {run.pr_number
            ? t('trust.pr', { number: run.pr_number })
            : t('trust.prPlain')}
        </Badge>
      ) : null}
      {run.isolation ? (
        <Badge variant="warning">{t('trust.restricted')}</Badge>
      ) : null}
    </>
  )
}

export function PipelinePrSecretsBadge() {
  const { t } = useTranslation('pipelines')
  return (
    <Badge variant="warning" title={t('trust.prBadgeTitle')}>
      {t('trust.prBadge')}
      <span className="sr-only">: {t('trust.prBadgeTitle')}</span>
    </Badge>
  )
}

// ref: 9c80045ec442
