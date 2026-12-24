import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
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
import { toFindings, type FindingKind, type Severity } from './auditFindings'
import { useFleetAudit } from './useFleetAudit'

const VARIANT = {
  high: 'destructive',
  medium: 'warning',
  low: 'info',
} as const satisfies Record<Severity, 'destructive' | 'warning' | 'info'>

// The app page that holds the setting behind each finding.
const FIX_PAGE = {
  port_conflict: '/apps/$name/network',
  no_memory_limit: '/apps/$name/resources',
  no_health_check: '/apps/$name/health',
  floating_image_tag: '/apps/$name/deploy-settings',
  single_replica: '/apps/$name/resources',
} as const satisfies Record<FindingKind, string>

const BulkHealthDialog = lazy(() =>
  import('./BulkHealthDialog').then((m) => ({ default: m.BulkHealthDialog })),
)

const BulkMemoryDialog = lazy(() =>
  import('./BulkMemoryDialog').then((m) => ({ default: m.BulkMemoryDialog })),
)

export function FleetAuditTab() {
  const { t } = useTranslation('fleetAudit')
  const q = useFleetAudit()
  const [dialog, setDialog] = useState<'health' | 'memory' | null>(null)

  if (q.isPending) return <Skeleton className="h-24 w-full" />
  if (q.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('audit.loadError')}
      </p>
    )
  }
  const findings = toFindings(q.data)
  const unchecked = q.data.no_health_check
  const unlimited = q.data.no_memory_limit
  const close = () => setDialog(null)
  // The dialog keeps one place in the tree, so its results survive the refetch that empties the list.
  return (
    <div className="space-y-2">
      <Suspense fallback={null}>
        {dialog === 'health' ? (
          <BulkHealthDialog apps={unchecked} onClose={close} />
        ) : null}
        {dialog === 'memory' ? <BulkMemoryDialog onClose={close} /> : null}
      </Suspense>
      {unchecked.length > 0 || unlimited.length > 0 ? (
        <div className="flex flex-wrap justify-end gap-2">
          {unlimited.length > 0 ? (
            <Button type="button" size="sm" onClick={() => setDialog('memory')}>
              {t('memory.open')}
            </Button>
          ) : null}
          {unchecked.length > 0 ? (
            <Button type="button" size="sm" onClick={() => setDialog('health')}>
              {t('bulk.open')}
            </Button>
          ) : null}
        </div>
      ) : null}
      {findings.length === 0 ? (
        <EmptyState
          compact
          icon={<CheckGlassIcon size="1.4em" />}
          title={t('audit.empty')}
        />
      ) : (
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
                  {f.detail ? <span className="mr-2">{f.detail}</span> : null}
                  <Link
                    to={FIX_PAGE[f.kind]}
                    params={{ name: f.app }}
                    className="underline-offset-4 hover:underline"
                  >
                    {t(`audit.fix.${f.kind}`)}
                  </Link>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  )
}

// ref: 007a053152cc
