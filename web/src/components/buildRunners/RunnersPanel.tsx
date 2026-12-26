import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ServerGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Badge } from '@/components/ui/badge'
import { CardGrid, ObjectCardSkeleton } from '@/components/cards/ObjectCard'
import { useBuildRunners, useElasticPreview } from '../../queries/buildRunners'
import { dismissBanner, isBannerDismissed } from '@/lib/bannerDismissal'
import { RunnerCard } from './RunnerCard'
import { RunnerStrip } from './RunnerStrip'
import { FarmSummaryCard } from './FarmSummaryCard'
import { EnginesCard } from './EnginesCard'
import { useIsRoot } from '../../hooks/useIsRoot'

// Root-only and rarely changed, so it stays out of the deployments chunk.
const BuildOrderCard = lazy(() =>
  import('./BuildOrderCard').then((m) => ({ default: m.BuildOrderCard })),
)

const ADD_NODE_HINT_ID = 'deploys.add-build-node'

// A dry run only: nothing here creates or removes a runner.
export function ElasticPreviewCard() {
  const { t } = useTranslation('deploys')
  const [asked, setAsked] = useState(false)
  const preview = useElasticPreview(asked)
  const plan = preview.data
  const provisions = plan?.provisions ?? []
  const destroys = plan?.destroys ?? []
  const refusals = plan?.refusals ?? []
  return (
    <div className="space-y-2 rounded-lg border border-border p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium">{t('runners.elastic.title')}</h3>
        <Button
          variant="outline"
          size="sm"
          disabled={preview.isFetching}
          onClick={() => {
            if (asked) void preview.refetch()
            else setAsked(true)
          }}
        >
          {t('runners.elastic.preview')}
        </Button>
      </div>
      {preview.isError ? (
        <p role="alert" className="text-destructive">
          {preview.error.message}
        </p>
      ) : null}
      {plan ? (
        <div className="space-y-1">
          <p className="text-muted-foreground">
            {t('runners.elastic.planOnly')}
          </p>
          {plan.enabled ? null : <p>{t('runners.elastic.off')}</p>}
          {provisions.length + destroys.length + refusals.length === 0 ? (
            <p>{t('runners.elastic.nothing')}</p>
          ) : null}
          <ul className="space-y-1 text-xs">
            {provisions.map((p, n) => (
              <li key={`p${n}`}>
                {t('runners.elastic.start', {
                  size: p.size,
                  arch: p.arch,
                  region: p.region,
                  usd: p.monthly_usd.toFixed(2),
                })}
              </li>
            ))}
            {destroys.map((d) => (
              <li key={d.runner_id}>
                {t('runners.elastic.stop', {
                  id: d.runner_id,
                  reason: d.reason,
                })}
              </li>
            ))}
            {refusals.map((r) => (
              <li key={`${r.arch}${r.code}`}>
                {t('runners.elastic.refused', {
                  arch: r.arch,
                  reason: r.reason,
                })}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  )
}

// Where builds can run and how full each runner is; the control plane is always listed.
// Idle pages get a one-line strip, active pages the full cards.
export function RunnersPanel({
  compact = false,
}: Readonly<{ compact?: boolean }>) {
  const { t } = useTranslation('deploys')
  const { data, isPending, isError, refetch } = useBuildRunners()
  const runners = data?.runners ?? []
  const strategy = data?.strategy
  const [hintGone, setHintGone] = useState(() =>
    isBannerDismissed(ADD_NODE_HINT_ID),
  )
  const onlyControlPlane =
    runners.length > 0 && runners.every((r) => r.kind === 'control_plane')
  const multi = runners.length >= 2
  const isRoot = useIsRoot()
  const orderCard =
    isRoot && runners.length > 0 && (!compact || multi) ? (
      <Suspense fallback={null}>
        <BuildOrderCard />
      </Suspense>
    ) : null
  const enginesCard =
    data && runners.length > 0 && (!compact || multi) ? (
      <EnginesCard view={data} />
    ) : null
  const elasticCard =
    isRoot && runners.length > 0 && (!compact || multi) ? (
      <ElasticPreviewCard />
    ) : null
  const strategyLabel = (v: string) =>
    v === 'first'
      ? t('runners.strategies.first')
      : v === 'least_loaded'
        ? t('runners.strategies.least_loaded')
        : v === 'sticky_per_app'
          ? t('runners.strategies.sticky_per_app')
          : v

  const addNodeHint =
    onlyControlPlane && !hintGone ? (
      <span className="inline-flex items-center gap-1 text-xs">
        <Link
          to="/nodes"
          search={{ builds: 1 }}
          className="text-muted-foreground hover:text-foreground hover:underline"
        >
          {t('runners.addNodeLink')}
        </Link>
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={t('runners.dismissHint')}
          onClick={() => {
            dismissBanner(ADD_NODE_HINT_ID)
            setHintGone(true)
          }}
        >
          <XGlassIcon size="1.2em" aria-hidden="true" />
        </Button>
      </span>
    ) : null
  const strategyRow = multi ? (
    <>
      {strategy ? (
        <Badge variant="outline">
          {t('runners.strategy', { strategy: strategyLabel(strategy) })}
        </Badge>
      ) : null}
      <Link
        to="/settings/security-runtime"
        search={{ category: 'deploys' }}
        className="text-xs text-muted-foreground hover:text-foreground hover:underline"
      >
        {t('runners.changeStrategy')}
      </Link>
    </>
  ) : null

  if (compact && !isError) {
    if (isPending || runners.length === 0) return null
    return (
      <div className="space-y-3">
        <section
          aria-labelledby="runners-title"
          className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg bg-foreground/5 px-3 py-2"
        >
          <h2
            id="runners-title"
            className="text-xs font-semibold text-muted-foreground"
          >
            {t('runners.title')}
          </h2>
          <ul className="flex w-full min-w-0 flex-wrap items-center gap-x-4 gap-y-1 sm:w-auto sm:flex-1">
            {runners.map((r) => (
              <RunnerStrip key={r.id} runner={r} />
            ))}
          </ul>
          {strategyRow}
          {addNodeHint}
        </section>
        {orderCard}
        {enginesCard}
        {elasticCard}
      </div>
    )
  }

  return (
    <section aria-labelledby="runners-title" className="space-y-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2
          id="runners-title"
          className="text-sm font-semibold text-foreground"
        >
          {t('runners.title')}
        </h2>
        {strategyRow}
        {addNodeHint}
      </div>
      {isPending ? (
        <ObjectCardSkeleton count={2} footer={false} />
      ) : isError ? (
        <EmptyState
          kind="error"
          icon={<ServerGlassIcon className="size-5" />}
          title={t('runners.error.title')}
          description={t('runners.error.description')}
          action={
            <Button variant="outline" size="sm" onClick={() => void refetch()}>
              {t('runners.error.retry')}
            </Button>
          }
        />
      ) : runners.length > 0 ? (
        <>
          {orderCard}
          {enginesCard}
          <FarmSummaryCard />
          {elasticCard}
          <CardGrid min="md">
            {runners.map((r) => (
              <li key={r.id} className="flex">
                <RunnerCard runner={r} />
              </li>
            ))}
          </CardGrid>
        </>
      ) : null}
    </section>
  )
}
