import { ExportCsvButton } from '../export/ExportCsvButton'
import { buildRows } from '../../lib/exportRows'
import { lazy, Suspense, useMemo, useState } from 'react'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { isDemoFinalError } from '@/lib/apiError'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon, HammerGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { EmptyState } from '@/components/ui/empty-state'
import { MetricTile, SkeletonList } from '@/components/kit'
import { PageBanner } from '../PageBanner'
import { LazyBuildsDiagram } from '../banners/LazyDiagrams'
import { PageTemplate } from '../shell/PageTemplate'
import { DeploymentsSectionTabs } from '../shell/SectionTabGroups'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useBuildCenter } from '../../queries/buildCenter'
import { PipelineCacheVolumesCard } from '../pipelineCacheVolumes/PipelineCacheVolumesCard'
import { BuildCachePanel } from './BuildCachePanel'
import { BuildsTable } from './BuildsTable'
import { BuildQueueBanner } from '../buildQueue/BuildQueueBanner'
import { ListKeyboardHint } from '../ListKeyboardHint'
import { FilterChips } from '../FilterChips'
import {
  matchesBuildQuery,
  matchesBuildStatus,
  parseBuildStatusFilter,
  type BuildStatusFilter,
} from './buildFormat'
import { useListKeyboard } from '../../hooks/useListKeyboard'

const buildsRoute = getRouteApi('/builds')
const SavedViewsMenu = lazy(() => import('../SavedViewsMenu'))
const BuildCacheQuotaCard = lazy(() => import('./BuildCacheQuotaCard'))

