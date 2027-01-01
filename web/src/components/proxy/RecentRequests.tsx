// The last requests the proxy served, for one hostname or all of them.
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { formatTime } from '@/lib/formatDate'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { apiRequest } from '../../lib/apiRequest'
import type { AccessSearchPage } from '../../queries/accessLogSearch'
import type { RouteRow } from './proxyModel'
import { ClipReveal } from '@/components/ui/ClipReveal'

const LIMIT = 20
// Not a legal hostname, so it cannot collide with a route.
const ALL = '*'

export function RecentRequests({
  rows,
  host,
  onHost,
}: {
  rows: RouteRow[]
  host: string
  onHost: (host: string) => void
}) {
  const { t } = useTranslation('proxyPage')
  const titleId = useId()
  const log = useQuery({
    queryKey: ['access-search', 'proxy-page', host],
    queryFn: ({ signal }) => {
      const q = new URLSearchParams({ limit: String(LIMIT) })
      if (host) q.set('host', host)
      return apiRequest<AccessSearchPage>(`/api/v1/logs/access?${q}`, {
        fallbackMessage: 'search requests failed',
        signal,
      })
    },
  })
  const records = log.data?.records ?? []
  // The server records app routes only, so an empty list can be permanent.
  const unrecorded = host
    ? rows.some((r) => r.domain === host && r.type !== 'app')
    : rows.length > 0 && !rows.some((r) => r.type === 'app')

  return (
    <section
      aria-labelledby={`${titleId}-title`}
      className="space-y-3 rounded-xl bg-card p-4 shadow-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 id={`${titleId}-title`} className="mr-auto text-base font-semibold">
          {t('logs.title')}
        </h2>
        <Select
          value={host || ALL}
          onValueChange={(v) => onHost(v === ALL ? '' : String(v))}
        >
          <SelectTrigger
            size="sm"
            aria-label={t('routes.domain')}
            className="max-w-full font-mono"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>{t('logs.allDomains')}</SelectItem>
            {rows
              .filter((r) => !r.domain.startsWith('*'))
              .map((r) => (
                <SelectItem key={r.domain} value={r.domain}>
                  {r.domain}
                </SelectItem>
              ))}
          </SelectContent>
        </Select>
        <Button
          size="sm"
          variant="outline"
          disabled={log.isFetching}
          onClick={() => void log.refetch()}
        >
          {t('logs.refresh')}
        </Button>
      </div>
      <div aria-live="polite">
        {log.isPending ? (
          <Skeleton className="h-24 w-full" />
        ) : log.isError ? (
          <p className="text-sm text-destructive">{t('logs.failed')}</p>
        ) : records.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t(unrecorded ? 'logs.appsOnly' : 'logs.empty')}
          </p>
        ) : (
          <ul className="max-h-72 divide-y divide-border overflow-y-auto">
            {records.map((r, i) => (
              <li
                key={`${r.time}-${i}`}
                className="flex items-center gap-3 py-1.5 font-mono text-xs"
              >
                <time dateTime={r.time} className="text-muted-foreground">
                  {formatTime(r.time)}
                </time>
                <span
                  className={cn(
                    'font-semibold',
                    r.status >= 500
                      ? 'text-tone-danger'
                      : r.status >= 400
                        ? 'text-tone-warning'
                        : 'text-tone-success',
                  )}
                >
                  {r.status}
                </span>
                <span className="min-w-0 flex-1 truncate">
                  <ClipReveal
                    text={`${r.method} ${host ? '' : r.host}${r.path}`}
                  />
                  {r.method} {host ? '' : r.host}
                  {r.path}
                </span>
                <span className="text-muted-foreground tabular-nums">
                  {Math.round(r.duration_ms)} ms
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}

// ref: 96433cd850d2
