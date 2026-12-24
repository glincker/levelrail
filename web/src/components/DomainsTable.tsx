import { NativeSelect } from '@/components/ui/native-select'
import { ReachCell } from './domains/ReachCell'
import { loadTableSort, saveTableSort } from '@/lib/tablePrefs'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQueries } from '@tanstack/react-query'
import { useMemo, useState, type ReactNode } from 'react'
import { FilterChips } from './FilterChips'
import { useTranslation } from 'react-i18next'
import { Term } from '@/components/ui/term'
import {
  ArrowLeftRightGlassIcon,
  GlobeGlassIcon,
  PauseGlassIcon,
  PlusGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import { DataTableCard } from '@/components/ui/data-table-card'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  certAttentionRank,
  effectiveDomainCert,
  sortByCertAttention,
} from '../lib/certStatus'
import { cn } from '../lib/utils'
import { domainCheckQueryOptions } from '../queries/domainCheck'
import { canParkOrMove } from '../lib/domainLifecycle'
import { domainScope, isStandaloneDomain } from '../lib/standaloneDomain'
import {
  resolveSelection,
  selectAllState,
  setKeys,
  toggleKey,
  type BatchAction,
} from '../lib/domainsBatch'
import type { CertificateStatus } from '../queries/certificates'
import type { Domain } from '../queries/domains'
import { useDomainsWatchRefresh } from '../queries/domainsWatch'
import { DomainsBatchDialog } from './domains/DomainsBatchDialog'
import {
  DomainsBulkBar,
  RowSelectBox,
  SelectAllBox,
} from './domains/DomainsBulkBar'
import {
  DomainCertCell,
  DomainDnsCell,
  DomainEnvironmentCell,
  DomainNameCell,
  DomainRowActions,
  DomainTargetCell,
  DomainVisibilityCell,
} from './DomainRow'
import { matchesText } from '@/lib/textMatch'

type StatusFilter = 'all' | 'attention' | 'notResolving' | 'noCert'
type SortKey = 'attention' | 'name' | 'app' | 'expiry'
const FILTERS: StatusFilter[] = ['all', 'attention', 'notResolving', 'noCert']
const SORTS: SortKey[] = ['attention', 'name', 'app', 'expiry']

export function DomainsTableSkeleton() {
  return <TableSkeleton columnCount={6} rowCount={6} />
}

