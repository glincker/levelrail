import { useTranslation } from 'react-i18next'
import { CheckGlassIcon } from '@thesvg/ui-react'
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
import { toFindings, type Severity } from './auditFindings'
import { useFleetAudit } from './useFleetAudit'

const VARIANT = {
  high: 'destructive',
  medium: 'warning',
  low: 'info',
} as const satisfies Record<Severity, 'destructive' | 'warning' | 'info'>

export function FleetAuditTab() {
  const { t } = useTranslation('fleetAudit')
  const q = useFleetAudit()

  if (q.isPending) return <Skeleton className="h-24 w-full" />
  if (q.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('audit.loadError')}
      </p>
    )
  }
  const findings = toFindings(q.data)
  if (findings.length === 0) {
    return (
      <EmptyState
        compact
        icon={<CheckGlassIcon size="1.4em" />}
        title={t('audit.empty')}
      />
    )
  }
  return (
    <Table density="compact">
      <TableHeader>
        <TableRow>
          <TableHead>{t('audit.severity')}</TableHead>
          <TableHead>{t('audit.finding')}</TableHead>
          <TableHead>{t('audit.app')}</TableHead>
          <TableHead>{t('audit.detail')}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {findings.map((f) => (
          <TableRow key={f.key}>
            <TableCell>
              <Badge variant={VARIANT[f.severity]}>
                {t(`audit.severities.${f.severity}`)}
              </Badge>
            </TableCell>
            <TableCell>{t(`audit.kinds.${f.kind}`)}</TableCell>
            <TableCell>
              <AppLink name={f.app} />
            </TableCell>
            <TableCell className="font-mono text-xs text-muted-foreground">
              {f.detail || t(`audit.fix.${f.kind}`)}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

// ref: 007a053152cc
