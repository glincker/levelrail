import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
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
import { StatusChip } from '@/components/hetznerHub/StatusChip'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  DO_PAGE_SIZE,
  useDoInventory,
  type DoItem,
  type DoKind,
} from '@/queries/digitaloceanHub'
import { useDoT } from './doFormat'

// Kind specific facts shown in the details column, in order.
const DETAIL_KEYS: Record<DoKind, readonly string[]> = {
  droplets: ['vcpus', 'memory_mb', 'image'],
  domains: ['ttl'],
  volumes: ['size_gb', 'droplet_id', 'filesystem'],
  firewalls: ['rules_in', 'rules_out', 'droplets'],
  load_balancers: ['algorithm', 'droplets'],
  kubernetes_clusters: ['version', 'node_pools', 'nodes'],
}

const OPENABLE: ReadonlySet<DoKind> = new Set([
  'droplets',
  'domains',
  'firewalls',
])
const MAX_TAGS = 3

function Tags({ tags }: Readonly<{ tags: string[] | null }>) {
  const list = tags ?? []
  if (list.length === 0) return <span className="text-muted-foreground">-</span>
  return (
    <span className="flex flex-wrap gap-1">
      {list.slice(0, MAX_TAGS).map((x) => (
        <Badge key={x} variant="outline" className="font-mono">
          {x}
        </Badge>
      ))}
      {list.length > MAX_TAGS ? (
        <Badge variant="muted">+{list.length - MAX_TAGS}</Badge>
      ) : null}
    </span>
  )
}

export function InventoryTable({
  kind,
  onOpen,
}: Readonly<{ kind: DoKind; onOpen: (item: DoItem) => void }>) {
  const t = useDoT()
  const [page, setPage] = useState(1)
  const q = useDoInventory(kind, DO_PAGE_SIZE, (page - 1) * DO_PAGE_SIZE)
  const openable = OPENABLE.has(kind)

  if (q.isPending) return <TableSkeleton columnCount={5} />
  if (q.isError) {
    return (
      <EmptyState
        kind="error"
        icon={null}
        title={t('inventory.error')}
        description={q.error.message}
      />
    )
  }
  const { items, total } = q.data
  if (items.length === 0) {
    return (
      <p className="rounded-lg border border-border p-4 text-sm text-muted-foreground">
        {t('inventory.empty')}
      </p>
    )
  }
  const keys = DETAIL_KEYS[kind]
  const facts = (it: DoItem) =>
    [
      it.size ? `${t('attr.size')}: ${it.size}` : '',
      (it.ips ?? []).length > 0
        ? `${t('attr.ips')}: ${(it.ips ?? []).slice(0, 2).join(', ')}`
        : '',
      ...keys
        .filter((k) => it.attrs?.[k])
        .map((k) => `${t(`attr.${k}`)}: ${it.attrs?.[k]}`),
    ]
      .filter(Boolean)
      .join(' | ') || '-'
  return (
    <div className="grid gap-2">
      <Table density="compact" aria-label={t(`kind.${kind}`)}>
        <TableHeader>
          <TableRow>
            <TableHead>{t('col.name')}</TableHead>
            <TableHead>{t('col.status')}</TableHead>
            <TableHead>{t('col.region')}</TableHead>
            <TableHead>{t('col.details')}</TableHead>
            <TableHead>{t('col.tags')}</TableHead>
            <TableHead>{t('col.created')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((it) => (
            <TableRow key={it.id}>
              <TableCell className="font-medium">
                {openable ? (
                  <Button
                    type="button"
                    variant="link"
                    size="xs"
                    className="px-0"
                    onClick={() => onOpen(it)}
                  >
                    {it.name}
                  </Button>
                ) : (
                  it.name
                )}
              </TableCell>
              <TableCell>
                <StatusChip status={it.status} />
              </TableCell>
              <TableCell>{it.region || '-'}</TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {facts(it)}
              </TableCell>
              <TableCell>
                <Tags tags={it.tags} />
              </TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {it.created_at ? formatRelativeTime(it.created_at) : '-'}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {total > DO_PAGE_SIZE ? (
        <Pagination
          page={page}
          pageCount={Math.ceil(total / DO_PAGE_SIZE)}
          onPageChange={setPage}
        />
      ) : null}
    </div>
  )
}

// ref: bf6543478ddf
