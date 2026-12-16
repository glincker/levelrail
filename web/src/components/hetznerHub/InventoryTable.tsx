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
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  HETZNER_PAGE_SIZE,
  useHetznerInventory,
  type HetznerItem,
  type HetznerKind,
} from '@/queries/hetznerHub'
import { useHetznerT } from './hetznerFormat'
import { StatusChip } from './StatusChip'

// Kind specific facts shown in the details column, in order.
const DETAIL_KEYS: Record<HetznerKind, readonly string[]> = {
  servers: ['server_type', 'ipv4'],
  firewalls: ['rules_in', 'rules_out', 'applied_to'],
  volumes: ['size_gb', 'server_id'],
  floating_ips: ['ip', 'type', 'server_id'],
  primary_ips: ['ip', 'type', 'assignee_type'],
}

const MAX_LABELS = 3

function Labels({ labels }: Readonly<{ labels: HetznerItem['labels'] }>) {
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

export function InventoryTable({
  kind,
  onOpen,
}: Readonly<{ kind: HetznerKind; onOpen: (item: HetznerItem) => void }>) {
  const t = useHetznerT()
  const [page, setPage] = useState(1)
  const offset = (page - 1) * HETZNER_PAGE_SIZE
  const q = useHetznerInventory(kind, HETZNER_PAGE_SIZE, offset)
  const openable = kind === 'servers' || kind === 'firewalls'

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
  const details = DETAIL_KEYS[kind]
  return (
    <div className="grid gap-2">
      <Table density="compact" aria-label={t(`kind.${kind}`)}>
        <TableHeader>
          <TableRow>
            <TableHead>{t('col.name')}</TableHead>
            <TableHead>{t('col.status')}</TableHead>
            <TableHead>{t('col.location')}</TableHead>
            <TableHead>{t('col.details')}</TableHead>
            <TableHead>{t('col.labels')}</TableHead>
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
              <TableCell>{it.location || '-'}</TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {details
                  .filter((k) => it.attrs?.[k])
                  .map(
                    (k) => `${t(`attr.${k}` as 'attr.ip')}: ${it.attrs?.[k]}`,
                  )
                  .join(' | ') || '-'}
              </TableCell>
              <TableCell>
                <Labels labels={it.labels} />
              </TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {formatRelativeTime(it.created_at)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {total > HETZNER_PAGE_SIZE ? (
        <Pagination
          page={page}
          pageCount={Math.ceil(total / HETZNER_PAGE_SIZE)}
          onPageChange={setPage}
        />
      ) : null}
    </div>
  )
}

// ref: 673f9da113b2
