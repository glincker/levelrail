import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '../../lib/apiError'
import { formatAge } from '../../lib/format'
import { usePagePreviews } from '../../queries/pagePreviews'
import { TruncatedText } from '@/components/ui/TruncatedText'

/** Newest previews shown on the overview. */
const SHOWN = 4

const DOT: Record<string, string> = {
  active: 'bg-success',
  deploying: 'bg-warning motion-safe:animate-pulse',
  failed: 'bg-destructive',
}

/** Latest preview of each branch, with a calm empty line so the column never collapses. */
export function SiteRecentPreviews({
  name,
  onConnectGit,
}: Readonly<{ name: string; onConnectGit: () => void }>) {
  const { t } = useTranslation('pagesSites')
  const previews = usePagePreviews(name)
  const rows = (previews.data ?? []).slice(0, SHOWN)
  // A failed load is not "no previews". 403 and 501 hide the card.
  const failed = previews.isError && !previews.data
  if (
    failed &&
    previews.error instanceof ApiError &&
    (previews.error.status === 403 || previews.error.status === 501)
  )
    return null
  return (
    <section
      aria-labelledby="pages-recent-previews-title"
      className="space-y-1.5 rounded-lg border border-border bg-card p-3"
    >
      <h2 id="pages-recent-previews-title" className="text-sm font-semibold">
        {t('overview.previews.title')}
      </h2>
      {failed ? (
        <LoadError
          error={previews.error}
          onRetry={() => void previews.refetch()}
        />
      ) : rows.length === 0 ? (
        <EmptyState
          compact
          className="flex-wrap py-3"
          icon={<GlobeGlassIcon className="size-4" />}
          title={t('overview.previews.none')}
          action={
            <Button size="xs" variant="outline" onClick={onConnectGit}>
              {t('success.chip.git')}
            </Button>
          }
        />
      ) : (
        <ul className="divide-y divide-border">
          {rows.map((p) => (
            <li
              key={p.site}
              className="flex min-w-0 items-center gap-2 py-1 text-xs"
            >
              <span
                aria-hidden="true"
                className={`size-2 shrink-0 rounded-full ${DOT[p.status] ?? 'bg-muted-foreground/50'}`}
              />
              {p.url ? (
                <a
                  href={p.url}
                  target="_blank"
                  rel="noreferrer"
                  className="min-w-0 flex-1 truncate font-medium underline-offset-2 hover:underline focus-visible:underline"
                >
                  {p.branch}
                </a>
              ) : (
                <TruncatedText
                  as="span"
                  text={p.branch}
                  className="min-w-0 flex-1 truncate font-medium"
                />
              )}
              <span className="shrink-0 text-muted-foreground">
                {formatAge(p.updated_at)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
