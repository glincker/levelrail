import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  FunnelGlassIcon,
  GitCompareGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import type { DeployAttempt } from '../../types/deployAttempt'
import {
  type DeployKindFilter,
  type DeploySuggestion,
  type DeploySummary,
} from '../../lib/deployHistorySummary'
import { releaseLabel } from '../../lib/releaseLabel'
import { useBadRelease } from '../../queries/badRelease'
import { BuildTrendCard } from '../BuildTrendCard'
import { ReleaseRollback } from '../apps/ReleaseRollback'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { ImageSizeCard } from './ImageSizeCard'
import { DeployLogSearch } from './DeployLogSearch'

const KINDS: DeployKindFilter[] = ['all', 'failed', 'succeeded', 'rollbacks']

/** Success rate, last good deploy, filters and the compare actions above the deploy list. */
export function DeployHistoryStrip({
  appName,
  summary,
  kind,
  onKind,
  filtersOpen,
  onToggleFilters,
  compareSearch,
  selectedCount,
  onPreselect,
  onRollbackLastGood,
  rollbackBlocked,
}: {
  appName: string
  summary: DeploySummary
  kind: DeployKindFilter
  onKind: (k: DeployKindFilter) => void
  filtersOpen: boolean
  onToggleFilters: () => void
  compareSearch: { from: string; to: string } | null
  selectedCount: number
  onPreselect: (ids: [string, string]) => void
  onRollbackLastGood: (a: DeployAttempt) => void
  rollbackBlocked: boolean
}) {
  const { t } = useTranslation('common')
  const { t: tb } = useTranslation('badRelease')
  const { data: report, isFetching, refetch } = useBadRelease(appName)
  const { lastGood, successRate } = summary

  // The server's verdict wins over the guess drawn from the visible list.
  const found = report?.status === 'found' ? report : undefined
  const firstBad = found?.releases.find(
    (r) => r.deploy_id === found.first_bad_deploy_id,
  )
  const candidate = found?.rollback_candidate
  const fromReport: DeploySuggestion | undefined =
    firstBad && candidate
      ? {
          fromId: candidate.deploy_id,
          toId: firstBad.deploy_id,
          from: releaseLabel(candidate),
          to: releaseLabel(firstBad),
        }
      : undefined
  const suggestion = fromReport ?? summary.suggestion
  const none = t('deployHistory.strip.none')

  return (
    <div
      role="region"
      aria-label={t('deployHistory.strip.label')}
      className="space-y-1.5 text-sm"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
        <dl className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <div className="flex items-baseline gap-1.5">
            <dt className="text-xs text-muted-foreground">
              {t('deployHistory.strip.successRate')}
            </dt>
            <dd className="font-semibold tabular-nums">
              {successRate === null ? none : `${successRate}%`}
            </dd>
          </div>
          <div className="flex items-center gap-1.5">
            <dt className="text-xs text-muted-foreground">
              {t('deployHistory.strip.lastGood')}
            </dt>
            <dd className="flex items-center gap-1.5">
              {lastGood ? (
                <>
                  <span className="font-mono text-xs">
                    {releaseLabel(lastGood)}
                  </span>
                  {lastGood.live ? (
                    <span className="text-xs text-muted-foreground">
                      {t('deployHistory.strip.live')}
                    </span>
                  ) : (
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={rollbackBlocked}
                      onClick={() => onRollbackLastGood(lastGood)}
                    >
                      {t('deployHistory.rollBack')}
                    </Button>
                  )}
                </>
              ) : (
                <span className="text-xs text-muted-foreground">{none}</span>
              )}
            </dd>
          </div>
        </dl>
        <div className="min-w-0 flex-1 basis-60">
          <BuildTrendCard appName={appName} />
        </div>
        <ImageSizeCard appName={appName} />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div
          role="group"
          aria-label={t('deployHistory.strip.filterLabel')}
          className="flex flex-wrap items-center gap-1"
        >
          {KINDS.map((k) => (
            <Button
              key={k}
              size="xs"
              variant={kind === k ? 'secondary' : 'ghost'}
              aria-pressed={kind === k}
              onClick={() => onKind(k)}
            >
              {t(`deployHistory.strip.kind.${k}`)}
            </Button>
          ))}
          <Button
            size="icon-xs"
            variant={filtersOpen ? 'secondary' : 'ghost'}
            aria-pressed={filtersOpen}
            aria-label={t('deployHistory.strip.moreFilters')}
            onClick={onToggleFilters}
          >
            <FunnelGlassIcon className="size-5" />
          </Button>
        </div>
        <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
          {suggestion ? (
            <Button
              size="xs"
              variant="outline"
              className="rounded-full"
              onClick={() => onPreselect([suggestion.fromId, suggestion.toId])}
            >
              <GitCompareGlassIcon
                className="size-5"
                data-icon="inline-start"
              />
              {t('deployHistory.strip.suggest', {
                from: suggestion.from,
                to: suggestion.to,
              })}
            </Button>
          ) : null}
          {report && !found ? (
            <span className="text-xs text-muted-foreground" role="status">
              {tb(`status.${report.status}`)}
            </span>
          ) : null}
          {candidate ? (
            <ReleaseRollback name={appName} candidate={candidate} />
          ) : null}
          <Button
            size="xs"
            variant="ghost"
            disabled={isFetching}
            onClick={() => {
              void refetch()
            }}
          >
            {isFetching ? (
              <LevelrailLoader size="row" decorative />
            ) : (
              <SearchGlassIcon className="size-5" data-icon="inline-start" />
            )}
            {t(
              report
                ? 'deployHistory.strip.analyzeAgain'
                : 'deployHistory.strip.analyze',
            )}
          </Button>
          <Tooltip>
            <TooltipTrigger
              render={
                compareSearch ? (
                  <Link
                    to="/apps/$name/deploys/compare"
                    params={{ name: appName }}
                    search={compareSearch}
                    className={buttonVariants({ size: 'xs' })}
                  />
                ) : (
                  <button
                    type="button"
                    aria-disabled="true"
                    className={cn(
                      buttonVariants({ size: 'xs', variant: 'outline' }),
                      'cursor-not-allowed opacity-50 hover:bg-transparent',
                    )}
                  />
                )
              }
            >
              <GitCompareGlassIcon
                className="size-5"
                data-icon="inline-start"
              />
              {t('deployHistory.strip.compare')}
            </TooltipTrigger>
            <TooltipContent>
              {t('deployHistory.strip.compareTip')}
            </TooltipContent>
          </Tooltip>
          {selectedCount === 1 ? (
            <span className="text-xs text-muted-foreground">
              {t('deployHistory.strip.pickOne')}
            </span>
          ) : null}
        </div>
      </div>
      <DeployLogSearch appName={appName} />
    </div>
  )
}

// ref: d3422e2d6aa8
