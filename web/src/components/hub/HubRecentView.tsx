import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { SkeletonList } from '@/components/kit'
import { useHub } from '../../queries/hub'
import {
  filterByStatus,
  HUB_STATUS_BUCKETS,
  statusCounts,
} from '../../lib/hubView'
import type { HubSearch } from '../../lib/hubSearch'
import { HubError } from './HubError'
import { HubFilterBar } from './HubFilters'
import { HubNodes } from './HubNodes'
import { HubRunRow } from './HubRunRow'
import { HubStatusChips } from './HubStatusChips'

export function HubRecentView({
  search,
  apps,
  onSearchChange,
}: Readonly<{
  search: HubSearch
  apps: readonly string[]
  onSearchChange: (next: HubSearch) => void
}>) {
  const { t } = useTranslation('hub')
  const filters = {
    app: search.app ?? '',
    kind: search.kind ?? '',
    status: '',
  }
  const bucket = HUB_STATUS_BUCKETS.find((b) => b === search.status) ?? ''
  const query = useHub(filters)
  const pages = query.data?.pages
  const allRuns = useMemo(
    () => pages?.flatMap((p) => p.runs ?? []) ?? [],
    [pages],
  )
  const counts = useMemo(() => statusCounts(allRuns), [allRuns])
  const runs = useMemo(() => filterByStatus(allRuns, bucket), [allRuns, bucket])
  const nodes = useMemo(() => pages?.[0]?.nodes ?? [], [pages])
  const nodeById = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes])
  const unfiltered = filters.app === '' && filters.kind === '' && bucket === ''
  const clear = () => {
    onSearchChange({ view: 'recent' })
  }

  let body
  if (query.isPending) {
    body = <SkeletonList rows={5} />
  } else if (query.isError) {
    body = (
      <HubError
        message={query.error.message}
        onRetry={() => {
          void query.refetch()
        }}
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
            <Button variant="outline" onClick={clear}>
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
    <>
      <HubFilterBar
        filters={filters}
        apps={apps}
        onChange={(f) => {
          onSearchChange({
            ...search,
            app: f.app || undefined,
            kind: f.kind || undefined,
          })
        }}
      />
      {query.isSuccess ? (
        <HubStatusChips
          value={bucket}
          counts={counts}
          total={allRuns.length}
          onChange={(status) => {
            onSearchChange({ ...search, status: status || undefined })
          }}
        />
      ) : null}
      {query.isSuccess ? <HubNodes nodes={nodes} /> : null}
      {body}
    </>
  )
}

// ref: f815f27b0c4e
