import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  GitPullRequestGlassIcon,
} from '@thesvg/ui-react'
import type { VariantProps } from 'class-variance-authority'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { RelativeTime } from '../kit'
import { useDomainUrl } from '../overview/useAppUrl'
import { pollUnlessMissing } from '../../lib/pollUnlessMissing'
import { previewsOverviewQueryOptions } from '../../queries/previewsOverview'
import type { PreviewEnvironmentStatus } from '../../types/previewEnvironment'

const VARIANT: Record<
  PreviewEnvironmentStatus,
  VariantProps<typeof badgeVariants>['variant']
> = {
  deploying: 'muted',
  active: 'success',
  failed: 'destructive',
  awaiting_approval: 'warning',
  limit_reached: 'muted',
}

/** Every open preview across the apps the caller can read. */
export function PreviewsOverview() {
  const { t } = useTranslation('previews')
  const toUrl = useDomainUrl()
  const query = useQuery({
    ...previewsOverviewQueryOptions(),
    refetchInterval: pollUnlessMissing(30_000),
  })

  if (query.isPending) return <Skeleton className="h-40 w-full" />
  if (query.isError) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{query.error.message}</AlertDescription>
      </Alert>
    )
  }
  const { previews, limits } = query.data
  return (
    <section aria-label={t('overview.title')} className="space-y-3">
      <p className="text-sm text-muted-foreground">
        {limits.max_total > 0
          ? t('overview.liveOfLimit', {
              live: limits.live_total,
              max: limits.max_total,
            })
          : t('overview.liveNoLimit', { live: limits.live_total })}
      </p>
      {previews.length === 0 ? (
        <EmptyState
          icon={<GitPullRequestGlassIcon size="1.4em" />}
          title={t('overview.emptyTitle')}
          description={t('overview.emptyDescription')}
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border bg-card">
          {previews.map((p) => (
            <li
              key={p.preview_app_id}
              className="flex flex-wrap items-center gap-x-4 gap-y-1 p-3 text-sm"
            >
              <Link
                to="/apps/$name/previews"
                params={{ name: p.app_name }}
                className="font-medium text-foreground hover:underline"
              >
                {t('overview.row', { app: p.app_name, number: p.pr_number })}
              </Link>
              <Badge variant={VARIANT[p.status]} className="rounded-full">
                {t(`overview.status.${p.status}`)}
              </Badge>
              <span className="min-w-0 font-mono text-xs break-all text-muted-foreground">
                {p.branch}
              </span>
              {p.domain ? (
                <a
                  href={toUrl(p.domain)}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex min-w-0 items-center gap-1 font-mono text-xs break-all hover:underline"
                >
                  {p.domain}
                  <ExternalLinkGlassIcon
                    className="size-4.5"
                    aria-hidden="true"
                  />
                </a>
              ) : null}
              {p.expires_at ? (
                <span className="text-xs text-muted-foreground">
                  {t('overview.expires')}{' '}
                  <RelativeTime at={p.expires_at} live />
                </span>
              ) : null}
              {p.status_reason ? (
                <span className="basis-full text-xs text-tone-warning">
                  {p.status_reason}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

// ref: 0f108e72cadb
