import { createFileRoute } from '@tanstack/react-router'
import { Input } from '@/components/ui/input'
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import { useQuery, useSuspenseQuery } from '@tanstack/react-query'
import {
  DownloadGlassIcon,
  RestoreGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '../../components/ui/button'
import {
  fetchAuditLogCsvAll,
  auditLogQueryOptions,
  fetchAuditLog,
  type AuditLogEntry,
} from '../../queries/auditLog'
import {
  isAuditRange,
  sinceForRange,
  type AuditRange,
  boundsForDays,
  isDay,
  linkFilterSearch,
} from '../../lib/auditRange'
import { TableSkeleton } from '../../components/ui/table-skeleton'
import { PurgeAuditLogDialog } from '../../components/PurgeAuditLogDialog'
import { AuditIntegrityBadge } from '../../components/AuditIntegrityBadge'
import { AuditAnchorCard } from '../../components/AuditAnchorCard'
import { AuditLogTable } from '../../components/AuditLogTable'
import { AuditFilterBar } from '../../components/audit/AuditFilterBar'
import { AuditVerifySheet } from '../../components/audit/AuditVerifySheet'
import { AuditClientChips } from '../../components/audit/AuditClientChips'
import { AgentFilterChips } from '../../components/AgentFilterChips'
import { collectAgentNames } from '../../lib/agentNames'
import { saveCsvText } from '../../lib/csvExport'
import { tokenListQueryOptions } from '../../queries/tokens'
import { domainsQueryOptions } from '../../queries/domains'
import { EmptyState } from '../../components/ui/empty-state'
import { PageHeader } from '@/components/shell/PageHeader'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { LoadError } from '@/components/LoadError'

const AgentActivityPanel = lazy(
  () => import('../../components/audit/AgentActivityPanel'),
)

// The audit log's shared event family for CLI device logins.
const DEVICE_LOGIN_ACTION = 'device_login'

const AUDIT_PAGE_SIZE = 50
const SEARCH_DEBOUNCE_MS = 300

// AbilityRoot-gated (GET /api/v1/audit-log): who changed what, across
// every session and API token. Same sensitivity tier as the node and
// GitHub App settings pages, not an ordinary read like Users.
export const Route = createFileRoute('/settings/audit-log')({
  validateSearch: (
    search: Record<string, unknown>,
  ): {
    agent?: string
    agent_id?: string
    action?: string
    path?: string
    range?: AuditRange
    from?: string
    to?: string
    actor?: string
    method?: string
    q?: string
    failed?: boolean
    client?: string
    view?: 'agents'
  } => ({
    ...(search.view === 'agents' ? { view: 'agents' as const } : {}),
    ...(typeof search.q === 'string' && search.q !== '' ? { q: search.q } : {}),
    ...(search.failed === true ? { failed: true } : {}),
    ...(typeof search.client === 'string' && search.client !== ''
      ? { client: search.client }
      : {}),
    ...(isAuditRange(search.range) ? { range: search.range } : {}),
    ...(isDay(search.from) ? { from: search.from } : {}),
    ...(isDay(search.to) ? { to: search.to } : {}),
    ...(typeof search.actor === 'string' && search.actor !== ''
      ? { actor: search.actor }
      : {}),
    ...(typeof search.method === 'string' && search.method !== ''
      ? { method: search.method }
      : {}),
    ...(typeof search.agent === 'string' && search.agent !== ''
      ? { agent: search.agent }
      : {}),
    ...(typeof search.agent_id === 'string' && search.agent_id !== ''
      ? { agent_id: search.agent_id }
      : {}),
    ...(typeof search.action === 'string' && search.action !== ''
      ? { action: search.action }
      : {}),
    ...(typeof search.path === 'string' && search.path !== ''
      ? { path: search.path }
      : {}),
  }),
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(auditLogQueryOptions()),
  component: AuditLogSettingsPage,
  pendingComponent: AuditLogSettingsPending,
})

// Pages the CSV export until every matching row is fetched, then saves it as
// one file, so the button matches the CLI export instead of the first page.
function ExportAuditLogLink(props: {
  since?: string
  until?: string
  actor?: string
  method?: string
  clientKind?: string
  search?: string
  failedOnly?: boolean
  agent?: string
  agentId?: string
  action?: string
  path?: string
}) {
  const { t } = useTranslation('auditLog')
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const run = async () => {
    setBusy(true)
    setFailed(false)
    try {
      const csv = await fetchAuditLogCsvAll(props)
      saveCsvText('audit-log.csv', csv)
    } catch {
      setFailed(true)
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={busy}
        onClick={() => {
          void run()
        }}
      >
        <DownloadGlassIcon className="size-5" aria-hidden="true" />
        {busy ? t('filters.exporting') : t('filters.exportCsv')}
      </Button>
      {failed ? (
        <span role="alert" className="text-sm text-destructive">
          {t('filters.exportFailed')}
        </span>
      ) : null}
    </>
  )
}

function AuditLogSettingsPage() {
  const { t } = useTranslation('auditLog')
  const { data: initial } = useSuspenseQuery(auditLogQueryOptions())
  const [entries, setEntries] = useState<AuditLogEntry[]>(initial)
  const [loadingMore, setLoadingMore] = useState(false)
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null)
  const {
    q: queryFromLink,
    failed: failedFromLink,
    client: clientFromLink,
    view: viewFromLink,
  } = Route.useSearch()
  const [activeClientKind, setClientKind] = useState(clientFromLink)
  const [filterLoading, setFilterLoading] = useState(false)
  // Set when the rows on screen do not match the filters, so they are hidden.
  const [filterError, setFilterError] = useState<unknown>(null)
  const [retryCount, setRetryCount] = useState(0)
  const [search, setSearch] = useState(queryFromLink ?? '')
  const [failedOnly, setFailedOnly] = useState(failedFromLink ?? false)
  const [agentView, setAgentView] = useState(viewFromLink === 'agents')
  const {
    agent: agentFromLink,
    agent_id: agentIdFromLink,
    action: actionFromLink,
    path: pathFromLink,
    range: rangeFromLink,
    from: fromFromLink,
    to: toFromLink,
    actor: actorFromLink,
    method: methodFromLink,
  } = Route.useSearch()
  const navigate = Route.useNavigate()
  const [range, setRange] = useState<AuditRange | undefined>(rangeFromLink)
  const [actor, setActor] = useState(actorFromLink ?? '')
  const [method, setMethod] = useState<string | undefined>(methodFromLink)
  const [fromDay, setFromDay] = useState(fromFromLink)
  const [toDay, setToDay] = useState(toFromLink)
  // Pinned when the range is chosen so list, paging and export share one window.
  const { since, until } = useMemo(
    () =>
      range
        ? { since: sinceForRange(range), until: undefined }
        : boundsForDays(fromDay, toDay),
    [range, fromDay, toDay],
  )
  const [agentFilter, setAgentFilter] = useState<string | undefined>(
    agentFromLink,
  )
  const [agentIdFilter, setAgentIdFilter] = useState(agentIdFromLink)
  const [actionFilter, setActionFilter] = useState<string | undefined>(
    actionFromLink,
  )
  const [pathFilter, setPathFilter] = useState<string | undefined>(pathFromLink)
  const { data: tokens = [] } = useQuery({
    ...tokenListQueryOptions(),
    retry: false,
  })
  // Resolves a certificate audit row's domain tag to its owning app for
  // AuditLogTable's link; best-effort like tokens above, so a domains
  // fetch failure degrades to plain unlinked domain text, not a broken
  // page.
  const { data: domains = [] } = useQuery({
    ...domainsQueryOptions(),
    retry: false,
  })
  const domainApp = new Map(domains.map((d) => [d.domain, d.service_name]))
  // A page shorter than the default limit means the store had no more
  // rows to return, the same "short page means done" signal offset-free
  // cursor pagination always relies on.
  const [exhausted, setExhausted] = useState(initial.length < AUDIT_PAGE_SIZE)

  const debouncedSearch = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS)
  const debouncedActor = useDebouncedValue(actor.trim(), SEARCH_DEBOUNCE_MS)
  const activeActor = debouncedActor === '' ? undefined : debouncedActor

  useEffect(() => {
    void navigate({
      search: (prev) => ({
        ...prev,
        range,
        from: fromDay,
        to: toDay,
        actor: activeActor,
        method,
        q: debouncedSearch || undefined,
        failed: failedOnly || undefined,
        client: activeClientKind,
        view: agentView ? ('agents' as const) : undefined,
        ...linkFilterSearch({
          agent: agentFilter,
          agentId: agentIdFilter,
          action: actionFilter,
          path: pathFilter,
        }),
      }),
      replace: true,
    })
  }, [
    navigate,
    agentFilter,
    agentIdFilter,
    actionFilter,
    pathFilter,
    range,
    fromDay,
    toDay,
    activeActor,
    method,
    debouncedSearch,
    failedOnly,
    activeClientKind,
    agentView,
  ])

  const activeSearch = debouncedSearch === '' ? undefined : debouncedSearch
  const filtersActive =
    activeClientKind !== undefined ||
    activeSearch !== undefined ||
    failedOnly ||
    agentFilter !== undefined ||
    agentIdFilter !== undefined ||
    actionFilter !== undefined ||
    pathFilter !== undefined ||
    range !== undefined ||
    fromDay !== undefined ||
    toDay !== undefined ||
    activeActor !== undefined ||
    method !== undefined

  const clearFilters = () => {
    setSearch('')
    setFailedOnly(false)
    setClientKind(undefined)
    setRange(undefined)
    setFromDay(undefined)
    setToDay(undefined)
    setActor('')
    setMethod(undefined)
    setAgentFilter(undefined)
    setAgentIdFilter(undefined)
    setActionFilter(undefined)
    setPathFilter(undefined)
    void navigate({
      search: agentView ? { view: 'agents' } : {},
      replace: true,
    })
  }

  // Server-driven: any filter change refetches the first page. The first
  // run is skipped because the route loader already supplied it, unless a
  // link opened the page already filtered.
  const firstRun = useRef(
    agentFromLink === undefined &&
      agentIdFromLink === undefined &&
      actionFromLink === undefined &&
      pathFromLink === undefined &&
      rangeFromLink === undefined &&
      fromFromLink === undefined &&
      toFromLink === undefined &&
      actorFromLink === undefined &&
      methodFromLink === undefined &&
      queryFromLink === undefined &&
      failedFromLink === undefined &&
      clientFromLink === undefined,
  )
  useEffect(() => {
    if (firstRun.current) {
      firstRun.current = false
      return
    }
    let cancelled = false
    setLoadMoreError(null)
    setFilterError(null)
    setFilterLoading(true)
    fetchAuditLog({
      clientKind: activeClientKind,
      search: activeSearch,
      failedOnly,
      agent: agentFilter,
      agentId: agentIdFilter,
      action: actionFilter,
      path: pathFilter,
      since,
      until,
      actor: activeActor,
      method,
    })
      .then((next) => {
        if (cancelled) return
        setEntries(next)
        setExhausted(next.length < AUDIT_PAGE_SIZE)
      })
      .catch((err: unknown) => {
        if (cancelled) return
        setFilterError(err)
      })
      .finally(() => {
        if (!cancelled) setFilterLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [
    activeClientKind,
    activeSearch,
    failedOnly,
    agentFilter,
    agentIdFilter,
    actionFilter,
    pathFilter,
    since,
    until,
    activeActor,
    method,
    retryCount,
  ])

  // Scroll fires faster than state updates, so a ref blocks double requests.
  const loadingRef = useRef(false)

  async function handleLoadMore() {
    const last = entries[entries.length - 1]
    if (!last || exhausted || filterLoading || loadingRef.current) return
    loadingRef.current = true
    setLoadingMore(true)
    setLoadMoreError(null)
    try {
      const next = await fetchAuditLog({
        before: last.created_at,
        clientKind: activeClientKind,
        search: activeSearch,
        failedOnly,
        agent: agentFilter,
        agentId: agentIdFilter,
        action: actionFilter,
        path: pathFilter,
        since,
        until,
        actor: activeActor,
        method,
      })
      setEntries((prev) => [...prev, ...next])
      if (next.length < AUDIT_PAGE_SIZE) {
        setExhausted(true)
      }
    } catch (err) {
      setLoadMoreError(
        err instanceof Error ? err.message : 'failed to load more entries',
      )
    } finally {
      loadingRef.current = false
      setLoadingMore(false)
    }
  }

  return (
    <PageTemplate
      icon={<RestoreGlassIcon size="1.4em" />}
      title={t('page.title')}
      description={t('page.description')}
      width="wide"
      actions={
        <>
          <AuditIntegrityBadge />
          <AuditVerifySheet />
          <PurgeAuditLogDialog />
          {entries.length > 0 && !filterError ? (
            <ExportAuditLogLink
              clientKind={activeClientKind}
              search={activeSearch}
              failedOnly={failedOnly}
              agent={agentFilter}
              agentId={agentIdFilter}
              action={actionFilter}
              path={pathFilter}
              since={since}
              until={until}
              actor={activeActor}
              method={method}
            />
          ) : null}
        </>
      }
    >
      <AuditAnchorCard />
      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={search}
          onChange={(e) => {
            setSearch(e.target.value)
          }}
          placeholder={t('filters.searchPlaceholder')}
          aria-label={t('filters.searchLabel')}
          className="max-w-xs"
        />
        <AuditClientChips value={activeClientKind} onChange={setClientKind} />
        <AuditFilterBar
          value={{ range, actor, method, from: fromDay, to: toDay }}
          onChange={(next) => {
            setRange(next.range)
            setFromDay(next.from)
            setToDay(next.to)
            setActor(next.actor)
            setMethod(next.method)
          }}
        />
        <Button
          type="button"
          size="sm"
          variant={failedOnly ? 'default' : 'outline'}
          aria-pressed={failedOnly}
          onClick={() => {
            setFailedOnly((prev) => !prev)
          }}
        >
          {t('filters.failedOnly')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant={actionFilter === DEVICE_LOGIN_ACTION ? 'default' : 'outline'}
          aria-pressed={actionFilter === DEVICE_LOGIN_ACTION}
          onClick={() => {
            setActionFilter((prev) =>
              prev === DEVICE_LOGIN_ACTION ? undefined : DEVICE_LOGIN_ACTION,
            )
          }}
        >
          {t('filters.deviceLogin')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant={agentView ? 'default' : 'outline'}
          aria-pressed={agentView}
          onClick={() => {
            setAgentView((prev) => !prev)
          }}
        >
          {t('agentActivity.toggle')}
        </Button>
        {agentIdFilter ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              setAgentIdFilter(undefined)
              void navigate({
                search: (prev) => ({ ...prev, agent_id: undefined }),
                replace: true,
              })
            }}
          >
            {t('filters.clearAgentId', { id: agentIdFilter })}
          </Button>
        ) : null}
        {pathFilter ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              setPathFilter(undefined)
            }}
          >
            {t('filters.clearPath')}
          </Button>
        ) : null}
        {filtersActive ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={clearFilters}
          >
            {t('filters.clearAll')}
          </Button>
        ) : null}
        <AgentFilterChips
          agents={collectAgentNames(tokens, entries, agentFilter)}
          active={agentFilter}
          onChange={setAgentFilter}
        />
      </div>

      {agentView ? (
        <Suspense fallback={<TableSkeleton columnCount={6} rowCount={6} />}>
          <AgentActivityPanel
            filters={{
              clientKind: activeClientKind,
              search: activeSearch,
              failedOnly,
              agent: agentFilter,
              agentId: agentIdFilter,
              action: actionFilter,
              path: pathFilter,
              since,
              until,
              actor: activeActor,
              method,
            }}
          />
        </Suspense>
      ) : filterLoading ? (
        <TableSkeleton columnCount={8} rowCount={8} />
      ) : filterError ? (
        <LoadError
          error={filterError}
          onRetry={() => setRetryCount((n) => n + 1)}
        />
      ) : entries.length === 0 ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<RestoreGlassIcon className="size-6" />}
          title={t('page.emptyTitle')}
          description={
            filtersActive ? t('page.emptyFiltered') : t('page.emptyNone')
          }
          action={
            filtersActive ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={clearFilters}
              >
                {t('filters.clearAll')}
              </Button>
            ) : undefined
          }
        />
      ) : (
        <AuditLogTable
          entries={entries}
          domainApp={domainApp}
          onActorPick={setActor}
          onEndReached={() => {
            if (!loadMoreError) void handleLoadMore()
          }}
        />
      )}

      {loadMoreError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{loadMoreError}</AlertDescription>
        </Alert>
      ) : null}

      {!filterError && !exhausted && entries.length > 0 ? (
        <Button
          type="button"
          variant="outline"
          disabled={loadingMore}
          onClick={() => {
            void handleLoadMore()
          }}
        >
          {loadingMore ? t('filters.loading') : t('filters.loadOlder')}
        </Button>
      ) : null}
    </PageTemplate>
  )
}

// Route-level fallback for the loader's pending phase, matching this
// page's own 8-column table shape so the skeleton doesn't jump when real
// rows swap in.
function AuditLogSettingsPending() {
  const { t } = useTranslation('auditLog')
  return (
    <div className="space-y-6">
      <PageHeader title={t('page.title')} />
      <TableSkeleton columnCount={8} rowCount={8} />
    </div>
  )
}
