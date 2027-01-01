import { useMemo } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { deployAttemptsQueryOptions } from '../../../queries/deployAttempts'
import { parseLogsSearch } from '../../../lib/observabilitySearch'
import { LogsTab } from '../../../components/apps/tabs/LogsTab'
import { LogVolumeChart } from '../../../components/logsearch/LogVolumeChart'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
} from '../../../lib/timeRange'

// App-scoped logs section: a live-tailing terminal plus stored search, error
// signatures and the archive. Search filters and the time window live in the
// URL (`tab`, `q`, `level`, `container`, `stream`, `field`, `signature`,
// `from`, `to`) so a link from a metrics spike or a copied permalink
// reproduces the exact view.
export const Route = createFileRoute('/apps/$name/logs')({
  validateSearch: parseLogsSearch,
  // Not awaited: starts beside the layout loader instead of after the first render.
  loader: ({ context: { queryClient }, params: { name } }) => {
    void queryClient.prefetchQuery(deployAttemptsQueryOptions(name))
  },
  component: LogsSection,
})

function LogsSection() {
  const { name } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const { q = '', level = '', from, to } = search
  const volume = useMemo(() => {
    const fallback = resolveTimeRange(DEFAULT_TIME_RANGE_KEY, new Date())
    return {
      q,
      level,
      sources: ['app'],
      apps: [name],
      fromIso: from ?? fallback.from.toISOString(),
      toIso: to ?? fallback.to.toISOString(),
    }
  }, [name, q, level, from, to])
  const searching = (search.tab ?? (from ? 'search' : 'live')) === 'search'
  return (
    <div className="flex h-full flex-col gap-3">
      {searching ? (
        <LogVolumeChart
          params={volume}
          onSelect={(fromIso, toIso) => {
            void navigate({
              search: (prev) => ({
                ...prev,
                tab: 'search',
                from: fromIso,
                to: toIso,
              }),
              replace: true,
            })
          }}
        />
      ) : null}
      <div className="min-h-0 flex-1">
        <LogsTab
          name={name}
          search={search}
          onSearchChange={(next) => {
            void navigate({ search: next, replace: true })
          }}
        />
      </div>
    </div>
  )
}
