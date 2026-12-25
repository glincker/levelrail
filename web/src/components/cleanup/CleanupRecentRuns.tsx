import { useTranslation } from 'react-i18next'
import { formatSize } from '../../lib/format'
import { formatRelative } from '../kit/formatRelative'
import { useCleanupRuns } from '../../queries/cleanup'
import type { CleanupRunFilters, CleanupTarget } from '../../types/cleanup'
import { UsageBar } from './UsageBar'
import { TruncatedText } from '@/components/ui/TruncatedText'

const REAL_RUNS: CleanupRunFilters = {
  target: '',
  since: '',
  until: '',
  kind: 'real',
  status: 'all',
}
const SHOWN = 6

/** What was removed lately, with bytes freed and when. */
export function CleanupRecentRuns({ targets }: { targets: CleanupTarget[] }) {
  const { t } = useTranslation('cleanup')
  const runs = useCleanupRuns(REAL_RUNS)
  const list = (runs.data?.pages[0]?.runs ?? []).slice(0, SHOWN)
  const max = Math.max(1, ...list.map((r) => r.bytes))
  const title = (id: string) => targets.find((x) => x.id === id)?.title ?? id
  return (
    <section
      aria-label={t('disk.recent.title')}
      className="rounded-lg border border-border bg-card"
    >
      <h2 className="border-b border-border px-3 py-2 text-sm font-medium sm:px-4">
        {t('disk.recent.title')}
      </h2>
      {runs.isError ? (
        <p role="alert" className="px-3 py-3 text-sm text-destructive sm:px-4">
          {t('history.loadError', { message: runs.error.message })}{' '}
          <button
            type="button"
            className="rounded-sm font-medium underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            onClick={() => {
              void runs.refetch()
            }}
          >
            {t('retry')}
          </button>
        </p>
      ) : list.length === 0 ? (
        <p className="px-3 py-3 text-sm text-muted-foreground sm:px-4">
          {runs.isPending ? t('disk.recent.loading') : t('disk.recent.empty')}
        </p>
      ) : (
        <ul className="divide-y divide-border">
          {list.map((r) => (
            <li
              key={r.id}
              className="grid grid-cols-[1fr_auto] items-center gap-x-3 gap-y-1 px-3 py-2 sm:px-4"
            >
              <TruncatedText
                as="p"
                text={title(r.target)}
                className="min-w-0 truncate text-sm text-foreground"
              />
              <p className="text-xs text-muted-foreground tabular-nums">
                {r.error
                  ? t('disk.recent.failed', {
                      when: formatRelative(r.started_at),
                    })
                  : t('disk.recent.row', {
                      size: formatSize(r.bytes),
                      when: formatRelative(r.started_at),
                    })}
              </p>
              {r.error ? (
                <p className="col-span-2 text-xs break-words text-destructive">
                  {r.error}
                </p>
              ) : null}
              <UsageBar
                className="col-span-2 h-1"
                label={formatSize(r.bytes)}
                segments={[
                  {
                    key: String(r.id),
                    percent: Math.max(
                      (r.bytes / max) * 100,
                      r.bytes > 0 ? 2 : 0,
                    ),
                    tone: r.error ? 'danger' : 'success',
                  },
                ]}
              />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

// ref: ce7474bb6471
