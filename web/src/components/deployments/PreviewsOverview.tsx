import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  GitPullRequestGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { CopyButton } from '@/components/ui/copy-button'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { RelativeTime } from '../kit'
import { useDomainUrl } from '../overview/useAppUrl'
import { pollUnlessMissing } from '../../lib/pollUnlessMissing'
import { previewsOverviewQueryOptions } from '../../queries/previewsOverview'
import { previewStateOf } from '../../lib/previewState'
import { PreviewMailLink } from '../PreviewMailLink'
import { PreviewLogsLink } from '../PreviewLogsLink'
import { PreviewRunControls } from '../PreviewRunControls'
import { PreviewRemovalRetry } from '../PreviewRemovalRetry'
import { PreviewStateBadge } from '../PreviewStateBadge'
import { PreviewGroups } from './PreviewGroups'
import { PreviewBudgetEditor } from './PreviewBudgetEditor'

const PreviewsBulkBar = lazy(() => import('./PreviewsBulkBar'))

/** Every open preview across the apps the caller can read. */
export function PreviewsOverview() {
  const { t } = useTranslation('previews')
  const { t: tc } = useTranslation('common')
  const toUrl = useDomainUrl()
  const query = useQuery({
    ...previewsOverviewQueryOptions(),
    refetchInterval: pollUnlessMissing(30_000),
  })
  const [ticked, setTicked] = useState<Set<string>>(() => new Set())
  // Ticks of rows that left the list drop, so a recreated preview starts unticked.
  if (query.data && ticked.size > 0) {
    const listed = new Set(query.data.previews.map((p) => p.preview_app_id))
    const kept = [...ticked].filter((id) => listed.has(id))
    if (kept.length < ticked.size) setTicked(new Set(kept))
  }

  if (query.isPending) return <Skeleton className="h-40 w-full" />
  // A failed refresh keeps the list, so a running bulk action is not unmounted.
  if (query.isError && !query.data) {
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
      {limits.budget_memory_mib ? (
        <p className="text-sm text-muted-foreground">
          {t('overview.budgetMemory', {
            used: limits.used_memory_mib ?? 0,
            budget: limits.budget_memory_mib,
          })}
        </p>
      ) : null}
      {limits.budget_cpu_millis ? (
        <p className="text-sm text-muted-foreground">
          {t('overview.budgetCpu', {
            used: limits.used_cpu_millis ?? 0,
            budget: limits.budget_cpu_millis,
          })}
        </p>
      ) : null}
      {limits.budget_memory_mib || limits.budget_cpu_millis ? (
        <Link
          to="/settings/security-runtime"
          className="text-sm underline underline-offset-4"
        >
          {t('overview.budgetChange')}
        </Link>
      ) : null}
      <PreviewBudgetEditor />
      {query.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{query.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <PreviewGroups />
      <Suspense fallback={null}>
        <PreviewsBulkBar
          previews={previews}
          ticked={ticked}
          onTickedChange={setTicked}
        />
      </Suspense>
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
              <Checkbox
                aria-label={t('overview.bulk.select', {
                  app: p.app_name,
                  number: p.pr_number,
                })}
                checked={ticked.has(p.preview_app_id)}
                onCheckedChange={(on) =>
                  setTicked((cur) => {
                    const next = new Set(cur)
                    if (on) next.add(p.preview_app_id)
                    else next.delete(p.preview_app_id)
                    return next
                  })
                }
              />
              <Link
                to="/apps/$name/previews"
                params={{ name: p.app_name }}
                className="font-medium text-foreground hover:underline"
              >
                {t('overview.row', { app: p.app_name, number: p.pr_number })}
              </Link>
              <PreviewStateBadge state={previewStateOf(p)} />
              {p.stopped && p.status !== 'active' ? (
                <Badge variant="muted" className="rounded-full">
                  {t('overview.bulk.stoppedBadge')}
                </Badge>
              ) : null}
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
              {p.domain ? (
                <CopyButton
                  value={toUrl(p.domain)}
                  variant="ghost"
                  aria-label={`${tc('codeBlock.copy')}: ${toUrl(p.domain)}`}
                />
              ) : null}
              {p.created_at ? (
                <span className="text-xs text-muted-foreground">
                  {t('age')} <RelativeTime at={p.created_at} live />
                </span>
              ) : null}
              {p.expires_at ? (
                <span className="text-xs text-muted-foreground">
                  {t('overview.expires')}{' '}
                  <RelativeTime at={p.expires_at} live />
                </span>
              ) : null}
              <PreviewMailLink preview={p} />
              {p.status === 'failed' && p.state !== 'removal_failed' ? (
                <PreviewLogsLink previewApp={p.preview_app_id} failed />
              ) : null}
              {(p.status === 'active' || p.status === 'failed') &&
              p.state !== 'removal_failed' ? (
                <PreviewRunControls
                  appName={p.app_name}
                  prNumber={p.pr_number}
                  stopped={p.stopped === true}
                />
              ) : null}
              {p.state === 'removal_failed' ? (
                <PreviewRemovalRetry preview={p} />
              ) : p.status_reason ? (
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
