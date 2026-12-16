import { useState } from 'react'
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
import { AWS_PAGE_SIZE, useAwsInventory, type AwsKind } from '@/queries/awsHub'
import { useAwsT } from './awsFormat'
import { StatusChip } from './StatusChip'

// Kind specific facts shown in the details column, in order.
const DETAIL_KEYS: Record<AwsKind, readonly string[]> = {
  instances: ['instance_type', 'public_ip', 'private_ip', 'vpc_id'],
  security_groups: ['rules_in', 'rules_out', 'vpc_id'],
  vpcs: ['cidr', 'default'],
  hosted_zones: ['records', 'private'],
}

export function InventoryTable({ kind }: Readonly<{ kind: AwsKind }>) {
  const t = useAwsT()
  const [page, setPage] = useState(1)
  const offset = (page - 1) * AWS_PAGE_SIZE
  const q = useAwsInventory(kind, AWS_PAGE_SIZE, offset)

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
            <TableHead>{t('col.id')}</TableHead>
            <TableHead>{t('col.status')}</TableHead>
            <TableHead>{t('col.location')}</TableHead>
            <TableHead>{t('col.details')}</TableHead>
            <TableHead>{t('col.created')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((it) => (
            <TableRow key={it.id}>
              <TableCell className="font-medium">{it.name || '-'}</TableCell>
              <TableCell className="font-mono text-xs">{it.id}</TableCell>
              <TableCell>
                <StatusChip status={it.status} />
              </TableCell>
              <TableCell>{it.location || '-'}</TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {details
                  .filter((k) => it.attrs?.[k])
                  .map((k) => `${t(`attr.${k}`)}: ${it.attrs?.[k]}`)
                  .join(' | ') || '-'}
              </TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {it.created_at ? formatRelativeTime(it.created_at) : '-'}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {total > AWS_PAGE_SIZE ? (
        <Pagination
          page={page}
          pageCount={Math.ceil(total / AWS_PAGE_SIZE)}
          onPageChange={setPage}
        />
      ) : null}
    </div>
  )
}

// ref: b7f764186f09
