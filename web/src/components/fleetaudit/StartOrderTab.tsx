import { useTranslation } from 'react-i18next'
import { ListGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { AppLink } from './AppLink'
import { parseRef } from './auditFindings'
import { useStartOrder } from './useFleetAudit'

export function StartOrderTab() {
  const { t } = useTranslation('fleetAudit')
  const q = useStartOrder()

  if (q.isPending) return <Skeleton className="h-24 w-full" />
  if (q.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('order.loadError')}
      </p>
    )
  }
  if (q.data.stages.length === 0) {
    return (
      <EmptyState
        compact
        icon={<ListGlassIcon size="1.4em" />}
        title={t('order.empty')}
      />
    )
  }
  return (
    <Table density="compact">
      <TableHeader>
        <TableRow>
          <TableHead>{t('order.stage')}</TableHead>
          <TableHead>{t('order.starts')}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {q.data.stages.map((stage, i) => (
          <TableRow key={stage.join('|')}>
            <TableCell className="w-24 tabular-nums">{i + 1}</TableCell>
            <TableCell>
              <ul className="flex flex-wrap gap-x-4 gap-y-1">
                {stage.map((ref) => {
                  const r = parseRef(ref)
                  return (
                    <li key={ref} className="flex items-center gap-1.5">
                      {r.kind === 'app' ? (
                        <AppLink name={r.name} />
                      ) : (
                        <span>{r.name}</span>
                      )}
                      {r.kind === 'app' ? null : (
                        <Badge variant="muted">
                          {t(`order.kinds.${r.kind}`, { defaultValue: r.kind })}
                        </Badge>
                      )}
                    </li>
                  )
                })}
              </ul>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

// ref: 5845a3090406
