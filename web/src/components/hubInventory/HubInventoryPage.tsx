import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { AddNodeWizard } from '@/components/AddNodeWizard'
import { BrandTile } from '@/components/BrandLogoBadge'
import { kebab } from '@/components/networkShares/logic'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { Pagination } from '@/components/ui/pagination'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useDebouncedValue } from '@/hooks/useDebouncedValue'
import { formatNumber } from '@/lib/formatDate'
import { HUBS } from '@/lib/hubRegistry'
import {
  HUB_INVENTORY_KINDS,
  HUB_INVENTORY_PAGE_SIZE,
  useHubInventory,
  type HubInventoryFilters,
  type HubInventoryRow,
} from '@/queries/hubInventory'
import { COST_CURRENCY, useHubInventoryT, type T } from './hubInventoryFormat'

type SshTarget = { host: string; name: string }

const SEARCH_DEBOUNCE_MS = 300
const MAX_LABELS = 3
const NO_FILTERS: HubInventoryFilters = {
  hub: '',
  kind: '',
  region: '',
  q: '',
  unlinked: false,
}

function Chip({
  active,
  onClick,
  children,
}: Readonly<{
  active: boolean
  onClick: () => void
  children: React.ReactNode
}>) {
  return (
    <Button
      type="button"
      size="xs"
      variant={active ? 'tinted' : 'outline'}
      aria-pressed={active}
      onClick={onClick}
    >
      {children}
    </Button>
  )
}

function Labels({ labels }: Readonly<{ labels: HubInventoryRow['labels'] }>) {
  const entries = Object.entries(labels ?? {})
  if (entries.length === 0)
    return <span className="text-muted-foreground">-</span>
  return (
    <span className="flex flex-wrap gap-1">
      {entries.slice(0, MAX_LABELS).map(([k, v]) => (
        <Badge key={k} variant="outline" className="font-mono">
          {v ? `${k}=${v}` : k}
        </Badge>
      ))}
      {entries.length > MAX_LABELS ? (
        <Badge variant="muted">+{entries.length - MAX_LABELS}</Badge>
      ) : null}
    </span>
  )
}

function money(v: number): string {
  return formatNumber(v, { style: 'currency', currency: COST_CURRENCY })
}

function HubCell({ hubId }: Readonly<{ hubId: string }>) {
  const hub = HUBS.find((h) => h.id === hubId)
  if (!hub) return <span>{hubId}</span>
  return (
    <Link to={hub.to} className="flex items-center gap-2 hover:underline">
      <BrandTile name={hub.brand} label={hub.name} size="sm" />
      <span>{hub.name}</span>
    </Link>
  )
}

function LinkedCell({
  row,
  t,
  onAdd,
}: Readonly<{
  row: HubInventoryRow
  t: T
  onAdd: (target: SshTarget) => void
}>) {
  if (row.linked_node)
    return (
      <Badge variant="success">
        {t('linked.node', { name: row.linked_node.name })}
      </Badge>
    )
  if (row.linked_app)
    return (
      <Badge variant="success">
        {t('linked.app', { name: row.linked_app })}
      </Badge>
    )
  const host = row.public_ip || row.private_ip
  if (row.kind !== 'server' || !host)
    return <Badge variant="muted">{t('linked.none')}</Badge>
  return (
    <Button
      type="button"
      size="xs"
      variant="outline"
      onClick={() => onAdd({ host, name: kebab(row.name) })}
    >
      {t('linked.add')}
    </Button>
  )
}

function Summary({
  t,
  byHub,
  byKind,
  total,
  cost,
}: Readonly<{
  t: T
  byHub: Record<string, number>
  byKind: Record<string, number>
  total: number
  cost?: number
}>) {
  return (
    <section
      aria-label={t('summary.label')}
      className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-lg border border-border bg-card p-3 text-sm"
    >
      <span className="font-medium">
        {t('summary.total', { count: formatNumber(total) })}
      </span>
      {HUBS.filter((h) => byHub[h.id]).map((h) => (
        <span key={h.id} className="flex items-center gap-2">
          <BrandTile name={h.brand} label={h.name} size="sm" />
          <span className="text-muted-foreground">
            {formatNumber(byHub[h.id] ?? 0)}
          </span>
        </span>
      ))}
      {HUB_INVENTORY_KINDS.filter((k) => byKind[k]).map((k) => (
        <span key={k} className="text-xs text-muted-foreground">
          {t(`kind.${k}`)} {formatNumber(byKind[k] ?? 0)}
        </span>
      ))}
      <span className="ml-auto text-xs text-muted-foreground">
        {cost === undefined
          ? t('summary.costUnknown')
          : t('summary.cost', { amount: money(cost) })}
      </span>
    </section>
  )
}

