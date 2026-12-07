import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useAppListOptional } from '../../queries/apps'
import { useAppResourceUsage } from '../../queries/appResourceUsage'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { formatCpuPercent } from '../../lib/cpuAlerts'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatTime } from '@/lib/formatDate'

const TOP_APPS = 5

function Stat({
  label,
  value,
  hint,
}: Readonly<{ label: string; value: string | null; hint: string }>) {
  const { t } = useTranslation('nodes')
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="font-mono text-lg tabular-nums">
        {value ?? (
          <span className="text-muted-foreground">{t('cpu.unknown')}</span>
        )}
      </dd>
      <p className="text-xs text-muted-foreground">{hint}</p>
    </div>
  )
}

export function NodeCpuCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('nodes')
  const fleet = useFleetResourceUsage()
  const apps = useAppListOptional()
  const appUsage = useAppResourceUsage()
  const usage = fleet.data?.nodes.find((n) => n.node_id === nodeId)

  const placed = new Set(
    (apps.data ?? [])
      .filter((a) => (a.node_id ? a.node_id === nodeId : usage?.is_local))
      .map((a) => a.name),
  )
  const top = (appUsage.data ?? [])
    .flatMap((a) =>
      placed.has(a.name) && a.cpu_percent !== undefined
        ? [{ name: a.name, cpu: a.cpu_percent }]
        : [],
    )
    .sort((a, b) => b.cpu - a.cpu)
    .slice(0, TOP_APPS)

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle>{t('cpu.title')}</CardTitle>
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          {fleet.isError && fleet.data ? (
            <Badge variant="warning">{t('cpu.stale')}</Badge>
          ) : null}
          {fleet.dataUpdatedAt > 0 ? (
            <span>
              {t('cpu.fetchedAt', {
                time: formatTime(new Date(fleet.dataUpdatedAt)),
              })}
            </span>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            disabled={fleet.isFetching}
            onClick={() => {
              void fleet.refetch()
              void appUsage.refetch()
            }}
          >
            {t('cpu.refresh')}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {fleet.isPending ? (
          <Skeleton className="h-20 w-full" />
        ) : !fleet.data ? (
          <p role="alert" className="text-sm text-destructive">
            {t('cpu.loadError')}
          </p>
        ) : (
          <>
            <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
              <Stat
                label={t('cpu.busy')}
                value={formatCpuPercent(usage?.host_cpu_busy_percent)}
                hint={t('cpu.busyHint')}
              />
              <Stat
                label={t('cpu.steal')}
                value={formatCpuPercent(usage?.host_cpu_steal_percent)}
                hint={t('cpu.stealHint')}
              />
              <Stat
                label={t('cpu.apps')}
                value={formatCpuPercent(usage?.cpu_percent)}
                hint={t('cpu.appsHint')}
              />
              <Stat
                label={t('cpu.platform')}
                value={null}
                hint={t('cpu.platformHint')}
              />
            </dl>
            <p className="text-xs text-muted-foreground">
              {t('cpu.stealExplain')}
            </p>
          </>
        )}
        <div>
          <h3 className="text-sm font-medium">{t('cpu.top')}</h3>
          {appUsage.isPending || apps.isPending ? (
            <Skeleton className="mt-2 h-10 w-full" />
          ) : appUsage.isError || apps.isError ? (
            <p className="mt-1 text-sm text-destructive">{t('cpu.topError')}</p>
          ) : top.length === 0 ? (
            <p className="mt-1 text-sm text-muted-foreground">
              {t('cpu.topEmpty')}
            </p>
          ) : (
            <ol className="mt-1 divide-y divide-border">
              {top.map((a) => (
                <li
                  key={a.name}
                  className="flex items-center justify-between gap-3 py-1.5 text-sm"
                >
                  <Link
                    to="/apps/$name/metrics"
                    params={{ name: a.name }}
                    className="truncate underline-offset-2 hover:underline"
                  >
                    {a.name}
                  </Link>
                  <span className="font-mono tabular-nums">
                    {formatCpuPercent(a.cpu)}
                  </span>
                </li>
              ))}
            </ol>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

// ref: b3a4c83b0061
