import type { ReactNode } from 'react'
import { Display } from '@/components/ui/typography'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { StatusPill } from '@/components/kit'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { PageHero } from '@/components/ui/page-hero'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'
import { computeDeployStages } from '../../lib/deployStages'
import { ASLEEP_LABEL } from '../../lib/appStatus'
import { statusText } from '../../lib/statusText'
import { useAppAsleep } from '../../queries/appSleep'
import { deriveHeroStatus, phaseWords } from './heroStatus'
import { HeroActions } from './HeroActions'
import { pickHeroPrimary } from './heroPrimary'
import { ReleaseLine } from './ReleaseLine'
import { StaticDeployLine } from './StaticDeployLine'
import { TagChips } from './TagChips'
import { AutoUrlInfo } from './AutoUrlInfo'
import { UrlLine } from './UrlLine'
import { AppLiveBadge } from '../golive/GoLiveBadge'
import { AppHeaderBadges } from '../apps/AppHeaderBadges'
import type { DeployTab } from './DeploySheet'

export function OverviewHero({
  app,
  conditions,
  latestAttempt,
  attempts = [],
  url,
  attentionCount = 0,
  serverOutcome,
  onDeploy,
  gitMissing = false,
  isStatic = false,
  preview,
  statStrip,
  facts,
  recent,
  summary,
  domainCount = 0,
}: {
  app: AppDetail
  conditions: ReconcileCondition[]
  latestAttempt?: DeployAttempt
  attempts?: DeployAttempt[]
  url: string | null
  attentionCount?: number
  serverOutcome?: { outcome?: string; reason?: string }
  onDeploy: (tab: DeployTab) => void
  /** The git source query answered 404: offer the connect flow. */
  gitMissing?: boolean
  /** Static site: show the kind and a link to its Pages manager. */
  isStatic?: boolean
  /** Preview card shown top right from 900px, stacked below the identity block before. */
  preview?: ReactNode
  /** Static sites: stat strip shown under the summary in the left column. */
  statStrip?: ReactNode
  /** The hero's numbers, shown on its right. */
  facts?: ReactNode
  /** Static sites: recent deploys under the stat bar. */
  recent?: ReactNode
  /** Replaces the default summary row (the app overview passes its slim strip). */
  summary?: ReactNode
  domainCount?: number
}) {
  const { t: tp } = useTranslation('panelCopy')
  const { t } = useTranslation('common')
  const { t: tAccess } = useTranslation('appAccess')
  const { t: tApp } = useTranslation('appOverview')
  const { t: tRows } = useTranslation('appRows')
  useTranslation('statusText', { useSuspense: false })
  const asleep = useAppAsleep(app.name)
  const runningStage = latestAttempt
    ? computeDeployStages(latestAttempt, conditions, true).find(
        (s) => s.status === 'running',
      )
    : undefined
  const status = deriveHeroStatus({
    conditions,
    suspended: app.suspended,
    asleep,
    envDirty: app.env_dirty,
    deploying: runningStage !== undefined,
    deployPhase: phaseWords(runningStage?.key),
    latestAttemptStatus: latestAttempt?.status,
    serverOutcome,
  })

  const released =
    attempts.find(
      (a) => a.status === 'succeeded' && a.rollout_state === 'serving',
    ) ?? attempts.find((a) => a.status === 'succeeded')

  const primary = pickHeroPrimary({
    suspended: app.suspended,
    latestStatus: latestAttempt?.status,
  })

  return (
    <div
      className={
        preview
          ? 'grid items-start gap-4 @2xl:grid-cols-[minmax(0,1fr)_minmax(0,22rem)]'
          : undefined
      }
    >
      <div className="min-w-0 space-y-3">
        <PageHero stats={facts}>
          <div className="space-y-3">
            <section
              aria-label={t('overviewHero.stickyLabel')}
              className="flex flex-wrap items-center justify-between gap-2"
            >
              <div className="flex min-w-0 items-center gap-x-3">
                <Display
                  as="h1"
                  size="page"
                  className="line-clamp-2 min-w-0 wrap-anywhere"
                >
                  {app.name}
                </Display>
                <StatusPill
                  tone={status.tone}
                  label={
                    status.label === ASLEEP_LABEL
                      ? tRows('status.asleep')
                      : statusText(status.label)
                  }
                  live={status.live}
                  title={status.title}
                />
                {status.label === ASLEEP_LABEL ? null : (
                  <span className="max-sm:hidden">
                    <AppLiveBadge app={app.name} skipLocal={isStatic} />
                  </span>
                )}
                {runningStage && latestAttempt ? (
                  <Link
                    to="/apps/$name/deploys/$deployId/logs"
                    params={{ name: app.name, deployId: latestAttempt.id }}
                    className="text-xs whitespace-nowrap text-primary underline underline-offset-2 max-sm:hidden"
                  >
                    {tp('more.watchLive')}
                  </Link>
                ) : null}
              </div>
              <HeroActions
                app={app}
                url={url}
                onDeploy={onDeploy}
                primary={primary}
                gitMissing={gitMissing}
              />
            </section>
            {summary ?? (
              <section
                aria-label={tApp('appSummaryLabel')}
                className="flex flex-wrap items-center gap-x-3 gap-y-2 px-1"
              >
                <div className="flex min-w-0 items-center gap-0.5">
                  <UrlLine appName={app.name} url={url} />
                  <AutoUrlInfo appName={app.name} shown={url} />
                </div>
                {isStatic && domainCount === 0 ? (
                  <Link
                    to="/apps/$name/domains"
                    params={{ name: app.name }}
                    className={buttonVariants({ variant: 'ghost', size: 'sm' })}
                  >
                    <PlusGlassIcon size="1.2em" aria-hidden="true" />
                    {tApp('staticStrip.addDomain')}
                  </Link>
                ) : null}
                {isStatic ? (
                  <span className="flex items-center gap-2 text-xs">
                    <Badge variant="muted">{tAccess('static.badge')}</Badge>
                    <Link
                      to="/pages/$name"
                      params={{ name: app.name }}
                      className="text-primary underline underline-offset-2"
                    >
                      {tAccess('static.manage')}
                    </Link>
                  </span>
                ) : null}
                {isStatic ? (
                  <StaticDeployLine latest={released ?? latestAttempt} />
                ) : (
                  <ReleaseLine app={app} latest={released ?? latestAttempt} />
                )}
                <TagChips appName={app.name} tags={app.tags} />
                <AppHeaderBadges
                  app={app}
                  attentionCount={attentionCount}
                  isStatic={isStatic}
                />
              </section>
            )}
          </div>
        </PageHero>
        {statStrip}
        {recent}
      </div>
      {preview ? (
        <div className="min-w-0 max-w-sm @2xl:max-w-none">{preview}</div>
      ) : null}
    </div>
  )
}