export function HubInventoryPage() {
  const t = useHubInventoryT()
  const [filters, setFilters] = useState<HubInventoryFilters>(NO_FILTERS)
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState<SshTarget | null>(null)
  const q = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS)
  const applied = { ...filters, q }
  const query = useHubInventory(
    applied,
    HUB_INVENTORY_PAGE_SIZE,
    (page - 1) * HUB_INVENTORY_PAGE_SIZE,
  )
  const set = (patch: Partial<HubInventoryFilters>) => {
    setFilters((f) => ({ ...f, ...patch }))
    setPage(1)
  }
  const data = query.data

  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      width="wide"
    >
      <div className="grid gap-3">
        <div
          role="group"
          aria-label={t('filters.label')}
          className="flex flex-wrap items-center gap-2"
        >
          <Chip active={filters.hub === ''} onClick={() => set({ hub: '' })}>
            {t('filters.allHubs')}
          </Chip>
          {HUBS.map((h) => (
            <Chip
              key={h.id}
              active={filters.hub === h.id}
              onClick={() => set({ hub: filters.hub === h.id ? '' : h.id })}
            >
              {h.name}
            </Chip>
          ))}
          <span aria-hidden className="mx-1 h-4 w-px bg-border" />
          {HUB_INVENTORY_KINDS.map((k) => (
            <Chip
              key={k}
              active={filters.kind === k}
              onClick={() => set({ kind: filters.kind === k ? '' : k })}
            >
              {t(`kind.${k}`)}
            </Chip>
          ))}
          <span aria-hidden className="mx-1 h-4 w-px bg-border" />
          <Chip
            active={filters.unlinked}
            onClick={() => set({ unlinked: !filters.unlinked })}
          >
            {t('filters.unlinked')}
          </Chip>
          <Input
            value={filters.region}
            onChange={(e) => set({ region: e.target.value.trim() })}
            placeholder={t('filters.region')}
            aria-label={t('filters.region')}
            className="h-8 w-36"
          />
          <Input
            value={search}
            onChange={(e) => {
              setSearch(e.target.value)
              setPage(1)
            }}
            placeholder={t('filters.search')}
            aria-label={t('filters.search')}
            className="h-8 w-48"
          />
        </div>

        {data ? (
          <Summary
            t={t}
            byHub={data.summary.by_hub}
            byKind={data.summary.by_kind}
            total={data.total}
            cost={data.summary.monthly_cost}
          />
        ) : null}

        {data && data.errors.length > 0 ? (
          <div
            role="status"
            className="rounded-lg border border-border bg-muted p-3 text-xs"
          >
            <p className="font-medium">{t('partial')}</p>
            <ul>
              {data.errors.map((e) => (
                <li key={e.hub}>
                  {t('partialItem', { hub: e.hub, error: e.error })}
                </li>
              ))}
            </ul>
          </div>
        ) : null}

        {query.isPending ? <TableSkeleton columnCount={8} /> : null}
        {query.isError ? (
          <EmptyState
            kind="error"
            icon={null}
            title={t('error')}
            description={query.error.message}
          />
        ) : null}
        {data && data.items.length === 0 ? (
          <p className="rounded-lg border border-border p-4 text-sm text-muted-foreground">
            {t('empty')}
          </p>
        ) : null}
        {data && data.items.length > 0 ? (
          <>
            <Table density="compact" aria-label={t('title')}>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('col.hub')}</TableHead>
                  <TableHead>{t('col.kind')}</TableHead>
                  <TableHead>{t('col.name')}</TableHead>
                  <TableHead>{t('col.region')}</TableHead>
                  <TableHead>{t('col.state')}</TableHead>
                  <TableHead>{t('col.address')}</TableHead>
                  <TableHead>{t('col.labels')}</TableHead>
                  <TableHead>{t('col.cost')}</TableHead>
                  <TableHead>{t('col.linked')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.items.map((r) => (
                  <TableRow key={`${r.hub}/${r.kind}/${r.id}`}>
                    <TableCell>
                      <HubCell hubId={r.hub} />
                    </TableCell>
                    <TableCell>{t(`kind.${r.kind}`)}</TableCell>
                    <TableCell className="font-medium">
                      {r.name || r.id}
                    </TableCell>
                    <TableCell>{r.region || '-'}</TableCell>
                    <TableCell>{r.state || '-'}</TableCell>
                    <TableCell className="font-mono text-xs">
                      {r.public_ip || r.private_ip || '-'}
                    </TableCell>
                    <TableCell>
                      <Labels labels={r.labels} />
                    </TableCell>
                    <TableCell className="text-xs">
                      {r.monthly_cost === undefined
                        ? '-'
                        : money(r.monthly_cost)}
                    </TableCell>
                    <TableCell>
                      <LinkedCell row={r} t={t} onAdd={setAdding} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {data.total > HUB_INVENTORY_PAGE_SIZE ? (
              <Pagination
                page={page}
                pageCount={Math.ceil(data.total / HUB_INVENTORY_PAGE_SIZE)}
                onPageChange={setPage}
              />
            ) : null}
          </>
        ) : null}
      </div>
      {adding ? (
        <AddNodeWizard
          open
          onOpenChange={(open) => {
            if (!open) setAdding(null)
          }}
          sshHost={adding.host}
          sshName={adding.name}
        />
      ) : null}
    </PageTemplate>
  )
}

// ref: 8ac371b09773
