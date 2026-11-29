import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { SkeletonList } from '@/components/kit'
import { PageTemplate } from '../shell/PageTemplate'
import { DeploymentsSectionTabs } from '../shell/SectionTabGroups'
import { useAppListOptional } from '../../queries/apps'
import { EMPTY_HUB_FILTERS, useHub, type HubFilters } from '../../queries/hub'
import {
  filterByStatus,
  statusCounts,
  type HubStatusBucket,
} from '../../lib/hubView'
import { HubFilterBar } from './HubFilters'
import { HubNodes } from './HubNodes'
import { HubRunRow } from './HubRunRow'
import { HubStatusChips } from './HubStatusChips'

export function HubPage() {
  const { t } = useTranslation('hub')
  const [filters, setFilters] = useState<HubFilters>(EMPTY_HUB_FILTERS)
  const [bucket, setBucket] = useState<HubStatusBucket | ''>('')
  const query = useHub(filters)
  const apps = useAppListOptional().data

  const pages = query.data?.pages
  const allRuns = useMemo(
    () => pages?.flatMap((p) => p.runs ?? []) ?? [],
    [pages],
  )
  const counts = useMemo(() => statusCounts(allRuns), [allRuns])
  const runs = useMemo(() => filterByStatus(allRuns, bucket), [allRuns, bucket])
  const nodes = useMemo(() => pages?.[0]?.nodes ?? [], [pages])
  const nodeById = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes])
  const appNames = useMemo(() => {
    const names = new Set((apps ?? []).map((a) => a.name))
    if (filters.app) names.add(filters.app)
    return [...names].sort()
  }, [apps, filters.app])
  const unfiltered = filters.app === '' && filters.kind === '' && bucket === ''

  let body
  if (query.isPending) {
    body = <SkeletonList rows={5} />
  } else if (query.isError) {
    body = (
      <EmptyState
        icon={
          <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
        }
        title={t('error.title')}
        description={query.error.message}
        action={
          <Button
            variant="outline"
            onClick={() => {
              void query.refetch()
            }}
          >
            {t('retry')}
          </Button>
        }
      />
    )
  } else if (runs.length === 0) {
    body = (
      <EmptyState
        icon={<RocketGlassIcon size="1.4em" />}
        title={unfiltered ? t('empty.title') : t('empty.noMatch')}
        description={
          unfiltered ? t('empty.description') : t('empty.noMatchHint')
        }
        action={
          unfiltered ? undefined : (
            <Button
              variant="outline"
              onClick={() => {
                setFilters(EMPTY_HUB_FILTERS)
                setBucket('')
              }}
            >
              {t('filters.clear')}
            </Button>
          )
        }
      />
    )
  } else {
    body = (
      <section aria-label={t('runs.title')} className="flex flex-col gap-2">
        <h2 className="text-sm font-semibold">{t('runs.title')}</h2>
        <ul className="rounded-lg border border-border bg-card">
          {runs.map((r) => (
            <HubRunRow key={`${r.kind}:${r.id}`} run={r} nodes={nodeById} />
          ))}
        </ul>
        {query.hasNextPage ? (
          <div className="flex justify-center">
            <Button
              variant="outline"
              size="sm"
              disabled={query.isFetchingNextPage}
              onClick={() => {
                void query.fetchNextPage()
              }}
            >
              {t('loadMore')}
            </Button>
          </div>
        ) : null}
      </section>
    )
  }

  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      width="wide"
    >
      <DeploymentsSectionTabs />
      <div className="flex flex-col gap-4">
        <HubFilterBar filters={filters} apps={appNames} onChange={setFilters} />
        {query.isSuccess ? (
          <HubStatusChips
            value={bucket}
            counts={counts}
            total={allRuns.length}
            onChange={setBucket}
          />
        ) : null}
        {query.isSuccess ? <HubNodes nodes={nodes} /> : null}
        {body}
      </div>
    </PageTemplate>
  )
}
