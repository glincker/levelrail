import { lazy, Suspense, useCallback, useState } from 'react'
import { BugGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { useCanWriteSensitive } from '@/hooks/useCanWriteSensitive'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { errorsPanelState } from '../../lib/appTabState'
import {
  DEFAULT_ERROR_STATUS,
  DEFAULT_ERROR_WINDOW,
  ERROR_STATUSES as STATUSES,
  ERROR_WINDOWS as WINDOWS,
  parseErrorsSearch,
  type ErrorsSearch,
} from '../../lib/errorsSearch'
import { useErrorIssues, useErrorTracking } from '../../queries/errorTracking'
import type { ErrorStatus } from '../../types/errorTracking'
import { ErrorIssueDetail } from './ErrorIssueDetail'
import { ErrorTrackingSetupCard } from './ErrorTrackingSetupCard'
import { SourceMapList } from './SourceMapList'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

const ErrorsBulkBar = lazy(() => import('./ErrorsBulkBar'))

type BadgeVariant = 'destructive' | 'warning' | 'info' | 'muted'

function levelVariant(level: string): BadgeVariant {
  if (level === 'fatal' || level === 'error') return 'destructive'
  if (level === 'warning') return 'warning'
  if (level === 'info') return 'info'
  return 'muted'
}

function statusVariant(status: ErrorStatus): 'success' | 'muted' | 'outline' {
  if (status === 'resolved') return 'success'
  if (status === 'ignored') return 'muted'
  return 'outline'
}

function whenNs(ns: number): string {
  return formatDateTime(new Date(ns / 1_000_000))
}

/** ErrorsPanel is the app's Errors section: setup, filters, issues, detail. */
export function ErrorsPanel({
  app,
  search,
  onSearch,
}: {
  app: string
  search?: ErrorsSearch
  onSearch?: (next: ErrorsSearch) => void
}) {
  const { t } = useTranslation('errors')
  const [local, setLocal] = useState<ErrorsSearch>({})
  const view = search ?? local
  const update = (patch: Partial<ErrorsSearch>) => {
    const next = parseErrorsSearch({ ...view, ...patch })
    if (onSearch) onSearch(next)
    else setLocal(next)
  }
  const status = view.status ?? DEFAULT_ERROR_STATUS
  const windowHours = view.window ?? DEFAULT_ERROR_WINDOW
  const query = view.q ?? ''
  const selected = view.issue ?? null
  const tracking = useErrorTracking(app)
  const list = useErrorIssues(app, {
    status,
    sinceHours: Number(windowHours),
  })

  const panel = errorsPanelState({
    trackingLoading: tracking.isPending,
    trackingOn: tracking.data?.enabled ?? false,
    listLoading: list.isPending,
    issueCount: list.data?.length ?? 0,
    filtersChanged:
      status !== DEFAULT_ERROR_STATUS || windowHours !== DEFAULT_ERROR_WINDOW,
  })
  const needle = query.trim().toLowerCase()
  const issues = (list.data ?? []).filter(
    (i) => i.fingerprint === selected || i.title.toLowerCase().includes(needle),
  )

  // Ticks belong to one app, filter and search, so a hidden group is never changed.
  const canWrite = useCanWriteSensitive()
  const scope = JSON.stringify([app, status, windowHours, needle])
  const [pick, setPick] = useState({ scope, ids: new Set<string>() })
  const listed = new Set(issues.map((i) => i.fingerprint))
  if (pick.scope !== scope) {
    setPick({ scope, ids: new Set() })
  } else if (list.data && [...pick.ids].some((id) => !listed.has(id))) {
    setPick({
      scope,
      ids: new Set([...pick.ids].filter((id) => listed.has(id))),
    })
  }
  const ticked = issues.filter((i) => pick.ids.has(i.fingerprint))
  const tick = (fingerprints: string[], on: boolean) => {
    setPick((p) => {
      const ids = new Set(p.ids)
      for (const id of fingerprints) {
        if (on) ids.add(id)
        else ids.delete(id)
      }
      return { ...p, ids }
    })
  }
  const settle = useCallback((fingerprints: string[]) => {
    setPick((p) => ({
      ...p,
      ids: new Set([...p.ids].filter((id) => !fingerprints.includes(id))),
    }))
  }, [])

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      <ErrorTrackingSetupCard app={app} />

      {panel === 'off' ? null : (
        <Card>
          <CardHeader className="gap-3">
            <CardTitle>{t('title')}</CardTitle>
            {panel === 'issues' ? (
              <div className="flex flex-wrap items-end gap-4">
                <label className="space-y-1 text-xs text-muted-foreground">
                  {t('filters.status')}
                  <Select
                    value={status}
                    onValueChange={(v) => {
                      update({ status: STATUSES.find((s) => s === v) })
                    }}
                  >
                    <SelectTrigger className="w-44">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {STATUSES.map((s) => (
                        <SelectItem key={s} value={s}>
                          {t(`filters.${s}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </label>
                <label className="space-y-1 text-xs text-muted-foreground">
                  {t('filters.window')}
                  <Select
                    value={windowHours}
                    onValueChange={(v) => {
                      update({ window: WINDOWS.find((w) => w === v) })
                    }}
                  >
                    <SelectTrigger className="w-44">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {WINDOWS.map((w) => (
                        <SelectItem key={w} value={w}>
                          {t(`filters.last${w}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </label>
                <label className="flex flex-col gap-1 text-xs text-muted-foreground">
                  {t('filters.search')}
                  <Input
                    type="search"
                    value={query}
                    className="w-56"
                    onChange={(e) => {
                      update({ q: e.target.value })
                    }}
                  />
                </label>
              </div>
            ) : null}
          </CardHeader>
          <CardContent className="space-y-3">
            {list.error ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {t('list.loadError', { message: list.error.message })}
                </AlertDescription>
              </Alert>
            ) : null}
            {list.isPending ? <ListSkeleton rows={5} /> : null}
            {list.data && list.data.length === 0 ? (
              <EmptyState
                compact
                icon={<BugGlassIcon className="size-5" />}
                title={t('list.emptyTitle')}
                description={t('list.empty')}
              />
            ) : null}
            {list.data && list.data.length > 0 && issues.length === 0 ? (
              <p className="text-sm text-muted-foreground" role="status">
                {t('list.noMatch')}
              </p>
            ) : null}
            <Suspense fallback={null}>
              <ErrorsBulkBar
                key={app}
                app={app}
                shown={issues.length}
                selected={ticked}
                canWrite={canWrite}
                onSelectAll={(on) => {
                  tick([...listed], on)
                }}
                onSettled={settle}
              />
            </Suspense>
            {issues.length > 0 ? (
              <ul className="divide-y divide-border">
                {issues.map((issue) => (
                  <li key={issue.fingerprint}>
                    <div className="flex items-start gap-2">
                      {canWrite ? (
                        <Checkbox
                          className="ml-2 mt-3"
                          aria-label={t('list.select', { title: issue.title })}
                          checked={pick.ids.has(issue.fingerprint)}
                          onCheckedChange={(on) => {
                            tick([issue.fingerprint], on)
                          }}
                        />
                      ) : null}
                      <button
                        type="button"
                        onClick={() => {
                          update({
                            issue:
                              selected === issue.fingerprint
                                ? undefined
                                : issue.fingerprint,
                          })
                        }}
                        aria-expanded={selected === issue.fingerprint}
                        className={cn(
                          'grid min-w-0 flex-1 grid-cols-1 items-center gap-2 px-2 py-2 text-left text-sm outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring sm:grid-cols-[minmax(0,1fr)_auto] sm:gap-4',
                          selected === issue.fingerprint && 'bg-muted/60',
                        )}
                      >
                        <span className="min-w-0">
                          <span className="block truncate font-medium text-foreground">
                            <ClipReveal text={issue.title} />
                            {issue.title}
                          </span>
                          <span className="block text-xs text-muted-foreground">
                            {t('list.firstSeen')} {whenNs(issue.first_seen_ns)}{' '}
                            · {t('list.lastSeen')} {whenNs(issue.last_seen_ns)}
                            {issue.last_release
                              ? ` · ${t('list.release', { release: issue.last_release })}`
                              : ''}
                            {issue.last_deploy_id
                              ? ` · ${t('list.deploy', { id: issue.last_deploy_id.slice(0, 8) })}`
                              : ''}
                          </span>
                        </span>
                        <span className="flex flex-wrap items-center gap-2 sm:justify-end">
                          <span className="text-xs tabular-nums text-muted-foreground">
                            {t('list.count', { count: issue.count })}
                          </span>
                          <Badge variant={levelVariant(issue.level)}>
                            {t(`level.${issue.level}`, {
                              defaultValue: issue.level,
                            })}
                          </Badge>
                          <Badge variant={statusVariant(issue.status)}>
                            {t(`filters.${issue.status}`)}
                          </Badge>
                          {issue.regressed ? (
                            <Badge variant="warning">
                              {t('list.regressed')}
                            </Badge>
                          ) : null}
                        </span>
                      </button>
                    </div>
                    {selected === issue.fingerprint ? (
                      <div className="px-2 pb-4 pt-2">
                        <ErrorIssueDetail
                          app={app}
                          fingerprint={issue.fingerprint}
                        />
                      </div>
                    ) : null}
                  </li>
                ))}
              </ul>
            ) : null}
          </CardContent>
        </Card>
      )}
      {panel === 'off' ? null : (
        <SourceMapList
          app={app}
          latestRelease={list.data?.find((i) => i.last_release)?.last_release}
        />
      )}
    </div>
  )
}
