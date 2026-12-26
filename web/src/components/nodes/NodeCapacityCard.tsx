import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Progress } from '@/components/ui/progress'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { formatBytes } from '../../lib/format'
import { useNodeCapacity, useNodeCleanupRuns } from '../../queries/nodeCapacity'
import type {
  CapacityLevel,
  CapacityMetric,
  CleanupRun,
  NodeCapacity,
} from '../../types/nodeCapacity'
import { METRIC_LABEL } from './capacityKeys'
import { FreeSpaceDialog } from './FreeSpaceDialog'
import { NodeGuardrailSettings } from './NodeGuardrailSettings'
import { formatDateTime } from '@/lib/formatDate'

const LEVEL_BAR: Record<CapacityLevel, string> = {
  unknown: '',
  ok: '',
  warn: '[&_[data-slot=progress-indicator]]:bg-warning',
  critical: '[&_[data-slot=progress-indicator]]:bg-destructive',
}

function MetricBar({ metric }: Readonly<{ metric: CapacityMetric }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  const used = metric.name === 'swap'
  const filled = used ? metric.percent : 100 - metric.percent
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between text-sm">
        <span className="font-medium">{t(METRIC_LABEL[metric.name])}</span>
        {metric.level === 'unknown' ? (
          <span className="text-muted-foreground">
            {t('nodeCapacity:noReading')}
          </span>
        ) : (
          <span className="flex items-center gap-2">
            {metric.level === 'ok' ? null : (
              <Badge
                variant={
                  metric.level === 'critical' ? 'destructive' : 'warning'
                }
              >
                {metric.level === 'critical'
                  ? t('nodeCapacity:levels.critical')
                  : t('nodeCapacity:levels.warn')}
              </Badge>
            )}
            {used
              ? t('nodeCapacity:usedPct', { pct: metric.percent.toFixed(1) })
              : t('nodeCapacity:freePct', { pct: metric.percent.toFixed(1) })}
            {metric.name === 'inodes' ? null : (
              <span className="text-muted-foreground">
                {formatBytes(metric.free)} / {formatBytes(metric.total)}
              </span>
            )}
          </span>
        )}
      </div>
      <Progress
        value={metric.level === 'unknown' ? 0 : filled}
        className={LEVEL_BAR[metric.level]}
        aria-label={t(METRIC_LABEL[metric.name])}
      />
    </div>
  )
}

function RunRow({ run }: Readonly<{ run: CleanupRun }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  return (
    <li className="flex flex-wrap justify-between gap-2">
      <span>
        {formatDateTime(new Date(run.started_at))} (
        {run.trigger === 'auto'
          ? t('nodeCapacity:triggers.auto')
          : t('nodeCapacity:triggers.manual')}
        )
      </span>
      <span>
        {t('nodeCapacity:freed', { size: formatBytes(run.freed_bytes) })}
      </span>
      {run.error ? (
        <p className="basis-full break-words text-destructive">
          {t('nodeCapacity:problems.runFailed', { error: run.error })}
        </p>
      ) : null}
    </li>
  )
}

function Limits({
  nodeId,
  capacity,
}: Readonly<{ nodeId: string; capacity: NodeCapacity }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  const [open, setOpen] = useState(false)
  const disk = capacity.status.thresholds.disk_free_pct
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm">
          {t('nodeCapacity:limitsState', {
            warn: disk.warn,
            crit: disk.critical,
          })}{' '}
          <span className="text-muted-foreground">
            {capacity.settings.auto_clean
              ? t('nodeCapacity:autoCleanOn')
              : t('nodeCapacity:autoCleanOff')}
          </span>
        </p>
        <CollapsibleTrigger
          className="w-auto"
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {open ? t('nodeCapacity:hideLimits') : t('nodeCapacity:editLimits')}
        </CollapsibleTrigger>
      </div>
      <CollapsiblePanel className="pt-3">
        <NodeGuardrailSettings
          key={JSON.stringify(capacity.settings)}
          nodeId={nodeId}
          capacity={capacity}
        />
      </CollapsiblePanel>
    </Collapsible>
  )
}

function History({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  const { data } = useNodeCleanupRuns(nodeId)
  const [open, setOpen] = useState(false)
  if (!data || data.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('nodeCapacity:noRuns')}
      </p>
    )
  }
  const sorted = [...data].sort(
    (a, b) => Date.parse(b.started_at) - Date.parse(a.started_at),
  )
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">{t('nodeCapacity:history')}</p>
        <CollapsibleTrigger
          className="w-auto"
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {open ? t('nodeCapacity:hideHistory') : t('nodeCapacity:showHistory')}
        </CollapsibleTrigger>
      </div>
      {open || !sorted[0] ? null : (
        <ul className="pt-2 text-sm">
          <RunRow run={sorted[0]} />
        </ul>
      )}
      <CollapsiblePanel className="pt-2">
        <ul className="space-y-1 text-sm">
          {sorted.map((r) => (
            <RunRow key={r.id} run={r} />
          ))}
        </ul>
      </CollapsiblePanel>
    </Collapsible>
  )
}

export function NodeCapacityCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  const { data, isPending, isError } = useNodeCapacity(nodeId)

  if (isPending || isError || !data) {
    return null
  }

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>{t('nodeCapacity:title')}</CardTitle>
        {data.cleanup_supported ? <FreeSpaceDialog nodeId={nodeId} /> : null}
      </CardHeader>
      <CardContent className="space-y-4">
        {data.status.worst === 'critical' ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('nodeCapacity:blocked', { reason: data.status.reason })}
            </AlertDescription>
          </Alert>
        ) : null}
        {data.has_reading ? (
          data.status.metrics.map((m) => <MetricBar key={m.name} metric={m} />)
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('nodeCapacity:waiting')}
          </p>
        )}
        {data.cleanup_supported ? null : (
          <p className="text-xs text-muted-foreground">
            {t('nodeCapacity:cleanupUnsupported')}
          </p>
        )}
        <Limits nodeId={nodeId} capacity={data} />
        <History nodeId={nodeId} />
      </CardContent>
    </Card>
  )
}
