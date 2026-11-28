import { useTranslation } from 'react-i18next'
import { PackageGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useAddons } from '../../queries/addons'

/** AddonsCard lists the installed add-on packs, read-only. */
export function AddonsCard() {
  const { t } = useTranslation('addons')
  const { data, isLoading } = useAddons()

  if (isLoading) return <TableSkeleton columnCount={3} rowCount={3} />
  if (data === null || data === undefined) {
    return (
      <EmptyState
        kind="no-results"
        icon={<PackageGlassIcon size="1.4em" aria-hidden="true" />}
        title={t('unavailable.title')}
        description={t('unavailable.description')}
      />
    )
  }
  if (data.length === 0) {
    return (
      <EmptyState
        kind="no-results"
        icon={<PackageGlassIcon size="1.4em" aria-hidden="true" />}
        title={t('empty.title')}
        description={t('empty.description')}
      />
    )
  }
  return (
    <Table aria-label={t('tableLabel')}>
      <TableHeader>
        <TableRow>
          <TableHead>{t('columns.id')}</TableHead>
          <TableHead>{t('columns.kind')}</TableHead>
          <TableHead>{t('columns.version')}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {data.map((a) => (
          <TableRow key={`${a.kind}:${a.id}`}>
            <TableCell className="font-mono">{a.id}</TableCell>
            <TableCell>{a.kind}</TableCell>
            <TableCell className="font-mono tabular-nums">
              {a.version}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}