export function DomainsTable({
  domains,
  certByDomain,
  appCount,
  onAdd,
  query: controlledQuery,
  onQueryChange,
  toolbar,
}: {
  domains: Domain[]
  certByDomain: ReadonlyMap<string, CertificateStatus>
  appCount: number
  onAdd: () => void
  // The page keeps the search in the URL; standalone uses keep it local.
  query?: string
  onQueryChange?: (next: string) => void
  /** Extra controls on the search row, such as the saved views menu. */
  toolbar?: ReactNode
}) {
  const { t } = useTranslation('domains')
  const { t: tr } = useTranslation('domainReach')
  const { t: tf } = useTranslation('uiShared')
  useDomainsWatchRefresh()
  const navigate = useNavigate()
  const [localQuery, setLocalQuery] = useState('')
  const query = controlledQuery ?? localQuery
  const setQuery = onQueryChange ?? setLocalQuery
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [batchAction, setBatchAction] = useState<BatchAction | null>(null)
  const [status, setStatus] = useState<StatusFilter>('all')
  const [sortKey, setSortKey] = useState<SortKey>(() =>
    loadTableSort('domains', SORTS, 'attention'),
  )

  // Shares the row queries' cache, and only fetches while that filter is on.
  const dnsStates = useQueries({
    queries:
      status === 'notResolving'
        ? domains.map((d) => ({
            ...domainCheckQueryOptions(domainScope(d), d.domain),
            staleTime: 60_000,
          }))
        : [],
  })
  const notResolving = useMemo(() => {
    const out = new Set<string>()
    dnsStates.forEach((q, i) => {
      const st = q.data?.status
      const d = domains[i]
      if (d && (st === 'not_resolving' || st === 'resolves_elsewhere')) {
        out.add(d.domain)
      }
    })
    return out
  }, [dnsStates, domains])

  // Problem certificates first by default so they surface without scrolling.
  const sorted = useMemo(() => {
    const expiry = (d: Domain) => {
      const c = effectiveDomainCert(d, certByDomain.get(d.domain))
      return c ? new Date(c.not_after).getTime() : Number.POSITIVE_INFINITY
    }
    switch (sortKey) {
      case 'name':
        return [...domains].sort((a, b) => a.domain.localeCompare(b.domain))
      case 'app':
        return [...domains].sort(
          (a, b) =>
            a.service_name.localeCompare(b.service_name) ||
            a.domain.localeCompare(b.domain),
        )
      case 'expiry':
        return [...domains].sort((a, b) => expiry(a) - expiry(b))
      default:
        return sortByCertAttention(domains, (d) => certByDomain.get(d.domain))
    }
  }, [domains, certByDomain, sortKey])
  const needle = query.trim().toLowerCase()
  const visible = useMemo(() => {
    const matches = (d: Domain) => {
      const cert = effectiveDomainCert(d, certByDomain.get(d.domain))
      switch (status) {
        case 'attention':
          return (
            certAttentionRank(cert) > 0 ||
            Boolean(d.issues?.length) ||
            Boolean(d.acme_failure) ||
            Boolean(d.fallback)
          )
        case 'notResolving':
          return notResolving.has(d.domain)
        case 'noCert':
          return !cert && d.tls_owner !== 'proxy'
        default:
          return true
      }
    }
    return sorted.filter(
      (d) =>
        matches(d) &&
        matchesText(needle, d.domain, d.service_name, d.target ?? ''),
    )
  }, [sorted, needle, status, certByDomain, notResolving])

  const selectable = useMemo(
    () => visible.filter(canParkOrMove).map((d) => d.domain),
    [visible],
  )
  const chosenRows = useMemo(
    () => resolveSelection(selected, domains, (d) => d.domain, canParkOrMove),
    [selected, domains],
  )
  const headerState = selectAllState(selected, selectable)

  const allColumns = useMemo<ResponsiveColumn<Domain>[]>(
    () => [
      {
        id: 'select',
        header: (
          <SelectAllBox
            state={headerState}
            disabled={selectable.length === 0}
            onChange={(on) => {
              setSelected((s) => setKeys(s, selectable, on))
            }}
          />
        ),
        cardLabel: t('bulk.select'),
        width: 'w-10',
        cell: (d) => (
          <RowSelectBox
            domain={d.domain}
            checked={selected.has(d.domain)}
            blocked={
              canParkOrMove(d)
                ? undefined
                : d.automatic
                  ? t('bulk.blockedAutomatic')
                  : t('bulk.blockedStandalone')
            }
            onChange={() => {
              setSelected((s) => toggleKey(s, d.domain))
            }}
          />
        ),
      },
      {
        id: 'domain',
        primary: true,
        header: t('page.col.domain'),
        cell: (d) => (
          <DomainNameCell domain={d} cert={certByDomain.get(d.domain)} />
        ),
      },
      {
        id: 'app',
        header: t('page.col.app'),
        width: 'w-40',
        cell: (d) => <DomainTargetCell domain={d} />,
      },
      {
        id: 'environment',
        header: t('page.col.environment'),
        priority: 3,
        width: 'w-24',
        cell: (d) => <DomainEnvironmentCell domain={d} />,
      },
      {
        id: 'dns',
        header: <Term term="aRecord">{t('page.col.dns')}</Term>,
        cardLabel: t('page.col.dns'),
        priority: 2,
        width: 'w-40',
        cell: (d) => <DomainDnsCell domain={d} />,
      },
      {
        id: 'reach',
        header: tr('column'),
        cardLabel: tr('column'),
        priority: 2,
        width: 'w-32',
        cell: (d) => <ReachCell domain={d} />,
      },
      {
        id: 'certificate',
        header: <Term term="cert">{t('page.col.certificate')}</Term>,
        cardLabel: t('page.col.certificate'),
        priority: 2,
        width: 'w-60',
        cell: (d) => (
          <DomainCertCell domain={d} cert={certByDomain.get(d.domain)} />
        ),
      },
      {
        id: 'visibility',
        header: (
          <span title={t('page.col.visibilityHint')}>
            {t('page.col.visibility')}
          </span>
        ),
        cardLabel: t('page.col.visibilityHint'),
        priority: 3,
        width: 'w-20',
        cell: (d) => <DomainVisibilityCell domain={d} />,
      },
    ],
    [t, tr, certByDomain, selected, selectable, headerState],
  )

  // An all-dash column is noise, so it only shows when some row has a value.
  const columns = useMemo(
    () =>
      domains.some((d) => d.environment)
        ? allColumns
        : allColumns.filter((c) => c.id !== 'environment'),
    [allColumns, domains],
  )

  if (domains.length === 0) {
    return appCount === 0 ? (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('page.empty.noAppsTitle')}
        description={t('page.empty.noAppsBody')}
        action={
          <div className="flex flex-wrap justify-center gap-2">
            <Button size="sm" render={<Link to="/apps" />} nativeButton={false}>
              {t('page.empty.noAppsAction')}
            </Button>
            <Button size="sm" variant="outline" onClick={onAdd}>
              <PlusGlassIcon size="1.4em" />
              {t('standalone.modeProxy')}
            </Button>
          </div>
        }
      />
    ) : (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('page.empty.title')}
        description={t('page.empty.body')}
        action={
          <Button size="sm" onClick={onAdd}>
            <PlusGlassIcon size="1.4em" />
            {t('page.empty.action')}
          </Button>
        }
      />
    )
  }

  return (
    <div className="space-y-3">
      <DomainsBulkBar
        count={chosenRows.length}
        actions={[
          {
            id: 'park',
            label: t('bulk.park'),
            icon: <PauseGlassIcon size="1.4em" aria-hidden="true" />,
            onClick: () => {
              setBatchAction('park')
            },
          },
          {
            id: 'move',
            label: t('bulk.move'),
            icon: <ArrowLeftRightGlassIcon size="1.4em" aria-hidden="true" />,
            onClick: () => {
              setBatchAction('move')
            },
          },
        ]}
        onClear={() => {
          setSelected(new Set())
        }}
      />

      <DataTableCard
        title={t('page.count', { count: visible.length })}
        toolbar={
          <>
            <div className="relative w-full sm:w-64">
              <SearchGlassIcon
                className="pointer-events-none absolute top-1/2 left-3 size-4.5 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                type="search"
                className="pl-10"
                value={query}
                placeholder={t('page.search')}
                aria-label={t('page.search')}
                onChange={(e) => {
                  setQuery(e.target.value)
                }}
              />
            </div>
            <div className="flex max-w-full min-w-0 flex-wrap items-center gap-3">
              <div
                role="group"
                aria-label={t('page.filter.label')}
                className="flex shrink-0 items-center gap-0.5 rounded-lg p-0.5 ring-1 ring-foreground/10 ring-inset"
              >
                {FILTERS.map((f) => (
                  <button
                    key={f}
                    type="button"
                    aria-pressed={status === f}
                    onClick={() => {
                      setStatus(f)
                    }}
                    className={cn(
                      'h-7 rounded-md px-2.5 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none motion-reduce:transition-none',
                      status === f
                        ? 'bg-state-selected text-foreground ring-1 ring-state-accent'
                        : 'text-muted-foreground hover:bg-muted/50 hover:text-foreground',
                    )}
                  >
                    {t(`page.filter.${f}`)}
                  </button>
                ))}
              </div>
              <label className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
                {t('page.sort.label')}
                <NativeSelect
                  value={sortKey}
                  onChange={(e) => {
                    const next = e.target.value as SortKey
                    setSortKey(next)
                    saveTableSort('domains', next)
                  }}
                  className="h-8 text-xs"
                >
                  {SORTS.map((k) => (
                    <option key={k} value={k}>
                      {t(`page.sort.${k}`)}
                    </option>
                  ))}
                </NativeSelect>
              </label>
            </div>
            {toolbar ? (
              <div className="flex min-w-0 flex-wrap items-center gap-1 sm:ml-auto">
                {toolbar}
              </div>
            ) : null}
          </>
        }
      >
        {/* Inside the card so the filter input never moves when chips appear. */}
        <div
          className={cn(
            (status !== 'all' || needle !== '') &&
              'space-y-2 px-(--card-spacing) py-2',
          )}
        >
          <FilterChips
            filters={[
              ...(status === 'all'
                ? []
                : [
                    {
                      id: 'status',
                      label: t(`page.filter.${status}`),
                      onRemove: () => {
                        setStatus('all')
                      },
                    },
                  ]),
              ...(needle === ''
                ? []
                : [
                    {
                      id: 'search',
                      label: tf('filterChips.search', { value: query.trim() }),
                      onRemove: () => {
                        setQuery('')
                      },
                    },
                  ]),
            ]}
            shown={visible.length}
            total={domains.length}
            onClearAll={() => {
              setQuery('')
              setStatus('all')
            }}
          />
        </div>
        {visible.length === 0 ? null : (
          <ResponsiveTable
            flush
            tableId="domains"
            rows={visible}
            columns={columns}
            getRowId={(d) => `${d.service_name}/${d.domain}`}
            ariaLabel={t('page.tableLabel')}
            renderActions={(d) => <DomainRowActions domain={d} />}
            onRowClick={(d) => {
              void (isStandaloneDomain(d)
                ? navigate({
                    to: '/domains/$domain',
                    params: { domain: d.domain },
                    search: { app: domainScope(d) },
                  })
                : navigate({
                    to: '/apps/$name/domains/$domain',
                    params: { name: domainScope(d), domain: d.domain },
                  }))
            }}
            estimateRowHeight={60}
          />
        )}
      </DataTableCard>
      {batchAction ? (
        <DomainsBatchDialog
          action={batchAction}
          subjects={chosenRows}
          open
          onOpenChange={(o) => {
            if (!o) setBatchAction(null)
          }}
          onDone={(ok) => {
            setSelected((s) => setKeys(s, ok, false))
          }}
        />
      ) : null}
    </div>
  )
}
