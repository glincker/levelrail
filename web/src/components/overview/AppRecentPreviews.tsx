import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RelativeTime } from '@/components/kit'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '../../lib/apiError'
import { buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { useGitSource } from '../../queries/gitSources'
import { usePreviewEnvironments } from '../../queries/previewEnvironments'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useDomainUrl } from './useAppUrl'
import { ClipReveal } from '@/components/ui/ClipReveal'

/** Newest previews shown on the overview. */
const SHOWN = 4

const DOT: Record<string, string> = {
  active: 'bg-success',
  deploying: 'bg-warning motion-safe:animate-pulse',
  failed: 'bg-destructive',
}

/** Latest preview environments with a calm empty line so the column never collapses. */
export function AppRecentPreviews({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('appOverview')
  const toUrl = useDomainUrl()
  const source = useGitSource(name)
  const offerSetup = !source.isLoading && !source.data?.preview_enabled
  const previews = usePreviewEnvironments(name)
  const rows = [...(previews.data ?? [])]
    .sort((a, b) => b.updated_at.localeCompare(a.updated_at))
    .slice(0, SHOWN)
  // A failed load is not "no previews". 403 and 501 hide the card.
  const failed = previews.isError && !previews.data
  if (
    failed &&
    previews.error instanceof ApiError &&
    (previews.error.status === 403 || previews.error.status === 501)
  )
    return null
  return (
    <Card size="sm" role="region" aria-labelledby="app-recent-previews-title">
      <CardContent className="space-y-1.5">
        <div className="flex items-center justify-between gap-2">
          <h2 id="app-recent-previews-title" className="text-sm font-semibold">
            {t('previews.title')}
          </h2>
          <Link
            to="/apps/$name/previews"
            params={{ name }}
            className="text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            {t('previews.all')}
          </Link>
        </div>
        {failed ? (
          <LoadError
            error={previews.error}
            onRetry={() => void previews.refetch()}
          />
        ) : rows.length === 0 ? (
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span>{t('previews.none')}</span>
            {offerSetup ? (
              <Link
                to="/apps/$name/source"
                params={{ name }}
                className={buttonVariants({ variant: 'outline', size: 'xs' })}
              >
                {t('previews.setup')}
              </Link>
            ) : null}
          </div>
        ) : (
          <ul className="divide-y divide-border">
            {rows.map((p) => (
              <li
                key={p.pr_number}
                className="flex min-w-0 items-center gap-2 py-1 text-xs"
              >
                <span
                  aria-hidden="true"
                  className={`size-2 shrink-0 rounded-full ${DOT[p.status] ?? 'bg-muted-foreground/50'}`}
                />
                {p.domain ? (
                  <a
                    href={toUrl(p.domain)}
                    target="_blank"
                    rel="noreferrer"
                    className="min-w-0 flex-1 truncate font-medium underline-offset-2 hover:underline focus-visible:underline"
                  >
                    <ClipReveal text={p.branch} />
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
                  <RelativeTime at={p.updated_at} />
                </span>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}
