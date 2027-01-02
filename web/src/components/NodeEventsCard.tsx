import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatAge } from '../lib/format'
import { useNodeEvents } from '../queries/nodes'
import { LoadError } from './LoadError'
import type { NodeStatus } from '../types/nodeDetail'
import { formatDateTime } from '@/lib/formatDate'

const STATUS_VARIANT: Record<NodeStatus, 'success' | 'destructive' | 'muted'> =
  {
    online: 'success',
    offline: 'destructive',
    pending: 'muted',
    cordoned: 'muted',
  }

export function NodeEventsCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation(['nodeFailures', 'nodes'])
  const {
    data,
    isPending,
    isError,
    error,
    refetch,
    hasNextPage,
    fetchNextPage,
    isFetchingNextPage,
    isFetchNextPageError,
  } = useNodeEvents(nodeId)
  // Move focus to the first older event: the load button can disable or vanish.
  const listRef = useRef<HTMLUListElement>(null)
  const anchorRef = useRef<number | null>(null)
  useEffect(() => {
    const index = anchorRef.current
    if (index === null || !data || data.length <= index) return
    anchorRef.current = null
    const item = listRef.current?.children[index]
    if (item instanceof HTMLElement) item.focus()
  }, [data])

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('connections.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        {isPending ? (
          <div
            role="status"
            aria-label={t('connections.loading')}
            className="h-16 animate-pulse rounded bg-muted motion-reduce:animate-none"
          />
        ) : isError && !data ? (
          <LoadError
            title={t('connections.unavailable')}
            error={error}
            onRetry={() => void refetch()}
          />
        ) : data.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('connections.empty')}
          </p>
        ) : (
          <ul ref={listRef} className="space-y-2">
            {data.map((event, i) => (
              <li
                key={`${event.created_at}-${event.to_status}-${i}`}
                tabIndex={-1}
                className="flex flex-wrap items-center gap-2 rounded-sm text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              >
                <Badge variant={STATUS_VARIANT[event.from_status]}>
                  {t(`nodes:status.${event.from_status}`)}
                </Badge>
                <span>{t('connections.to')}</span>
                <Badge variant={STATUS_VARIANT[event.to_status]}>
                  {t(`nodes:status.${event.to_status}`)}
                </Badge>
                <span
                  className="text-xs text-muted-foreground"
                  title={formatDateTime(new Date(event.created_at))}
                >
                  {formatAge(event.created_at)}
                </span>
              </li>
            ))}
          </ul>
        )}
        {isFetchNextPageError ? (
          <p role="alert" className="mt-2 text-sm text-muted-foreground">
            {t('history.loadFailed')}
          </p>
        ) : null}
        {hasNextPage ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="mt-2"
            disabled={isFetchingNextPage}
            onClick={() => {
              anchorRef.current = data?.length ?? null
              void fetchNextPage()
            }}
          >
            {t('history.loadOlder')}
          </Button>
        ) : null}
      </CardContent>
    </Card>
  )
}