export function BuildsPage() {
  const { t } = useTranslation('buildCenter')
  const { t: td } = useTranslation('deploys')
  const { t: tf } = useTranslation('uiShared')
  const search = buildsRoute.useSearch()
  const statusFilter = parseBuildStatusFilter(search.status)
  const query = search.q ?? ''
  const navigate = buildsRoute.useNavigate()
  const setStatusFilter = (next: BuildStatusFilter | undefined) => {
    void navigate({
      search: (prev) => ({ ...prev, status: next }),
      replace: true,
    })
  }
  const setQuery = (next: string) => {
    void navigate({
      search: (prev) => ({ ...prev, q: next || undefined }),
      replace: true,
    })
  }
  const clearFilters = () => {
    void navigate({ search: {}, replace: true })
  }
  const toggleStatus = (next: BuildStatusFilter) => {
    setStatusFilter(statusFilter === next ? undefined : next)
  }
  const [pruneOpen, setPruneOpen] = useState(false)
  const isRoot = useIsRoot()
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  const builds = useBuildCenter()
  const data = builds.data
  const isEmpty = data !== undefined && data.rows.length === 0
  const size = isEmpty ? 'hero' : 'compact'
  const cacheFull = data?.rows.some((r) => r.hint?.fix === 'prune_cache')
  const shownRows = useMemo(
    () =>
      (data?.rows ?? []).filter(
        (r) =>
          (!statusFilter || matchesBuildStatus(r.status, statusFilter)) &&
          matchesBuildQuery(r, query),
      ),
    [data, statusFilter, query],
  )
  const activeFilters = [
    ...(statusFilter
      ? [
          {
            id: 'status',
            label: tf('filterChips.status', {
              value: t(`status.${statusFilter}`),
            }),
            onRemove: () => {
              setStatusFilter(undefined)
            },
          },
        ]
      : []),
    ...(query
      ? [
          {
            id: 'q',
            label: t('search.chip', { value: query }),
            onRemove: () => {
              setQuery('')
            },
          },
        ]
      : []),
  ]

  return (
    <PageTemplate
      title={t('title')}
      description={t('subtitle')}
      width="wide"
      banner={
        <PageBanner
          icon={<HammerGlassIcon size="1.4em" />}
          titleKey="buildCenter:title"
          descriptionKey={
            isEmpty ? 'buildCenter:banner.description' : 'buildCenter:subtitle'
          }
          action={
            isRoot && !isEmpty ? (
              <Button
                size="sm"
                onClick={() => {
                  setPruneOpen(true)
                }}
              >
                <BroomGlassIcon size="1.4em" />
                {t('actions.freeCache')}
              </Button>
            ) : null
          }
          illustration={<LazyBuildsDiagram size={size} />}
          size={size}
        />
      }
    >
      {isEmpty ? null : <DeploymentsSectionTabs />}
      <div className="flex flex-col gap-6">
        <BuildQueueBanner />
        {builds.isPending ? <SkeletonList rows={6} /> : null}

        {builds.isError && isDemoFinalError(builds.error) ? (
          <DemoInstallState />
        ) : builds.isError ? (
          <Alert variant="destructive">
            <AlertTitle>{t('error.title')}</AlertTitle>
            <AlertDescription className="flex flex-wrap items-center gap-3">
              {builds.error.message}
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  void builds.refetch()
                }}
              >
                {t('retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}

        {cacheFull && isRoot ? (
          <Alert variant="destructive">
            <AlertTitle>{t('cacheFull.title')}</AlertTitle>
            <AlertDescription className="flex flex-wrap items-center gap-3">
              {t('cacheFull.description')}
              <Button
                size="sm"
                onClick={() => {
                  setPruneOpen(true)
                }}
              >
                {t('actions.freeCache')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}

        {isEmpty ? (
          <EmptyState
            compact
            icon={<HammerGlassIcon className="size-6" />}
            title={td('page.buildsEmpty')}
            action={
              <Button
                size="sm"
                render={<Link to="/apps/new" />}
                nativeButton={false}
              >
                {td('page.emptyAction')}
              </Button>
            }
          />
        ) : data ? (
          <>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              <MetricTile
                label={t('tiles.queued')}
                onClick={() => {
                  toggleStatus('queued')
                }}
                value={data.counts.queued}
                tone={data.counts.queued > 0 ? 'warning' : 'neutral'}
              />
              <MetricTile
                label={t('tiles.running')}
                onClick={() => {
                  toggleStatus('running')
                }}
                value={data.counts.running}
                tone={data.counts.running > 0 ? 'info' : 'neutral'}
              />
              <MetricTile
                label={t('tiles.finished')}
                value={data.counts.finished}
              />
              <MetricTile
                label={t('tiles.failed')}
                onClick={() => {
                  toggleStatus('failed')
                }}
                value={data.counts.failed}
                tone={data.counts.failed > 0 ? 'danger' : 'neutral'}
              />
            </div>

            <div className="flex flex-col gap-1 text-xs text-muted-foreground">
              <p>
                {t('limits.perNode', { count: data.max_concurrent_per_node })}
                {data.nodes.length > 0
                  ? ` ${data.nodes
                      .map((n) =>
                        t('limits.node', {
                          node: n.node === '' ? t('node.local') : n.node,
                          running: n.running,
                          waiting: n.waiting,
                        }),
                      )
                      .join(', ')}`
                  : ''}
              </p>
              <p>
                {t('platforms.target', { platform: data.platforms.host })}{' '}
                {data.platforms.multi_platform ? '' : t('platforms.singleOnly')}
              </p>
            </div>

            {
              <div ref={setListContainer} className="flex flex-col gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    type="search"
                    className="h-8 w-full sm:w-64"
                    aria-label={t('search.label')}
                    placeholder={t('search.placeholder')}
                    value={query}
                    onChange={(e) => {
                      setQuery(e.target.value)
                    }}
                  />
                  <div className="min-w-0 flex-1">
                    <FilterChips
                      filters={activeFilters}
                      shown={shownRows.length}
                      total={data.rows.length}
                      onClearAll={clearFilters}
                    />
                  </div>
                  <ExportCsvButton
                    filename="builds.csv"
                    disabled={shownRows.length === 0}
                    rows={() => buildRows(shownRows)}
                  />
                  <Suspense fallback={null}>
                    <SavedViewsMenu
                      list="builds"
                      current={{ status: statusFilter ?? '' }}
                      onApply={(f) => {
                        setStatusFilter(parseBuildStatusFilter(f.status))
                      }}
                    />
                  </Suspense>
                </div>
                <ListKeyboardHint open={hintOpen} onClose={closeHint} />
                {shownRows.length === 0 ? (
                  <p className="text-sm text-muted-foreground" role="status">
                    {t('search.none')}
                  </p>
                ) : (
                  <BuildsTable
                    rows={shownRows}
                    running={data.counts.running}
                    onFixCache={() => {
                      setPruneOpen(true)
                    }}
                  />
                )}
              </div>
            }
          </>
        ) : null}

        {isEmpty ? null : (
          <>
            <BuildCachePanel
              pruneOpen={pruneOpen}
              onPruneOpenChange={setPruneOpen}
            />
            <Suspense fallback={null}>
              <BuildCacheQuotaCard />
            </Suspense>
            <PipelineCacheVolumesCard />
          </>
        )}
      </div>
    </PageTemplate>
  )
}
