import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useState } from 'react'
import type { TFunction } from 'i18next'
import { Link } from '@tanstack/react-router'
import { ChartColumnGlassIcon } from '@thesvg/ui-react'
import type { AppListEntry } from '../types/appDetail'
import type { AppResourceUsage } from '../types/appResourceUsage'
import { useResourceUsageWithDatabases } from '../queries/appResourceUsage'
import { formatBytes } from '../lib/format'
import { ApiError } from '../lib/apiError'
import { LoadError } from './LoadError'
import { StopStartAppButton } from './StopStartAppButton'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { formatCpuPercent } from '../lib/cpuAlerts'

const ROW_CAP = 5

type RankMetric =
  'cpu_percent' | 'memory_usage_bytes' | 'network_rx_bytes' | 'disk_bytes'

const RANK_OPTIONS: { key: RankMetric; labelKey: string }[] = [
  { key: 'cpu_percent', labelKey: 'top.cpu' },
  { key: 'memory_usage_bytes', labelKey: 'top.memory' },
  { key: 'network_rx_bytes', labelKey: 'top.network' },
  { key: 'disk_bytes', labelKey: 'top.disk' },
]

function valueOf(usage: AppResourceUsage, metric: RankMetric): number {
  if (metric === 'disk_bytes') {
    return (usage.disk_read_bytes ?? 0) + (usage.disk_write_bytes ?? 0)
  }
  return usage[metric] ?? 0
}

function formatValue(
  usage: AppResourceUsage,
  metric: RankMetric,
  t: TFunction,
): string {
  switch (metric) {
    case 'cpu_percent':
      return usage.cpu_percent === undefined
        ? '-'
        : formatCpuPercent(usage.cpu_percent)
    case 'memory_usage_bytes':
      if (usage.memory_usage_bytes === undefined) return '-'
      if (usage.memory_limit_bytes) {
        return `${formatBytes(usage.memory_usage_bytes)} / ${formatBytes(usage.memory_limit_bytes)}`
      }
      return formatBytes(usage.memory_usage_bytes)
    case 'network_rx_bytes':
      return usage.network_rx_bytes === undefined
        ? '-'
        : t('top.inOut', {
            rx: formatBytes(usage.network_rx_bytes),
            tx: formatBytes(usage.network_tx_bytes),
          })
    case 'disk_bytes':
      return usage.disk_read_bytes === undefined &&
        usage.disk_write_bytes === undefined
        ? '-'
        : t('top.readWritten', {
            read: formatBytes(usage.disk_read_bytes ?? 0),
            written: formatBytes(usage.disk_write_bytes ?? 0),
          })
  }
}

// Dashboard panel ranking every app by its latest CPU/memory/network
// reading (GET /api/v1/apps/resource-usage), so "which app is eating my
// CPU" or "which app is getting hammered with traffic" is a glance, not
// an investigation across each app's own metrics tab. Renders nothing on
// 401/403/501 or when no app has reported a sample; any other load
// failure is shown with Retry.
export function TopResourceConsumers({ apps }: { apps: AppListEntry[] }) {
  const { t } = useTranslation('panelCopy')
  const [rankBy, setRankBy] = useState<RankMetric>('cpu_percent')
  const { data, isPending, isError, error, refetch } =
    useResourceUsageWithDatabases()

  if (
    isError &&
    !data &&
    !(error instanceof ApiError && [401, 403, 501].includes(error.status))
  ) {
    return (
      <LoadError
        title={t('top.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }

  if (isPending || !data || data.length === 0) {
    return null
  }

  const appsByName = new Map(apps.map((a) => [a.name, a]))
  const ranked = [...data]
    .filter(
      (u) =>
        valueOf(u, rankBy) > 0 ||
        (u.kind !== 'database' && appsByName.has(u.name)),
    )
    .sort((a, b) => valueOf(b, rankBy) - valueOf(a, rankBy))
    .slice(0, ROW_CAP)

  if (ranked.length === 0) {
    return null
  }

  return (
    <Card size="sm">
      <CardHeader className="flex-row flex-wrap items-center justify-between gap-3 space-y-0">
        <CardTitle className="flex items-center gap-1.5 text-sm font-medium">
          <ChartColumnGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          {t('top.title')}
        </CardTitle>
        <div role="group" aria-label={t('top.title')} className="flex gap-1">
          {RANK_OPTIONS.map((opt) => (
            <Button
              key={opt.key}
              size="sm"
              aria-pressed={rankBy === opt.key}
              variant={rankBy === opt.key ? 'secondary' : 'ghost'}
              onClick={() => setRankBy(opt.key)}
              className="h-6 px-2 text-xs"
            >
              {t(opt.labelKey)}
            </Button>
          ))}
        </div>
      </CardHeader>
      <CardContent className="divide-y divide-border p-0">
        {ranked.map((usage) => {
          const isDatabase = usage.kind === 'database'
          const app = isDatabase ? undefined : appsByName.get(usage.name)
          return (
            <div
              key={`${usage.kind ?? 'app'}:${usage.name}`}
              className="flex items-center gap-3 px-4 py-2.5 text-sm"
            >
              <TruncatedText
                as={Link}
                tagProps={{
                  to: isDatabase ? '/databases/$name' : '/apps/$name',
                  params: { name: usage.name },
                }}
                text={usage.name}
                className="flex-1 font-medium text-foreground hover:underline"
              />
              {isDatabase ? (
                <span className="shrink-0 text-xs text-muted-foreground">
                  {t('top.database')}
                </span>
              ) : null}
              <span className="shrink-0 font-mono text-xs text-muted-foreground">
                {formatValue(usage, rankBy, t)}
              </span>
              {app ? (
                <StopStartAppButton
                  name={app.name}
                  suspended={app.suspended}
                  asleep={app.sleep?.sleeping ?? false}
                />
              ) : null}
            </div>
          )
        })}
      </CardContent>
    </Card>
  )
}
