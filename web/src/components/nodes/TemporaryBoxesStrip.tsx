import { useQueries, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { apiRequest } from '@/lib/apiRequest'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  instaboxAccountsOptions,
  type InstaboxBoxList,
} from '../../queries/instabox'

const STALE_MS = 60_000

// Sandbox boxes are not nodes, so they stay out of the node list and counts.
export default function TemporaryBoxesStrip() {
  const { t } = useTranslation('nodes')
  const isRoot = useIsRoot()
  const accounts = useQuery({
    ...instaboxAccountsOptions(),
    enabled: isRoot,
    retry: false,
  })
  const lists = useQueries({
    queries: (isRoot ? (accounts.data ?? []) : []).map((account) => ({
      // Same key as the hub, so creating or deleting a box there refreshes this.
      queryKey: ['instabox', 'boxes', account.id],
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        apiRequest<InstaboxBoxList>(
          `/api/v1/sandbox/accounts/${encodeURIComponent(account.id)}/boxes`,
          { signal, fallbackMessage: 'failed to load boxes' },
        ),
      staleTime: STALE_MS,
      retry: false,
    })),
  })
  // A partial answer would undercount, so any failure hides the strip.
  if (!isRoot || accounts.isError || lists.some((l) => l.isError || !l.data)) {
    return null
  }
  // A paused box still holds a slot and a delete time.
  const boxes = lists.flatMap((l) => l.data?.boxes ?? [])
  const running = boxes.filter((b) => b.state === 'running')
  const paused = boxes.filter((b) => b.state === 'paused')
  const live = [...running, ...paused]
  if (live.length === 0) return null
  const nearest = live
    .map((b) => b.delete_at)
    .filter((at) => !Number.isNaN(Date.parse(at)))
    .sort((a, b) => Date.parse(a) - Date.parse(b))[0]

  return (
    <section
      aria-label={t('temporaryBoxes.title')}
      className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border bg-card px-4 py-2 text-sm"
    >
      <h2 className="font-medium">{t('temporaryBoxes.title')}</h2>
      {running.length > 0 ? (
        <span>{t('temporaryBoxes.count', { count: running.length })}</span>
      ) : null}
      {paused.length > 0 ? (
        <span>{t('temporaryBoxes.paused', { count: paused.length })}</span>
      ) : null}
      {nearest ? (
        <span
          className="text-muted-foreground"
          title={formatAbsoluteTime(nearest)}
        >
          {t('temporaryBoxes.expiry', { when: formatRelativeTime(nearest) })}
        </span>
      ) : null}
      <Link
        to="/hubs/instabox"
        className="ml-auto underline underline-offset-4"
      >
        {t('temporaryBoxes.open')}
      </Link>
    </section>
  )
}

// ref: 24b0929a0fc5
